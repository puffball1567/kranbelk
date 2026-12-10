package outboxcli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func portableSource(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(path, old, 0600); err != nil {
			t.Error(err)
		}
	})
	data, err := os.ReadFile(os.Getenv("KRANBELK_SQL_OUTBOX_TEMPLATE"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	if body != "" {
		source = strings.Replace(source, `  return fail(errors.New("outbox handler is not registered: " + job.name));`, body, 1)
	}
	if err = os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}
func portableDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "sql-jobs.db") + "?_pragma=busy_timeout(5000)"
	output, err := cli(t, source, "outbox:schema").CombinedOutput()
	if err != nil || !bytes.HasPrefix(output, []byte("CREATE TABLE kranbelk_sql_outbox_settings")) {
		t.Fatalf("portable schema: %v\n%s", err, output)
	}
	path := strings.Split(source, "?")[0]
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("schema opened DB: %v", err)
	}
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.Exec(string(output)); err != nil {
		t.Fatal(err)
	}
	return source, db
}
func portableStage(t *testing.T, source, payload string) string {
	t.Helper()
	cmd := exec.Command(os.Getenv("KRANBELK_SQL_OUTBOX_PRODUCER"), "report", payload)
	cmd.Dir = os.Getenv("KRANBELK_OUTBOX_APP")
	cmd.Env = append(os.Environ(), "GIN_MODE=release", "KRANBELK_DB_DSN="+source)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("portable producer: %v\n%s", err, output)
	}
	return strings.TrimSpace(string(output))
}
func portableFailures(t *testing.T, source string) []map[string]json.RawMessage {
	t.Helper()
	output, err := cli(t, source, "outbox:failed").CombinedOutput()
	if err != nil {
		t.Fatalf("portable failures: %v\n%s", err, output)
	}
	var rows []map[string]json.RawMessage
	if err = json.Unmarshal(output, &rows); err != nil {
		t.Fatalf("failure JSON: %v\n%s", err, output)
	}
	for _, row := range rows {
		if len(row) != 6 {
			t.Fatal("unexpected failure metadata", row)
		}
		for _, key := range []string{"id", "name", "attempts", "maxAttempts", "createdAt", "receipt"} {
			if _, ok := row[key]; !ok {
				t.Fatal("missing metadata", key)
			}
		}
	}
	return rows
}
func TestPortableOutboxScaffoldAndAllSchemas(t *testing.T) {
	portableSource(t, "")
	app := os.Getenv("KRANBELK_OUTBOX_APP")
	path := filepath.Join(app, "app/outbox.km")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"make", "outbox", "--backend", "sqlite"}, {"make", "outbox", "--backend", "unknown", "--force"}, {"make", "outbox"}} {
		if output, err := cli(t, "", args...).CombinedOutput(); err == nil {
			t.Fatalf("unsafe generation succeeded %q: %s", args, output)
		}
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, old) {
		t.Fatal("refused generation changed existing source", err)
	}
	for _, backend := range []string{"sqlite", "postgres", "mysql", "mariadb"} {
		if output, err := cli(t, "", "make", "outbox", "--backend", backend, "--force").CombinedOutput(); err != nil {
			t.Fatalf("generate %s: %v\n%s", backend, err, output)
		}
		missing := filepath.Join(t.TempDir(), "must-not-open.db")
		output, err := cli(t, missing, "outbox:schema").CombinedOutput()
		if err != nil || !strings.Contains(string(output), "kranbelk_sql_job_outbox") {
			t.Fatalf("schema %s: %v\n%s", backend, err, output)
		}
		if _, err = os.Stat(missing); !os.IsNotExist(err) {
			t.Fatalf("%s schema connected to database: %v", backend, err)
		}
		if backend == "postgres" && !strings.Contains(string(output), "BYTEA") {
			t.Fatal("postgres payload was not binary")
		}
		if (backend == "mysql" || backend == "mariadb") && !strings.Contains(string(output), "ENGINE=InnoDB") {
			t.Fatal("missing required InnoDB engine")
		}
	}
	for _, args := range [][]string{{"make", "outbox", "--help"}, {"outbox:discard", "--help"}} {
		if output, err := cli(t, "", args...).CombinedOutput(); err != nil || len(output) == 0 {
			t.Fatalf("help %q: %v\n%s", args, err, output)
		}
	}
}
func TestPortableOutboxDeliveryAndFailureGenerations(t *testing.T) {
	portableSource(t, "")
	source, db := portableDB(t)
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err != nil {
		t.Fatalf("empty once: %v\n%s", err, output)
	}
	id := portableStage(t, source, "must-not-leak-payload")
	if _, err := db.Exec("UPDATE kranbelk_sql_job_outbox SET max_attempts=1,retry_ns=0 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	failWork := func() {
		t.Helper()
		output, err := cli(t, source, "outbox:work", "--once").CombinedOutput()
		if err == nil || bytes.Contains(output, []byte("must-not-leak-payload")) {
			t.Fatalf("failure was lost or payload leaked: %v\n%s", err, output)
		}
	}
	failWork()
	rows := portableFailures(t, source)
	if len(rows) != 1 {
		t.Fatal("expected one failure", rows)
	}
	var receipt string
	if err := json.Unmarshal(rows[0]["receipt"], &receipt); err != nil {
		t.Fatal(err)
	}
	if output, err := cli(t, source, "outbox:retry", "--id", id, "--receipt", receipt).CombinedOutput(); err != nil || !bytes.Contains(output, []byte("Requeued "+id)) {
		t.Fatalf("replay: %v\n%s", err, output)
	}
	if output, err := cli(t, source, "outbox:retry", "--id", id, "--receipt", receipt).CombinedOutput(); err == nil {
		t.Fatalf("double replay succeeded: %s", output)
	}
	failWork()
	rows = portableFailures(t, source)
	if len(rows) != 1 {
		t.Fatal("re-failure missing")
	}
	var later string
	_ = json.Unmarshal(rows[0]["receipt"], &later)
	if later == receipt {
		t.Fatal("failure reused old receipt")
	}
	if output, err := cli(t, source, "outbox:discard", "--id", id, "--receipt", receipt).CombinedOutput(); err == nil {
		t.Fatalf("old generation discarded new failure: %s", output)
	}
	if output, err := cli(t, source, "outbox:discard", "--id", id, "--receipt", later).CombinedOutput(); err != nil || !bytes.Contains(output, []byte("Discarded "+id)) {
		t.Fatalf("discard: %v\n%s", err, output)
	}
	var count, occupied int
	if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_job_outbox").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT occupied FROM kranbelk_sql_outbox_settings WHERE id=1").Scan(&occupied); err != nil || count != 0 || occupied != 0 {
		t.Fatal("discard did not release capacity", count, occupied, err)
	}
	portableSource(t, `  fmt.Println("portable delivered", id); return ok();`)
	id = portableStage(t, source, "success")
	if output, err := cli(t, source, "outbox:work", "--once").CombinedOutput(); err != nil || !bytes.Contains(output, []byte("portable delivered "+id)) {
		t.Fatalf("delivery: %v\n%s", err, output)
	}
}
func TestPortableOutboxRejectsLegacyDiscardAndInvalidInput(t *testing.T) {
	portableSource(t, "")
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("A", 26)
	receipt := strings.Repeat("B", 26)
	fake := filepath.Join(t.TempDir(), "no-build")
	marker := filepath.Join(t.TempDir(), "build-started")
	if runtime.GOOS == "windows" {
		t.Skip("shell sentinel uses Unix fixture")
	}
	if err = os.WriteFile(fake, []byte("#!/bin/sh\n: > \"$OUTBOX_BUILD_MARKER\"\nexit 98\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := cli(t, "", args...)
		cmd.Env = append(cmd.Env, "KEIKA="+fake, "OUTBOX_BUILD_MARKER="+marker)
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid operation succeeded: %s", output)
		}
		if _, err = os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("validation started compiler", err)
		}
	}
	run("outbox:discard", "--id", "bad", "--receipt", receipt)
	run("outbox:discard", "--id", id, "--receipt", "legacy")
	run("outbox:failed", "--limit", "101")
	legacy := strings.Replace(string(original), "export const outboxControlVersion = 2;", "export const outboxControlVersion = 1;", 1)
	if err = os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	run("outbox:discard", "--id", id, "--receipt", receipt)
}
func TestPortableOutboxIdleSignalShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM uses Unix fixture")
	}
	portableSource(t, "")
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(data), "  return outbox.run(context, time.Second, deliverOutboxJob);", "  fmt.Println(\"portable idle\");\n  return outbox.run(context, time.Second, deliverOutboxJob);", 1)
	if err = os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	dsn, _ := portableDB(t)
	cmd := cli(t, dsn, "outbox:work", "--shutdown-grace", "3s")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	// Readiness uses a file to avoid racing bytes.Buffer reads with exec output.
	ready := filepath.Join(t.TempDir(), "ready")
	source = strings.Replace(source, `fmt.Println("portable idle");`, `const ready = os.WriteFile("`+filepath.ToSlash(ready)+`", [byte(1)], 384); if (ready != nil) { return fail(ready); }`, 1)
	if err = os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = os.Stat(ready); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err = os.Stat(ready); err != nil {
		t.Fatal("worker did not become ready", err)
	}
	if err = cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
		if err != nil {
			t.Fatalf("signal stop: %v\n%s", err, output.String())
		}
	case <-time.After(6 * time.Second):
		t.Fatal("worker did not stop within grace")
	}
}
