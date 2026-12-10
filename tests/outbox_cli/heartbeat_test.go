package outboxcli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func heartbeatSource(t *testing.T, body string) {
	t.Helper()
	portableSource(t, body)
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	original := `export function outboxOptions(): OutboxOptions { return defaultOutboxOptions(); }`
	if strings.Count(string(data), original) != 1 {
		t.Fatal("portable options factory is unavailable")
	}
	replacement := `export function outboxOptions(): OutboxOptions { let options = defaultOutboxOptions(); options.lease = time.Second; return options; }`
	if err = os.WriteFile(path, []byte(strings.Replace(string(data), original, replacement, 1)), 0600); err != nil {
		t.Fatal(err)
	}
}
func heartbeatCLI(t *testing.T, source string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := cli(t, source, args...)
	cmd.Env = append(cmd.Env, "KRANBELK_OUTBOX_HEARTBEAT=auto", "KRANBELK_OUTBOX_JOB_TIMEOUT=1ms")
	return cmd
}

const heartbeatDelivery = `  const timer = time.NewTimer(1300 * time.Millisecond); defer timer.Stop();
  select { case <-context.Done() { fmt.Println("heartbeat canceled", id); return fail(context.Err()); } case <-timer.C {} }
  fmt.Println("heartbeat delivered", id); return ok();`

func TestHeartbeatCLIExtendsLeaseAndBoundsExecution(t *testing.T) {
	heartbeatSource(t, heartbeatDelivery)
	source, db := portableDB(t)
	id := portableStage(t, source, "private-heartbeat-payload")
	output, err := heartbeatCLI(t, source, "outbox:work", "--once", "--heartbeat", "auto", "--job-timeout", "3s").CombinedOutput()
	if err != nil || !bytes.Contains(output, []byte("heartbeat delivered "+id)) {
		t.Fatalf("long delivery: %v\n%s", err, output)
	}
	var count, occupied int
	if err = db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_job_outbox").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT occupied FROM kranbelk_sql_outbox_settings WHERE id=1").Scan(&occupied); err != nil || count != 0 || occupied != 0 {
		t.Fatal("heartbeat did not acknowledge/release capacity", count, occupied, err)
	}
	id = portableStage(t, source, "private-heartbeat-payload")
	output, err = heartbeatCLI(t, source, "outbox:work", "--once", "--heartbeat", "40ms", "--job-timeout", "120ms").CombinedOutput()
	if err == nil || bytes.Contains(output, []byte("private-heartbeat-payload")) {
		t.Fatalf("timeout succeeded or leaked payload: %v\n%s", err, output)
	}
	var state string
	var attempts int
	if err = db.QueryRow("SELECT state,attempts FROM kranbelk_sql_job_outbox WHERE id=?", id).Scan(&state, &attempts); err != nil || state != "leased" || attempts != 1 {
		t.Fatal("timeout acknowledged or retried", state, attempts, err)
	}
	if _, err = db.Exec("UPDATE kranbelk_sql_job_outbox SET lease_until_ns=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	output, err = heartbeatCLI(t, source, "outbox:work", "--once", "--heartbeat", "100ms", "--job-timeout", "3s").CombinedOutput()
	if err != nil || !bytes.Contains(output, []byte("heartbeat delivered "+id)) {
		t.Fatalf("recover: %v\n%s", err, output)
	}
}
func TestHeartbeatCLIResetsInheritedMode(t *testing.T) {
	body := `  fmt.Println("mode=" + os.Getenv("KRANBELK_OUTBOX_HEARTBEAT") + ",timeout=" + os.Getenv("KRANBELK_OUTBOX_JOB_TIMEOUT")); return ok();`
	heartbeatSource(t, body)
	source, _ := portableDB(t)
	portableStage(t, source, "fixed")
	output, err := heartbeatCLI(t, source, "outbox:work", "--once").CombinedOutput()
	if err != nil || !bytes.Contains(output, []byte("mode=off,timeout=\n")) {
		t.Fatalf("inherited mode enabled heartbeat: %v\n%s", err, output)
	}
	portableStage(t, source, "automatic")
	output, err = heartbeatCLI(t, source, "outbox:work", "--once", "--heartbeat", "auto").CombinedOutput()
	if err != nil || !bytes.Contains(output, []byte("mode=auto,timeout=15m\n")) {
		t.Fatalf("default job timeout not explicit: %v\n%s", err, output)
	}
	if output, err = heartbeatCLI(t, source, "outbox:failed").CombinedOutput(); err != nil || !bytes.Equal(bytes.TrimSpace(output), []byte("[]")) {
		t.Fatalf("administration inherited heartbeat controls: %v\n%s", err, output)
	}
}
func TestHeartbeatCLIRejectsArgumentsAndOldEntrypointBeforeBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell sentinel")
	}
	heartbeatSource(t, "")
	fake := filepath.Join(t.TempDir(), "no-build")
	marker := filepath.Join(t.TempDir(), "built")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n: > \"$OUTBOX_BUILD_MARKER\"\nexit 98\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := cli(t, "", args...)
		cmd.Env = append(cmd.Env, "KEIKA="+fake, "OUTBOX_BUILD_MARKER="+marker)
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid request succeeded %q: %s", args, output)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("invalid request started compiler", err)
		}
	}
	for _, args := range [][]string{
		{"outbox:work", "--heartbeat", ""}, {"outbox:work", "--heartbeat", "0s"}, {"outbox:work", "--heartbeat", "invalid"}, {"outbox:work", "--heartbeat", "21m"},
		{"outbox:work", "--job-timeout", "1s"}, {"outbox:work", "--heartbeat", "auto", "--job-timeout", ""}, {"outbox:work", "--heartbeat", "auto", "--job-timeout", "0s"}, {"outbox:work", "--heartbeat", "auto", "--job-timeout", "25h"}, {"outbox:work", "--heartbeat", "auto", "--shutdown-grace", "0s"},
	} {
		run(args...)
	}
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(data), "export const outboxHeartbeatVersion = 1;", "", 1)
	if err = os.WriteFile(path, []byte(stale), 0600); err != nil {
		t.Fatal(err)
	}
	run("outbox:work", "--heartbeat", "auto", "--once")
	if output, err := cli(t, "", "outbox:work", "--help").CombinedOutput(); err != nil || !bytes.Contains(output, []byte("--heartbeat")) || !bytes.Contains(output, []byte("--job-timeout")) {
		t.Fatalf("heartbeat help: %v\n%s", err, output)
	}
}
func TestHeartbeatEntrypointRejectsInvalidEnvironmentBeforeDatabase(t *testing.T) {
	heartbeatSource(t, "")
	app := os.Getenv("KRANBELK_OUTBOX_APP")
	binary := filepath.Join(t.TempDir(), "worker.exe")
	build := exec.Command(os.Getenv("KEIKA"), "build", "-o", binary, "app/outbox.km")
	build.Dir = app
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build direct worker: %v\n%s", err, output)
	}
	for _, knobs := range [][3]string{{"bad", "", "0"}, {"off", "1s", "0"}, {"0s", "1s", "0"}, {"400ms", "1s", "0"}, {"auto", "bad", "0"}, {"auto", "25h", "0"}, {"auto", "", "bad"}, {"off", "", "1"}} {
		path := filepath.Join(t.TempDir(), "must-not-open.db")
		cmd := exec.Command(binary)
		cmd.Dir = app
		cmd.Env = append(os.Environ(), "KRANBELK_DB_DSN="+path, "KRANBELK_OUTBOX_ACTION=work", "KRANBELK_OUTBOX_SCHEMA=0", "KRANBELK_OUTBOX_ONCE=1", "KRANBELK_OUTBOX_HEARTBEAT="+knobs[0], "KRANBELK_OUTBOX_JOB_TIMEOUT="+knobs[1], "KRANBELK_OUTBOX_DRAIN="+knobs[2])
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid environment accepted %q: %s", knobs, output)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("invalid heartbeat opened DB", knobs, err)
		}
	}
	path := filepath.Join(t.TempDir(), "must-not-open.db")
	if output, err := cli(t, path, "outbox:work", "--once", "--heartbeat", "400ms").CombinedOutput(); err == nil || !bytes.Contains(output, []byte("lease/3")) {
		t.Fatalf("relative interval not validated: %v\n%s", err, output)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("relative interval validation opened database", err)
	}
}
func TestHeartbeatCLIGracefulSignalStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM")
	}
	ready := filepath.Join(t.TempDir(), "ready")
	body := `  const ready = os.WriteFile("` + filepath.ToSlash(ready) + `", [byte(1)], 384); if (ready != nil) { return fail(ready); }
  <-context.Done(); return fail(context.Err());`
	heartbeatSource(t, body)
	source, db := portableDB(t)
	id := portableStage(t, source, "stop")
	cmd := heartbeatCLI(t, source, "outbox:work", "--heartbeat", "auto", "--shutdown-grace", "3s")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(ready); err != nil {
		t.Fatal("heartbeat worker not ready", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ordinary cancellation was reported as failure: %v\n%s", err, output.String())
		}
	case <-time.After(6 * time.Second):
		t.Fatal("heartbeat worker did not stop")
	}
	var state string
	var attempts int
	if err := db.QueryRow("SELECT state,attempts FROM kranbelk_sql_job_outbox WHERE id=?", id).Scan(&state, &attempts); err != nil || state != "leased" || attempts != 1 {
		t.Fatal("shutdown changed lease or attempts", state, attempts, err)
	}
}
