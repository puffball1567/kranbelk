package outboxcli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A file gate lets the test observe a real stopping worker beyond its first
// lease, then decide whether to finish the handler or exercise the stop bound.
func drainSource(t *testing.T) (string, string) {
	t.Helper()
	ready, release := filepath.Join(t.TempDir(), "ready"), filepath.Join(t.TempDir(), "release")
	body := fmt.Sprintf(`  const written = os.WriteFile(%q, [byte(1)], 384); if (written != nil) { return fail(written); }
  const ticker = time.NewTicker(10 * time.Millisecond); defer ticker.Stop();
  while (true) {
    const [_, waiting] = os.Stat(%q);
    if (waiting == nil) { return ok(); }
    if (!os.IsNotExist(waiting)) { return fail(waiting); }
    select { case <-context.Done() { return fail(context.Err()); } case <-ticker.C {} }
  }
  return ok();`, ready, release)
	heartbeatSource(t, body)
	return ready, release
}
func startDrain(t *testing.T, cmd *exec.Cmd, ready string) (*bytes.Buffer, <-chan error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM")
	}
	output := new(bytes.Buffer)
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(ready); err == nil {
			return output, done
		}
		select {
		case err := <-done:
			t.Fatalf("worker exited before ready: %v\n%s", err, output.String())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("draining worker not ready")
	return output, done
}
func stopDrain(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
}
func waitDrain(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(8 * time.Second):
		t.Fatal("draining worker did not stop")
		return nil
	}
}
func TestDrainCLICompletesActiveAndLeavesNextPending(t *testing.T) {
	for _, once := range []bool{false, true} {
		t.Run(fmt.Sprintf("once=%t", once), func(t *testing.T) {
			ready, release := drainSource(t)
			source, db := portableDB(t)
			active := portableStage(t, source, "private-active-payload")
			args := []string{"outbox:work", "--heartbeat", "auto", "--drain", "--job-timeout", "10s", "--shutdown-grace", "6s"}
			if once {
				args = append(args, "--once")
			}
			cmd := heartbeatCLI(t, source, args...)
			output, done := startDrain(t, cmd, ready)
			waiting := portableStage(t, source, "private-waiting-payload")
			stopDrain(t, cmd)
			// Renewal must continue while shutdown is pending.
			time.Sleep(1300 * time.Millisecond)
			select {
			case err := <-done:
				t.Fatalf("drain ended before release: %v\n%s", err, output.String())
			default:
			}
			var state string
			var attempts int
			var until int64
			if err := db.QueryRow("SELECT state,attempts,lease_until_ns FROM kranbelk_sql_job_outbox WHERE id=?", active).Scan(&state, &attempts, &until); err != nil || state != "leased" || attempts != 1 || until <= time.Now().UnixNano() {
				t.Fatal("drain lost its active lease", state, attempts, until, err)
			}
			if err := os.WriteFile(release, []byte{1}, 0600); err != nil {
				t.Fatal(err)
			}
			if err := waitDrain(t, done); err != nil {
				t.Fatalf("drain completion: %v\n%s", err, output.String())
			}
			var count, occupied int
			if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_job_outbox WHERE id=?", active).Scan(&count); err != nil || count != 0 {
				t.Fatal("completed drain job was not acknowledged", count, err)
			}
			if err := db.QueryRow("SELECT state,attempts FROM kranbelk_sql_job_outbox WHERE id=?", waiting).Scan(&state, &attempts); err != nil || state != "pending" || attempts != 0 {
				t.Fatal("drain consumed the next job", state, attempts, err)
			}
			if err := db.QueryRow("SELECT occupied FROM kranbelk_sql_outbox_settings WHERE id=1").Scan(&occupied); err != nil || occupied != 1 {
				t.Fatal("drain capacity accounting", occupied, err)
			}
			if bytes.Contains(output.Bytes(), []byte("private-")) {
				t.Fatal("drain output exposed payload")
			}
		})
	}
}
func TestDrainCLIBoundedStopAndRecovery(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprintf("timeout=%t", timeout), func(t *testing.T) {
			ready, release := drainSource(t)
			source, db := portableDB(t)
			id := portableStage(t, source, "private-bounded-payload")
			jobTimeout, grace := "10s", "200ms"
			if timeout {
				jobTimeout, grace = "1s", "3s"
			}
			cmd := heartbeatCLI(t, source, "outbox:work", "--heartbeat", "auto", "--drain", "--job-timeout", jobTimeout, "--shutdown-grace", grace)
			output, done := startDrain(t, cmd, ready)
			stopDrain(t, cmd)
			if err := waitDrain(t, done); err == nil {
				t.Fatalf("bounded drain unexpectedly succeeded: %s", output.String())
			}
			expected := "exceeded shutdown grace"
			if timeout {
				expected = "deadline exceeded"
			}
			if !bytes.Contains(output.Bytes(), []byte(expected)) || bytes.Contains(output.Bytes(), []byte("private-bounded-payload")) {
				t.Fatalf("wrong drain stop result: %s", output.String())
			}
			var state string
			var attempts int
			if err := db.QueryRow("SELECT state,attempts FROM kranbelk_sql_job_outbox WHERE id=?", id).Scan(&state, &attempts); err != nil || state != "leased" || attempts != 1 {
				t.Fatal("bounded drain acknowledged or retried", state, attempts, err)
			}
			if _, err := db.Exec("UPDATE kranbelk_sql_job_outbox SET lease_until_ns=1 WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(release, []byte{1}, 0600); err != nil {
				t.Fatal(err)
			}
			outputBytes, err := heartbeatCLI(t, source, "outbox:work", "--once", "--heartbeat", "auto").CombinedOutput()
			if err != nil {
				t.Fatalf("recover bounded drain: %v\n%s", err, outputBytes)
			}
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_job_outbox").Scan(&count); err != nil || count != 0 {
				t.Fatal("bounded drain recovery failed", count, err)
			}
		})
	}
}
func TestDrainCLIRejectsUnsupportedModeBeforeBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell sentinel")
	}
	heartbeatSource(t, "")
	fake, marker := filepath.Join(t.TempDir(), "compiler"), filepath.Join(t.TempDir(), "built")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n: > \"$OUTBOX_BUILD_MARKER\"\nexit 98\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := cli(t, "", args...)
		cmd.Env = append(cmd.Env, "KEIKA="+fake, "OUTBOX_BUILD_MARKER="+marker)
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid drain succeeded %q: %s", args, output)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("unsupported drain started compiler", err)
		}
	}
	run("outbox:work", "--drain")
	run("queue:work", "--drain")
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(data), "export const outboxDrainVersion = 1;", "", 1)
	if stale == string(data) {
		t.Fatal("missing drain capability marker")
	}
	if err = os.WriteFile(path, []byte(stale), 0600); err != nil {
		t.Fatal(err)
	}
	run("outbox:work", "--heartbeat", "auto", "--drain")
	// Prior heartbeat entrypoints remain usable without requesting drain.
	legacy := cli(t, "", "outbox:work", "--heartbeat", "auto", "--once")
	legacy.Env = append(legacy.Env, "KEIKA="+fake, "OUTBOX_BUILD_MARKER="+marker)
	if output, err := legacy.CombinedOutput(); err == nil {
		t.Fatalf("compiler sentinel unexpectedly succeeded: %s", output)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("ordinary heartbeat incorrectly requires the drain capability", err)
	}
	if output, err := cli(t, "", "outbox:work", "--help").CombinedOutput(); err != nil || !bytes.Contains(output, []byte("--drain")) {
		t.Fatalf("drain help: %v\n%s", err, output)
	}
}
