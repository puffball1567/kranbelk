package outboxcli

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func accountCLI(t *testing.T, source string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := cli(t, source, args...)
	cmd.Env = append(cmd.Env, "KRANBELK_ACCOUNT_NOTICE_ACTION=discard", "KRANBELK_ACCOUNT_NOTICE_ONCE=0", "KRANBELK_ACCOUNT_NOTICE_LIMIT=invalid", "KRANBELK_ACCOUNT_NOTICE_POLL=invalid", "KRANBELK_ACCOUNT_NOTICE_ID=invalid", "KRANBELK_ACCOUNT_NOTICE_RECEIPT=invalid")
	return cmd
}

func accountSource(t *testing.T, body string) []byte {
	t.Helper()
	original, err := os.ReadFile(os.Getenv("KRANBELK_ACCOUNT_NOTICE_TEMPLATE"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(original)
	if body != "" {
		source = strings.Replace(source, `  return fail(errors.New("account notification delivery is not configured"));`, body, 1)
	}
	source = strings.Replace(source, `  const outbox = createSQLAccountEventOutbox(database, accountNoticeBackend, defaultOutboxOptions())?;`, "  let options = defaultOutboxOptions(); options.lease = 5 * time.Second;\n  const outbox = createSQLAccountEventOutbox(database, accountNoticeBackend, options)?;", 1)
	if err := os.WriteFile(filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/account_notices.km"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return []byte(source)
}

func accountProduce(t *testing.T, source, action string) {
	t.Helper()
	cmd := exec.Command(os.Getenv("KRANBELK_ACCOUNT_NOTICE_PRODUCER"), action)
	cmd.Dir = os.Getenv("KRANBELK_OUTBOX_APP")
	cmd.Env = append(os.Environ(), "GIN_MODE=release", "KRANBELK_DB_DSN="+source)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("private producer: %v\n%s", err, output)
	}
}

func accountDatabase(t *testing.T) (string, *sql.DB) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "notices.db") + "?_pragma=busy_timeout(5000)"
	output, err := accountCLI(t, source, "account-notices:schema").CombinedOutput()
	if err != nil || !strings.HasPrefix(string(output), "CREATE TABLE kranbelk_sql_account_notice_guard") {
		t.Fatalf("notice schema: %v\n%s", err, output)
	}
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.Exec(string(output)); err != nil {
		t.Fatal(err)
	}
	accountProduce(t, source, "init")
	return source, db
}

func TestAccountNoticeSchemaAndScaffolding(t *testing.T) {
	original := accountSource(t, "")
	path := filepath.Join(t.TempDir(), "must-not-open.db")
	output, err := accountCLI(t, path, "account-notices:schema").CombinedOutput()
	if err != nil || !strings.Contains(string(output), "failure_version") {
		t.Fatalf("schema: %v\n%s", err, output)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("schema started the database", err)
	}
	output, err = accountCLI(t, path, "account-notices:schema", "--upgrade-failures").CombinedOutput()
	if err != nil || !strings.HasPrefix(string(output), "ALTER TABLE kranbelk_sql_account_notices") || strings.Contains(string(output), "CREATE TABLE") {
		t.Fatalf("upgrade schema: %v\n%s", err, output)
	}
	for _, args := range [][]string{{"make", "account-notices", "--backend", "sqlite"}, {"make", "account-notices", "--backend", "unknown", "--force"}, {"make", "account-notices"}} {
		if output, err := accountCLI(t, "", args...).CombinedOutput(); err == nil {
			t.Fatalf("unsafe/invalid scaffold succeeded %q: %s", args, output)
		}
	}
	current, err := os.ReadFile(filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/account_notices.km"))
	if err != nil || !bytes.Equal(current, original) {
		t.Fatal("refused scaffold changed the entrypoint", err)
	}
	for _, command := range []string{"account-notices:work", "account-notices:schema", "account-notices:failed", "account-notices:retry", "account-notices:discard"} {
		if output, err := accountCLI(t, "", command, "--help").CombinedOutput(); err != nil || !strings.Contains(string(output), command) {
			t.Fatalf("help %s: %v\n%s", command, err, output)
		}
	}
}

type accountFailure struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Attempts int    `json:"attempts"`
	Maximum  int    `json:"maxAttempts"`
	At       string `json:"eventAt"`
	Receipt  string `json:"receipt"`
}

func accountFailures(t *testing.T, source string) []accountFailure {
	t.Helper()
	output, err := accountCLI(t, source, "account-notices:failed", "--limit", "20").CombinedOutput()
	if err != nil {
		t.Fatalf("failure metadata: %v\n%s", err, output)
	}
	if !bytes.HasPrefix(bytes.TrimSpace(output), []byte("[")) {
		t.Fatalf("metadata is not an array: %s", output)
	}
	var values []accountFailure
	if err = json.Unmarshal(output, &values); err != nil {
		t.Fatalf("metadata was not plain JSON: %v\n%s", err, output)
	}
	var raw []map[string]json.RawMessage
	if err = json.Unmarshal(output, &raw); err != nil {
		t.Fatal(err)
	}
	for _, row := range raw {
		if len(row) != 6 {
			t.Fatal("unexpected metadata fields", row)
		}
		for _, key := range []string{"id", "action", "attempts", "maxAttempts", "eventAt", "receipt"} {
			if _, ok := row[key]; !ok {
				t.Fatal("missing metadata field", key)
			}
		}
	}
	return values
}

func TestAccountNoticeOnceAndFailureAdministration(t *testing.T) {
	accountSource(t, "")
	source, db := accountDatabase(t)
	if output, err := accountCLI(t, source, "account-notices:work", "--once").CombinedOutput(); err != nil {
		t.Fatalf("empty once: %v\n%s", err, output)
	}
	accountProduce(t, source, "notice-cli-secret-subject")
	if _, err := db.Exec("UPDATE kranbelk_sql_account_notices SET max_attempts=1"); err != nil {
		t.Fatal(err)
	}
	if output, err := accountCLI(t, source, "account-notices:work", "--once").CombinedOutput(); err == nil || !strings.Contains(string(output), "delivery is not configured") || strings.Contains(string(output), "notice-cli-secret-subject") {
		t.Fatalf("unconfigured delivery: %v\n%s", err, output)
	}
	rows := accountFailures(t, source)
	if len(rows) != 1 || rows[0].Attempts != 1 || rows[0].Maximum != 1 || len(rows[0].Receipt) != 52 || rows[0].Action != "registration" {
		t.Fatal("failure snapshot", rows)
	}
	first := rows[0]
	if output, err := accountCLI(t, source, "account-notices:retry", "--id", first.ID, "--receipt", first.Receipt).CombinedOutput(); err != nil {
		t.Fatalf("retry: %v\n%s", err, output)
	}
	if output, err := accountCLI(t, source, "account-notices:retry", "--id", first.ID, "--receipt", first.Receipt).CombinedOutput(); err == nil {
		t.Fatalf("repeated retry succeeded: %s", output)
	}
	if output, err := accountCLI(t, source, "account-notices:work", "--once").CombinedOutput(); err == nil {
		t.Fatalf("second deliberate delivery failure disappeared: %s", output)
	}
	rows = accountFailures(t, source)
	if len(rows) != 1 || rows[0].Receipt == first.Receipt || rows[0].ID != first.ID {
		t.Fatal("failure generation reused", rows)
	}
	if output, err := accountCLI(t, source, "account-notices:discard", "--id", first.ID, "--receipt", first.Receipt).CombinedOutput(); err == nil {
		t.Fatalf("stale discard succeeded: %s", output)
	}
	if output, err := accountCLI(t, source, "account-notices:discard", "--id", rows[0].ID, "--receipt", rows[0].Receipt).CombinedOutput(); err != nil {
		t.Fatalf("discard: %v\n%s", err, output)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_account_audit").Scan(&count); err != nil || count != 1 {
		t.Fatal("administration changed audit", count, err)
	}
	if rows := accountFailures(t, source); len(rows) != 0 {
		t.Fatal("discard left a failure", rows)
	}
	accountSource(t, "  return ok();")
	accountProduce(t, source, "notice-cli-second")
	if output, err := accountCLI(t, source, "account-notices:work", "--once", "--poll", "2ms").CombinedOutput(); err != nil || strings.Contains(string(output), "CREATE TABLE") {
		t.Fatalf("inherited modes affected work: %v\n%s", err, output)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_account_notices").Scan(&count); err != nil || count != 0 {
		t.Fatal("once did not acknowledge", count, err)
	}
	missing := filepath.Join(t.TempDir(), "missing-schema.db")
	if output, err := accountCLI(t, missing, "account-notices:failed").CombinedOutput(); err == nil || strings.HasPrefix(string(output), "[") {
		t.Fatalf("missing schema became empty metadata: %v\n%s", err, output)
	}
}

func TestAccountNoticeValidationAndProtocol(t *testing.T) {
	original := accountSource(t, "")
	trace := filepath.Join(t.TempDir(), "build-trace")
	fake := filepath.Join(t.TempDir(), "keika")
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf 'unexpected' > \"$NOTICE_TEST_TRACE\"\nexit 97\n"), 0700); err != nil {
		t.Fatal(err)
	}
	bad := [][]string{{"account-notices:work", "--poll", "0s"}, {"account-notices:work", "--poll", "2m"}, {"account-notices:work", "--shutdown-grace", "0s"}, {"account-notices:failed", "--limit", "0"}, {"account-notices:failed", "--limit", "101"}, {"account-notices:retry"}, {"account-notices:retry", "--id", "bad", "--receipt", strings.Repeat("A", 52)}, {"account-notices:discard", "--id", strings.Repeat("A", 26), "--receipt", "legacy"}}
	for _, args := range bad {
		cmd := accountCLI(t, "", args...)
		cmd.Env = append(cmd.Env, "KEIKA="+fake, "NOTICE_TEST_TRACE="+trace)
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid input accepted %q: %s", args, output)
		}
	}
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/account_notices.km")
	legacy := strings.Replace(string(original), "export const accountNoticeControlVersion = 1;", "", 1)
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"account-notices:work", "--once"}, {"account-notices:schema"}, {"account-notices:failed"}, {"account-notices:retry", "--id", strings.Repeat("A", 26), "--receipt", strings.Repeat("A", 52)}, {"account-notices:discard", "--id", strings.Repeat("A", 26), "--receipt", strings.Repeat("A", 52)}} {
		cmd := accountCLI(t, "", args...)
		cmd.Env = append(cmd.Env, "KEIKA="+fake, "NOTICE_TEST_TRACE="+trace)
		if output, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(output), "does not support") {
			t.Fatalf("legacy entrypoint executed: %v\n%s", err, output)
		}
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatal("rejected control invoked compiler", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if output, err := accountCLI(t, "", "account-notices:failed").CombinedOutput(); err == nil || !strings.Contains(string(output), "regular file") {
		t.Fatalf("directory entrypoint: %v\n%s", err, output)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(original), "\n", "\r\n")), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := accountCLI(t, "", "account-notices:schema").CombinedOutput(); err != nil || !strings.HasPrefix(string(output), "CREATE TABLE") {
		t.Fatalf("CRLF protocol: %v\n%s", err, output)
	}
}

func TestAccountNoticeSignalCancellationAndRecovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signals")
	}
	accountSource(t, "  fmt.Println(\"notice ready\", os.Getpid()); const ended = context.Done(); const signal = <-ended; return fail(context.Err());")
	source, db := accountDatabase(t)
	accountProduce(t, source, "signal-notice")
	cmd := accountCLI(t, source, "account-notices:work", "--poll", "2ms", "--shutdown-grace", "3s")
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
	finished := false
	ready := make(chan int, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			parts := strings.Fields(scanner.Text())
			if len(parts) == 3 && parts[0] == "notice" && parts[1] == "ready" {
				pid, _ := strconv.Atoi(parts[2])
				ready <- pid
				return
			}
		}
		ready <- 0
	}()
	select {
	case pid := <-ready:
		if pid == 0 {
			_ = cmd.Wait()
			t.Fatalf("worker stopped before ready: %s", &stderr)
		}
		child, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if !finished {
				_ = child.Kill()
			}
		})
	case <-time.After(60 * time.Second):
		t.Fatal("account worker readiness timed out")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("cooperative shutdown: %v\n%s", err, &stderr)
	}
	finished = true
	var state string
	var attempts int
	if err := db.QueryRow("SELECT state,attempts FROM kranbelk_sql_account_notices").Scan(&state, &attempts); err != nil || state != "leased" || attempts != 1 {
		t.Fatal("cancel lost or refunded work", state, attempts, err)
	}
	if _, err := db.Exec("UPDATE kranbelk_sql_account_notices SET lease_until_ms=?", time.Now().UnixMilli()-1); err != nil {
		t.Fatal(err)
	}
	accountSource(t, "  return ok();")
	if output, err := accountCLI(t, source, "account-notices:work", "--once").CombinedOutput(); err != nil {
		t.Fatalf("restarted recovery: %v\n%s", err, output)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_account_notices").Scan(&count); err != nil || count != 0 {
		t.Fatal("recovery left work", count, err)
	}
}
