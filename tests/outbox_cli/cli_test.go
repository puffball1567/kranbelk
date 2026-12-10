package outboxcli

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func cli(t *testing.T, source string, args ...string) *exec.Cmd {
	t.Helper()
	// Each command may build a distinct generated application on a cold cache.
	// Runtime readiness, shutdown and lease assertions have separate deadlines.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	t.Cleanup(func() {
		if ctx.Err() == context.DeadlineExceeded {
			t.Log("CLI command exceeded its bounded build/execution deadline")
		}
	})
	cmd := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	cmd.Dir = os.Getenv("KRANBELK_OUTBOX_APP")
	// Inherited mode flags must never turn work into schema output or force --once.
	schema := "1"
	if len(args) > 0 && args[0] == "outbox:schema" {
		schema = "0"
	}
	cmd.Env = append(os.Environ(), "GIN_MODE=debug", "KRANBELK_DB_DSN="+source, "KRANBELK_OUTBOX_SCHEMA="+schema, "KRANBELK_OUTBOX_ONCE=1", "KRANBELK_OUTBOX_ACTION=retry", "KRANBELK_OUTBOX_LIMIT=invalid", "KRANBELK_OUTBOX_AFTER=invalid", "KRANBELK_OUTBOX_JOB_ID=invalid", "KRANBELK_OUTBOX_FAILURE_RECEIPT=invalid", "KRANBELK_OUTBOX_HEARTBEAT=invalid", "KRANBELK_OUTBOX_JOB_TIMEOUT=invalid", "KRANBELK_OUTBOX_DRAIN=invalid", "KRANBELK_OUTBOX_MAX_JOBS=invalid", "KRANBELK_OUTBOX_STOP_WHEN_EMPTY=invalid")
	return cmd
}

func workerSource(t *testing.T, body string, idle bool) {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("KRANBELK_OUTBOX_TEMPLATE"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	if body != "" {
		source = strings.Replace(source, `  return fail(errors.New("outbox handler is not registered: " + job.name));`, body, 1)
	}
	if idle {
		source = strings.Replace(source, "  return outbox.run(context, time.Second, deliverOutboxJob);", "  fmt.Println(\"idle ready\", os.Getpid());\n  return outbox.run(context, time.Second, deliverOutboxJob);", 1)
	}
	// Retain enough time for signal delivery on a busy CI host.
	source = strings.Replace(source, "  const outbox = createSQLiteJobOutbox(database, defaultOutboxOptions())?;", "  let options = defaultOutboxOptions(); options.lease = 5 * time.Second;\n  const outbox = createSQLiteJobOutbox(database, options)?;", 1)
	if err := os.WriteFile(filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}

var schemaOnce sync.Once
var schemaSQL string
var schemaError error

func database(t *testing.T) (string, *sql.DB) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "jobs.db") + "?_pragma=busy_timeout(5000)"
	schemaOnce.Do(func() {
		output, err := cli(t, "", "outbox:schema").CombinedOutput()
		schemaSQL, schemaError = string(output), err
	})
	if schemaError != nil || !strings.HasPrefix(schemaSQL, "CREATE TABLE kranbelk_job_outbox") {
		t.Fatalf("schema without DB startup: %v\n%s", schemaError, schemaSQL)
	}
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}
	return source, db
}

func stage(t *testing.T, source, name, payload string) string {
	t.Helper()
	cmd := exec.Command(os.Getenv("KRANBELK_OUTBOX_PRODUCER"), name, payload)
	cmd.Dir = os.Getenv("KRANBELK_OUTBOX_APP")
	cmd.Env = append(os.Environ(), "GIN_MODE=release", "KRANBELK_DB_DSN="+source)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stage: %v\n%s", err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestOutboxSchemaAndOnceWithPersistentJobs(t *testing.T) {
	workerSource(t, "  fmt.Println(\"delivered \" + id + \" \" + job.payload); return ok();", false)
	source, db := database(t)
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err != nil || strings.Contains(string(output), "CREATE TABLE") {
		t.Fatalf("empty --once/mode override: %v\n%s", err, output)
	}
	first := stage(t, source, "fixture", "first")
	second := stage(t, source, "fixture", "second")
	output, err := cli(t, source, "outbox:work", "--once").CombinedOutput()
	if err != nil || !strings.Contains(string(output), "delivered "+first+" first") || strings.Contains(string(output), "second") {
		t.Fatalf("one committed job: %v\n%s", err, output)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_job_outbox WHERE id=?", second).Scan(&count); err != nil || count != 1 {
		t.Fatal("--once consumed more than one job", err)
	}
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err != nil || !strings.Contains(string(output), "delivered "+second+" second") {
		t.Fatalf("next process did not receive persistent job: %v\n%s", err, output)
	}
}

func TestOutboxFailureAndMissingSchema(t *testing.T) {
	workerSource(t, "", false)
	source, db := database(t)
	id := stage(t, source, "unknown", "secret-payload")
	output, err := cli(t, source, "outbox:work", "--once").CombinedOutput()
	if err == nil || !strings.Contains(string(output), "outbox handler is not registered") || strings.Contains(string(output), "secret-payload") {
		t.Fatalf("unknown handler: %v\n%s", err, output)
	}
	var state string
	var attempts int
	if err := db.QueryRow("SELECT state,attempts FROM kranbelk_job_outbox WHERE id=?", id).Scan(&state, &attempts); err != nil || state != "pending" || attempts != 1 {
		t.Fatal("handler failure lost durable retry", err, state, attempts)
	}
	missing := filepath.Join(t.TempDir(), "missing.db")
	if output, err := cli(t, missing, "outbox:work", "--once").CombinedOutput(); err == nil || !strings.Contains(string(output), "kranbelk_job_outbox") {
		t.Fatalf("missing schema was silently installed: %v\n%s", err, output)
	}
}

func signalWorker(t *testing.T, source, ready string, signals int, grace string, succeeds bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal test")
	}
	cmd := cli(t, source, "outbox:work", "--shutdown-grace", grace)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	readiness := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), ready) {
				readiness <- scanner.Text()
				return
			}
		}
		readiness <- ""
	}()
	select {
	case line := <-readiness:
		if line == "" {
			_ = cmd.Wait()
			t.Fatalf("worker exited before readiness: %s", &stderr)
		}
		parts := strings.Fields(line)
		pid, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil {
			t.Fatal("worker readiness missing PID", line)
		}
		child, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		// Kill a surviving child as well if an assertion aborts the test.
		finished := false
		t.Cleanup(func() {
			if !finished {
				_ = child.Kill()
			}
		})
		defer func() { finished = cmd.ProcessState != nil && cmd.ProcessState.Exited() }()
	case <-time.After(60 * time.Second):
		t.Fatal("worker readiness timed out")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if signals == 2 {
		time.Sleep(50 * time.Millisecond)
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	}
	err = cmd.Wait()
	if (err == nil) != succeeds {
		t.Fatalf("shutdown success %t: %v\n%s", succeeds, err, &stderr)
	}
	if !succeeds && !strings.Contains(stderr.String(), "independent failure") && !strings.Contains(stderr.String(), "forced to stop") && !strings.Contains(stderr.String(), "exceeded shutdown grace") {
		t.Fatalf("shutdown hid its failure: %s", &stderr)
	}
}

func TestOutboxSignalCancellationAndReclaim(t *testing.T) {
	workerSource(t, "  fmt.Println(\"active ready\", os.Getpid()); const ended = context.Done(); const signal = <-ended; return fail(context.Err());", false)
	source, db := database(t)
	id := stage(t, source, "wait", "")
	signalWorker(t, source, "active ready", 1, "5s", true)
	var state string
	if err := db.QueryRow("SELECT state FROM kranbelk_job_outbox WHERE id=?", id).Scan(&state); err != nil || state != "leased" {
		t.Fatal("shutdown acknowledged unfinished work", err, state)
	}
	// Expire only the isolated fixture's lease; the successor runs the real claim.
	if _, err := db.Exec("UPDATE kranbelk_job_outbox SET lease_until_ns=0 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	workerSource(t, "  fmt.Println(\"reclaimed \" + id); return ok();", false)
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err != nil || !strings.Contains(string(output), "reclaimed "+id) {
		t.Fatalf("stopped claim was not recovered: %v\n%s", err, output)
	}
}

func TestOutboxIdleStopAndIndependentFailure(t *testing.T) {
	workerSource(t, "", true)
	source, _ := database(t)
	signalWorker(t, source, "idle ready", 1, "5s", true)
	workerSource(t, "  fmt.Println(\"failure ready\", os.Getpid()); const ended = context.Done(); const signal = <-ended; return fail(errors.New(\"independent failure\"));", false)
	stage(t, source, "failure", "")
	signalWorker(t, source, "failure ready", 1, "5s", false)
}

func TestOutboxForcedShutdownRetainsLease(t *testing.T) {
	for _, signals := range []int{1, 2} {
		workerSource(t, "  fmt.Println(\"stubborn ready\", os.Getpid()); while (true) { time.Sleep(time.Second); } return ok();", false)
		source, db := database(t)
		id := stage(t, source, "stubborn", "")
		signalWorker(t, source, "stubborn ready", signals, "300ms", false)
		var state string
		if err := db.QueryRow("SELECT state FROM kranbelk_job_outbox WHERE id=?", id).Scan(&state); err != nil || state != "leased" {
			t.Fatal("forced shutdown lost the job", err, state)
		}
	}
}

type failedLine struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Attempts    int    `json:"attempts"`
	MaxAttempts int    `json:"maxAttempts"`
	CreatedAt   string `json:"createdAt"`
	Receipt     string `json:"receipt"`
}

func failedJobs(t *testing.T, source string, args ...string) []failedLine {
	t.Helper()
	output, err := cli(t, source, append([]string{"outbox:failed"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("failed listing: %v\n%s", err, output)
	}
	var values []failedLine
	if err := json.Unmarshal(output, &values); err != nil || values == nil {
		t.Fatalf("listing is not a JSON array: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "secret-body") || strings.Contains(string(output), "payload") || strings.Contains(string(output), "leaseToken") {
		t.Fatalf("listing exposed job content: %s", output)
	}
	return values
}

func TestOutboxFailedCommandsAndGeneration(t *testing.T) {
	workerSource(t, "", false)
	source, db := database(t)
	id := stage(t, source, "unknown", "secret-body")
	if _, err := db.Exec("UPDATE kranbelk_job_outbox SET max_attempts=1,retry_ns=0 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err == nil {
		t.Fatalf("failure succeeded: %s", output)
	}
	values := failedJobs(t, source, "--limit", "1")
	if len(values) != 1 || values[0].ID != id || values[0].Name != "unknown" || values[0].Attempts != 1 || values[0].MaxAttempts != 1 || values[0].Receipt == "" {
		t.Fatal("wrong failed metadata", values)
	}
	if _, err := time.Parse(time.RFC3339Nano, values[0].CreatedAt); err != nil {
		t.Fatal("invalid timestamp", err)
	}
	if page := failedJobs(t, source, "--after", id); len(page) != 0 {
		t.Fatal("cursor not exclusive", page)
	}
	receipt := values[0].Receipt
	retry := func(receipt string, wantSuccess bool) {
		t.Helper()
		output, err := cli(t, source, "outbox:retry", "--id", id, "--receipt", receipt).CombinedOutput()
		if (err == nil) != wantSuccess || (wantSuccess && !strings.Contains(string(output), "Requeued "+id)) || (!wantSuccess && !strings.Contains(string(output), "outbox failure changed or is unavailable")) {
			t.Fatalf("requeue success=%t: %v\n%s", wantSuccess, err, output)
		}
	}
	retry(receipt, true)
	retry(receipt, false)
	var attempts, maximum int
	var delay int64
	var payload string
	if err := db.QueryRow("SELECT attempts,max_attempts,retry_ns,payload FROM kranbelk_job_outbox WHERE id=?", id).Scan(&attempts, &maximum, &delay, &payload); err != nil || attempts != 0 || maximum != 1 || delay != 0 || payload != "secret-body" {
		t.Fatal("manual retry changed policy/body", err)
	}
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err == nil {
		t.Fatalf("second failure succeeded: %s", output)
	}
	next := failedJobs(t, source)
	if len(next) != 1 || next[0].Receipt == receipt {
		t.Fatal("new failure reused receipt", next)
	}
	retry(receipt, false)
	retry(next[0].Receipt, true)
	workerSource(t, "  fmt.Println(\"replayed \" + id); return ok();", false)
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err != nil || !strings.Contains(string(output), "replayed "+id) {
		t.Fatalf("stable ID not delivered: %v\n%s", err, output)
	}
	if rows := failedJobs(t, source); len(rows) != 0 {
		t.Fatal("completed job listed", rows)
	}
}

func TestOutboxAdminValidationAndLegacyEntrypoint(t *testing.T) {
	workerSource(t, "  fmt.Println(\"UNEXPECTED DELIVERY\"); return ok();", false)
	source, db := database(t)
	id := stage(t, source, "fixture", "secret-body")
	for _, args := range [][]string{
		{"outbox:failed", "--limit", "0"}, {"outbox:failed", "--limit", "101"}, {"outbox:failed", "--limit", "bad"}, {"outbox:failed", "--after", "bad"},
		{"outbox:retry"}, {"outbox:retry", "--id", id, "--receipt", "bad"}, {"outbox:retry", "--id", "bad", "--receipt", "legacy"},
	} {
		if output, err := cli(t, source, args...).CombinedOutput(); err == nil || strings.Contains(string(output), "UNEXPECTED DELIVERY") {
			t.Fatalf("invalid admin arguments ran application: %v\n%s", args, output)
		}
	}
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(string(original), "export const outboxControlVersion = 1;", "", 1)
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"outbox:failed"}, {"outbox:retry", "--id", id, "--receipt", "legacy"}} {
		output, err := cli(t, source, args...).CombinedOutput()
		if err == nil || !strings.Contains(string(output), "does not support the outbox administration protocol") || strings.Contains(string(output), "UNEXPECTED DELIVERY") {
			t.Fatalf("old entrypoint executed: %v\n%s", err, output)
		}
	}
	var attempts int
	if err := db.QueryRow("SELECT attempts FROM kranbelk_job_outbox WHERE id=?", id).Scan(&attempts); err != nil || attempts != 0 {
		t.Fatal("admin inspection claimed a pending job", err, attempts)
	}
	// Accept ordinary CRLF source files and keep inspection read-only.
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(original), "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if rows := failedJobs(t, source); len(rows) != 0 {
		t.Fatal("pending job listed", rows)
	}
}
