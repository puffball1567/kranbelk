package outboxcli

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const batchDelivery = `  fmt.Println("batch handled", id); return ok();`

func batchSource(t *testing.T, portable bool, body string) {
	t.Helper()
	if portable {
		portableSource(t, body)
	} else {
		workerSource(t, body, false)
	}
}
func batchDatabase(t *testing.T, portable bool) (string, *sql.DB, string) {
	t.Helper()
	if portable {
		source, db := portableDB(t)
		return source, db, "kranbelk_sql_job_outbox"
	}
	source, db := database(t)
	return source, db, "kranbelk_job_outbox"
}
func batchStage(t *testing.T, portable bool, source string) string {
	t.Helper()
	if portable {
		return portableStage(t, source, "private-batch-payload")
	}
	return stage(t, source, "batch", "private-batch-payload")
}
func batchReady(t *testing.T) string {
	t.Helper()
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(t.TempDir(), "ready")
	old := "  let completed = 0;\n"
	if strings.Count(string(data), old) != 1 {
		t.Fatal("batch loop is unavailable")
	}
	replacement := old + fmt.Sprintf("  const ready = os.WriteFile(%q, [byte(1)], 384); if (ready != nil) { return fail(ready); }\n", ready)
	if err = os.WriteFile(path, []byte(strings.Replace(string(data), old, replacement, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	return ready
}
func TestOutboxBatchLimitsAndEligibleEmpty(t *testing.T) {
	for _, portable := range []bool{false, true} {
		t.Run(fmt.Sprintf("portable=%t", portable), func(t *testing.T) {
			batchSource(t, portable, batchDelivery)
			source, db, table := batchDatabase(t, portable)
			if output, err := cli(t, source, "outbox:work", "--stop-when-empty").CombinedOutput(); err != nil || bytes.Contains(output, []byte("batch handled")) {
				t.Fatalf("empty batch: %v\n%s", err, output)
			}
			first, second, third := batchStage(t, portable, source), batchStage(t, portable, source), batchStage(t, portable, source)
			output, err := cli(t, source, "outbox:work", "--max-jobs", "2").CombinedOutput()
			if err != nil || !bytes.Contains(output, []byte(first)) || !bytes.Contains(output, []byte(second)) || bytes.Contains(output, []byte(third)) || bytes.Contains(output, []byte("private-batch-payload")) {
				t.Fatalf("bounded batch: %v\n%s", err, output)
			}
			var state string
			var attempts, count int
			if err = db.QueryRow("SELECT state,attempts FROM "+table+" WHERE id=?", third).Scan(&state, &attempts); err != nil || state != "pending" || attempts != 0 {
				t.Fatal("limit consumed the next job", state, attempts, err)
			}
			if portable {
				var occupied int
				if err = db.QueryRow("SELECT occupied FROM kranbelk_sql_outbox_settings WHERE id=1").Scan(&occupied); err != nil || occupied != 1 {
					t.Fatal("batch did not release capacity", occupied, err)
				}
			}
			// Empty means no currently eligible job, including future retries.
			if _, err = db.Exec("UPDATE "+table+" SET available_ns=? WHERE id=?", time.Now().Add(time.Hour).UnixNano(), third); err != nil {
				t.Fatal(err)
			}
			if output, err = cli(t, source, "outbox:work", "--max-jobs", "5", "--stop-when-empty").CombinedOutput(); err != nil || bytes.Contains(output, []byte(third)) {
				t.Fatalf("future batch: %v\n%s", err, output)
			}
			if err = db.QueryRow("SELECT attempts FROM "+table+" WHERE id=?", third).Scan(&attempts); err != nil || attempts != 0 {
				t.Fatal("empty batch touched an ineligible job", attempts, err)
			}
			if _, err = db.Exec("UPDATE "+table+" SET available_ns=0 WHERE id=?", third); err != nil {
				t.Fatal(err)
			}
			if output, err = cli(t, source, "outbox:work", "--max-jobs", "5", "--stop-when-empty").CombinedOutput(); err != nil || !bytes.Contains(output, []byte(third)) {
				t.Fatalf("partial batch: %v\n%s", err, output)
			}
			if err = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
				t.Fatal("partial batch left eligible work", count, err)
			}
		})
	}
}
func TestOutboxBatchOnlyCountsAcknowledgedJobs(t *testing.T) {
	for _, portable := range []bool{false, true} {
		for _, ackFailure := range []bool{false, true} {
			t.Run(fmt.Sprintf("portable=%t/ack=%t", portable, ackFailure), func(t *testing.T) {
				body := batchDelivery
				if !ackFailure {
					body = `  return fail(errors.New("batch handler failed"));`
				}
				batchSource(t, portable, body)
				source, db, table := batchDatabase(t, portable)
				first, second := batchStage(t, portable, source), batchStage(t, portable, source)
				if ackFailure {
					if _, err := db.Exec("CREATE TRIGGER batch_reject_ack BEFORE DELETE ON " + table + " BEGIN SELECT RAISE(FAIL,'batch ack failed'); END"); err != nil {
						t.Fatal(err)
					}
				}
				output, err := cli(t, source, "outbox:work", "--max-jobs", "2", "--stop-when-empty").CombinedOutput()
				if err == nil || bytes.Contains(output, []byte("private-batch-payload")) {
					t.Fatalf("failed batch succeeded or leaked payload: %v\n%s", err, output)
				}
				var state string
				var attempts int
				if err = db.QueryRow("SELECT state,attempts FROM "+table+" WHERE id=?", first).Scan(&state, &attempts); err != nil || attempts != 1 {
					t.Fatal("failed job attempt", state, attempts, err)
				}
				expected := "pending"
				if ackFailure {
					expected = "leased"
				}
				if state != expected {
					t.Fatal("failure changed job recovery state", state, expected)
				}
				if err = db.QueryRow("SELECT state,attempts FROM "+table+" WHERE id=?", second).Scan(&state, &attempts); err != nil || state != "pending" || attempts != 0 {
					t.Fatal("batch continued after failure", state, attempts, err)
				}
			})
		}
	}
}
func TestOutboxBatchWaitsForProducerAndHonorsStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM")
	}
	for _, portable := range []bool{false, true} {
		for _, cancel := range []bool{false, true} {
			t.Run(fmt.Sprintf("portable=%t/cancel=%t", portable, cancel), func(t *testing.T) {
				batchSource(t, portable, batchDelivery)
				ready := batchReady(t)
				source, db, table := batchDatabase(t, portable)
				cmd := cli(t, source, "outbox:work", "--max-jobs", "2", "--shutdown-grace", "3s")
				output, done := startDrain(t, cmd, ready)
				if cancel {
					stopDrain(t, cmd)
				} else {
					first := batchStage(t, portable, source)
					deadline := time.Now().Add(5 * time.Second)
					var count int
					for time.Now().Before(deadline) {
						if err := db.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE id=?", first).Scan(&count); err != nil {
							t.Fatal(err)
						}
						if count == 0 {
							break
						}
						time.Sleep(20 * time.Millisecond)
					}
					if count != 0 {
						t.Fatal("batch did not acknowledge the first independent job")
					}
					select {
					case err := <-done:
						t.Fatalf("batch exited below its limit: %v\n%s", err, output.String())
					default:
					}
					batchStage(t, portable, source)
				}
				if err := waitDrain(t, done); err != nil {
					t.Fatalf("batch wait/stop: %v\n%s", err, output.String())
				}
				var count int
				if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
					t.Fatal("batch wait/stop left jobs", count, err)
				}
			})
		}
	}
}
func TestPortableBatchHeartbeatAndDrain(t *testing.T) {
	t.Run("heartbeat", func(t *testing.T) {
		heartbeatSource(t, heartbeatDelivery)
		source, db := portableDB(t)
		first, second, third := portableStage(t, source, "private-batch-payload"), portableStage(t, source, "private-batch-payload"), portableStage(t, source, "private-batch-payload")
		output, err := cli(t, source, "outbox:work", "--max-jobs", "2", "--heartbeat", "auto", "--job-timeout", "3s").CombinedOutput()
		if err != nil || !bytes.Contains(output, []byte(first)) || !bytes.Contains(output, []byte(second)) || bytes.Contains(output, []byte(third)) {
			t.Fatalf("heartbeat batch: %v\n%s", err, output)
		}
		var attempts int
		if err = db.QueryRow("SELECT attempts FROM kranbelk_sql_job_outbox WHERE id=?", third).Scan(&attempts); err != nil || attempts != 0 {
			t.Fatal("heartbeat limit consumed the next job", attempts, err)
		}
	})
	t.Run("drain", func(t *testing.T) {
		ready, release := drainSource(t)
		source, db := portableDB(t)
		active, waiting := portableStage(t, source, "private-batch-payload"), portableStage(t, source, "private-batch-payload")
		cmd := cli(t, source, "outbox:work", "--max-jobs", "2", "--heartbeat", "auto", "--drain", "--job-timeout", "10s", "--shutdown-grace", "6s")
		output, done := startDrain(t, cmd, ready)
		stopDrain(t, cmd)
		time.Sleep(1100 * time.Millisecond)
		if err := os.WriteFile(release, []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
		if err := waitDrain(t, done); err != nil {
			t.Fatalf("batch drain: %v\n%s", err, output.String())
		}
		var count, attempts int
		if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_sql_job_outbox WHERE id=?", active).Scan(&count); err != nil || count != 0 {
			t.Fatal("batch drain did not acknowledge active job", count, err)
		}
		if err := db.QueryRow("SELECT attempts FROM kranbelk_sql_job_outbox WHERE id=?", waiting).Scan(&attempts); err != nil || attempts != 0 {
			t.Fatal("batch drain claimed after stop", attempts, err)
		}
	})
}
func TestOutboxBatchArgumentsAndCapabilities(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell sentinel")
	}
	portableSource(t, batchDelivery)
	fake, marker := filepath.Join(t.TempDir(), "compiler"), filepath.Join(t.TempDir(), "built")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n: > \"$OUTBOX_BUILD_MARKER\"\nexit 98\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := cli(t, "", args...)
		cmd.Env = append(cmd.Env, "KEIKA="+fake, "OUTBOX_BUILD_MARKER="+marker)
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid batch succeeded %q: %s", args, output)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("invalid batch started compiler", err)
		}
	}
	for _, limit := range []string{"", "0", "-1", "+1", "01", "1.0", "1000001", "999999999999999999999999"} {
		run("outbox:work", "--max-jobs", limit)
	}
	run("outbox:work", "--once", "--max-jobs", "1")
	run("outbox:work", "--once", "--stop-when-empty")
	run("outbox:work", "--max-jobs", "1", "--shutdown-grace", "0s")
	path := filepath.Join(os.Getenv("KRANBELK_OUTBOX_APP"), "app/outbox.km")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(data), "export const outboxWorkerVersion = 1;", "", 1)
	if stale == string(data) {
		t.Fatal("missing worker capability")
	}
	if err = os.WriteFile(path, []byte(stale), 0600); err != nil {
		t.Fatal(err)
	}
	run("outbox:work", "--max-jobs", "1")
	run("outbox:work", "--stop-when-empty")
	run("outbox:work", "--heartbeat", "auto", "--drain", "--max-jobs", "1")
	legacy := cli(t, "", "outbox:work", "--once")
	legacy.Env = append(legacy.Env, "KEIKA="+fake, "OUTBOX_BUILD_MARKER="+marker)
	if output, err := legacy.CombinedOutput(); err == nil {
		t.Fatalf("sentinel unexpectedly succeeded: %s", output)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("ordinary worker incorrectly requires batch capability", err)
	}
	if output, err := cli(t, "", "outbox:work", "--help").CombinedOutput(); err != nil || !bytes.Contains(output, []byte("--max-jobs")) || !bytes.Contains(output, []byte("--stop-when-empty")) {
		t.Fatalf("batch help: %v\n%s", err, output)
	}
}
func TestOutboxBatchEnvironmentBeforeDatabase(t *testing.T) {
	for _, portable := range []bool{false, true} {
		t.Run(fmt.Sprintf("portable=%t", portable), func(t *testing.T) {
			batchSource(t, portable, batchDelivery)
			binary := filepath.Join(t.TempDir(), "worker.exe")
			build := exec.Command(os.Getenv("KEIKA"), "build", "-o", binary, "app/outbox.km")
			build.Dir = os.Getenv("KRANBELK_OUTBOX_APP")
			if output, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build direct batch worker: %v\n%s", err, output)
			}
			for _, knobs := range [][3]string{{"-1", "0", "0"}, {"01", "0", "0"}, {"+1", "0", "0"}, {"1000001", "0", "0"}, {"invalid", "0", "0"}, {"0", "yes", "0"}, {"1", "0", "1"}, {"0", "1", "1"}, {"0", "0", "invalid"}} {
				source := filepath.Join(t.TempDir(), "must-not-open.db")
				cmd := exec.Command(binary)
				cmd.Dir = build.Dir
				cmd.Env = append(os.Environ(), "KRANBELK_DB_DSN="+source, "KRANBELK_OUTBOX_ACTION=work", "KRANBELK_OUTBOX_SCHEMA=0", "KRANBELK_OUTBOX_ONCE="+knobs[2], "KRANBELK_OUTBOX_MAX_JOBS="+knobs[0], "KRANBELK_OUTBOX_STOP_WHEN_EMPTY="+knobs[1], "KRANBELK_OUTBOX_HEARTBEAT=off", "KRANBELK_OUTBOX_JOB_TIMEOUT=", "KRANBELK_OUTBOX_DRAIN=0")
				if output, err := cmd.CombinedOutput(); err == nil {
					t.Fatalf("invalid batch environment accepted %q: %s", knobs, output)
				}
				if _, err := os.Stat(source); !os.IsNotExist(err) {
					t.Fatal("invalid batch environment opened database", knobs, err)
				}
			}
		})
	}
}
