package croncli

import (
	"bytes"
	"context"
	"encoding/json"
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

func command(t *testing.T, directory string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "KRANBELK_SCHEDULER_ACTION=invalid", "KRANBELK_SCHEDULER_ONCE=invalid")
	return cmd
}
func cli(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	return command(t, os.Getenv("KRANBELK_CRON_APP"), args...)
}
func cronSource(t *testing.T, imports, registration string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("KRANBELK_CRON_TEMPLATES"), "cron.km"))
	if err != nil {
		t.Fatal(err)
	}
	source := imports + string(data)
	needle := "  // Register scheduler.cron(name, expression, task.handle) here before starting."
	if strings.Count(source, needle) != 1 {
		t.Fatal("missing cron registration hook")
	}
	source = strings.Replace(source, needle, registration+"\n"+needle, 1)
	if err = os.WriteFile(filepath.Join(os.Getenv("KRANBELK_CRON_APP"), "app/scheduler.km"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}

const fakeImport = "import { createFakeClock } from \"kranbelk\";\n"
const fakeStart = `  const clock = createFakeClock(time.Date(2026, time.January, 1, 23, 59, 0, 0, time.UTC)); scheduler.useClock(clock.now)?;`

func TestSchedulerGenerationProtectsSourceAndManifest(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "kinmokusei.toml")
	owned := []byte("application-owned manifest\n")
	if err := os.WriteFile(manifest, owned, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(success bool, args ...string) []byte {
		t.Helper()
		out, err := command(t, dir, args...).CombinedOutput()
		if (err == nil) != success {
			t.Fatalf("%q: %v\n%s", args, err, out)
		}
		return out
	}
	run(true, "make", "scheduler", "--backend", "cron", "--timezone", "Asia/Tokyo")
	path := filepath.Join(dir, "app/scheduler.km")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(original, []byte(`createCronTaskScheduler("Asia/Tokyo")`)) {
		t.Fatal("zone not generated")
	}
	run(false, "make", "scheduler", "--backend", "interval")
	for _, args := range [][]string{
		{"--backend", "unknown"}, {"--backend", "cron"}, {"--backend", "cron", "--timezone", "Local"}, {"--backend", "cron", "--timezone", "../UTC"}, {"--backend", "cron", "--timezone", `UTC"); panic("injected")`}, {"--backend", "cron", "--timezone", "No/Such_Zone"}, {"--backend", "interval", "--timezone", "UTC"}, {"--backend", "interval", "--timezone", ""},
	} {
		run(false, append([]string{"make", "scheduler", "--force"}, args...)...)
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(current, original) {
			t.Fatal("invalid/refused generation changed source", err)
		}
	}
	run(true, "make", "scheduler", "--backend", "interval", "--force")
	expected, err := os.ReadFile(filepath.Join(os.Getenv("KRANBELK_CRON_TEMPLATES"), "interval.km"))
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, expected) {
		t.Fatal("interval generation changed legacy template", err)
	}
	data, err := os.ReadFile(manifest)
	if err != nil || !bytes.Equal(data, owned) {
		t.Fatal("generation changed dependency manifest", err)
	}
	help := run(true, "make", "scheduler", "--help")
	if !bytes.Contains(help, []byte("--timezone")) || !bytes.Contains(help, []byte("--backend")) {
		t.Fatal("scheduler help missing options")
	}
}
func TestCronListIsMetadataOnlyAndWorkOverridesInheritedMode(t *testing.T) {
	cronSource(t, "", "")
	if output, err := cli(t, "schedule:list").CombinedOutput(); err != nil || !bytes.Equal(bytes.TrimSpace(output), []byte("[]")) {
		t.Fatalf("empty cron listing: %v\n%s", err, output)
	}
	cronSource(t, fakeImport, fakeStart+`
  scheduler.cron("second", "0 9 * * *", (context: contextpkg.Context): Result<void> => { fmt.Println("CALLBACK_MUST_NOT_RUN"); return fail(errors.New("cron handler failed")); })?;
  scheduler.cron("first", "* * * * *", (context: contextpkg.Context): Result<void> => { return ok(); })?;
  clock.advance(time.Minute)?;`)
	cmd := cli(t, "schedule:list")
	cmd.Env = append(cmd.Env, "KRANBELK_SCHEDULER_ACTION=work", "KRANBELK_SCHEDULER_ONCE=1")
	output, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(output, []byte("CALLBACK_MUST_NOT_RUN")) {
		t.Fatalf("listing ran callback: %v\n%s", err, output)
	}
	var rows []struct {
		Name, Expression, Timezone, NextRun string
		Running                             bool
	}
	if err = json.Unmarshal(output, &rows); err != nil || len(rows) != 2 {
		t.Fatalf("invalid cron metadata: %v\n%s", err, output)
	}
	if rows[0].Name != "second" || rows[0].Expression != "0 9 * * *" || rows[0].Timezone != "Asia/Tokyo" || rows[0].NextRun != "2026-01-02T00:00:00Z" || rows[0].Running || rows[1].Name != "first" || rows[1].NextRun != rows[0].NextRun {
		t.Fatalf("listing reordered or advanced schedules: %+v", rows)
	}
	cmd = cli(t, "schedule:work", "--once")
	cmd.Env = append(cmd.Env, "KRANBELK_SCHEDULER_ACTION=list", "KRANBELK_SCHEDULER_ONCE=0")
	if output, err = cmd.CombinedOutput(); err == nil || !bytes.Contains(output, []byte("cron handler failed")) {
		t.Fatalf("once did not propagate callback failure: %v\n%s", err, output)
	}
}
func TestCronOnceAndGeneratedTaskRegistration(t *testing.T) {
	cronSource(t, fakeImport, fakeStart+`
  scheduler.cron("success", "* * * * *", (context: contextpkg.Context): Result<void> => { fmt.Println("cron success"); return ok(); })?;
  clock.advance(time.Minute)?;`)
	if output, err := cli(t, "schedule:work", "--once").CombinedOutput(); err != nil || bytes.Count(output, []byte("cron success")) != 1 {
		t.Fatalf("once success: %v\n%s", err, output)
	}
	cronSource(t, fakeImport+"import { GenerateTask } from \"./tasks/reports/generate_task\";\n", fakeStart+`
  const task = new GenerateTask(); scheduler.cron("generated", "* * * * *", task.handle)?; clock.advance(time.Minute)?;`)
	if output, err := cli(t, "schedule:list").CombinedOutput(); err != nil || !bytes.Contains(output, []byte("generated")) {
		t.Fatalf("generated task listing: %v\n%s", err, output)
	}
	if output, err := cli(t, "schedule:work", "--once").CombinedOutput(); err == nil || !bytes.Contains(output, []byte("implement GenerateTask.handle")) {
		t.Fatalf("generated task did not execute its handler: %v\n%s", err, output)
	}
}
func TestCronInvalidEnvironmentPrecedesConfiguration(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "configured")
	cronSource(t, "", fmt.Sprintf("  const written = os.WriteFile(%q, [byte(1)], 384); if (written != nil) { return fail(written); }", marker))
	binary := filepath.Join(t.TempDir(), "scheduler.exe")
	build := exec.Command(os.Getenv("KEIKA"), "build", "-o", binary, "app/scheduler.km")
	build.Dir = os.Getenv("KRANBELK_CRON_APP")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("direct worker build: %v\n%s", err, output)
	}
	for _, knobs := range [][2]string{{"invalid", "0"}, {"work", "2"}, {"list", "1"}} {
		cmd := exec.Command(binary)
		cmd.Dir = build.Dir
		cmd.Env = append(os.Environ(), "KRANBELK_SCHEDULER_ACTION="+knobs[0], "KRANBELK_SCHEDULER_ONCE="+knobs[1])
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("invalid direct mode accepted %q: %s", knobs, output)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("invalid direct mode executed configuration", err)
		}
	}
}
func TestCronWorkerShutdownAndFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM")
	}
	for _, mode := range []string{"idle", "active", "failure", "forced"} {
		t.Run(mode, func(t *testing.T) {
			ready := filepath.Join(t.TempDir(), "ready")
			writeReady := fmt.Sprintf("const written = os.WriteFile(%q, [byte(1)], 384); if (written != nil) { return fail(written); }", ready)
			registration := fakeStart
			if mode == "idle" {
				registration += "\n  " + writeReady + ` scheduler.cron("future", "* * * * *", (context: contextpkg.Context): Result<void> => { return fail(errors.New("future callback ran")); })?;`
			} else {
				body := "<-context.Done(); return fail(context.Err());"
				if mode == "failure" {
					body = `<-context.Done(); return fail(errors.New("cron independent failure"));`
				}
				if mode == "forced" {
					body = "time.Sleep(10 * time.Second); return ok();"
				}
				registration += "\n  scheduler.cron(\"active\", \"* * * * *\", (context: contextpkg.Context): Result<void> => { " + writeReady + body + " })?; clock.advance(time.Minute)?;"
			}
			cronSource(t, fakeImport, registration)
			grace := "3s"
			if mode == "forced" {
				grace = "200ms"
			}
			cmd := cli(t, "schedule:work", "--shutdown-grace", grace)
			var output bytes.Buffer
			cmd.Stdout = &output
			cmd.Stderr = &output
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			t.Cleanup(func() {
				if cmd.Process.Signal(syscall.SIGTERM) != nil {
					return
				}
				select {
				case <-done:
					return
				case <-time.After(4 * time.Second):
				}
				_ = cmd.Process.Signal(syscall.SIGTERM)
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					_ = cmd.Process.Kill()
				}
			})
			deadline := time.Now().Add(60 * time.Second)
		readyLoop:
			for time.Now().Before(deadline) {
				if _, err := os.Stat(ready); err == nil {
					break readyLoop
				}
				select {
				case err := <-done:
					t.Fatalf("worker exited before ready: %v\n%s", err, output.String())
				default:
				}
				time.Sleep(20 * time.Millisecond)
			}
			if _, err := os.Stat(ready); err != nil {
				t.Fatal("worker not ready", err)
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if mode == "forced" {
					if err == nil || !bytes.Contains(output.Bytes(), []byte("exceeded shutdown grace")) {
						t.Fatalf("forced stop: %v\n%s", err, output.String())
					}
				} else if mode == "failure" {
					if err == nil || !bytes.Contains(output.Bytes(), []byte("cron independent failure")) {
						t.Fatalf("shutdown hid callback error: %v\n%s", err, output.String())
					}
				} else if err != nil {
					t.Fatalf("ordinary stop failed: %v\n%s", err, output.String())
				}
			case <-time.After(6 * time.Second):
				t.Fatal("cron worker did not stop")
			}
		})
	}
}
