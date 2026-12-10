package backgroundcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

func command(t *testing.T, directory string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "KRANBELK_WORKER_ONCE=0", "KRANBELK_SCHEDULER_ONCE=0", "KRANBELK_WORKER_MAX_JOBS=9")
	return cmd
}

func run(t *testing.T, directory string, want string, succeeds bool, args ...string) {
	t.Helper()
	output, err := command(t, directory, args...).CombinedOutput()
	if (err == nil) != succeeds || !strings.Contains(string(output), want) {
		t.Fatalf("%v: err = %v, want success %t containing %q; output:\n%s", args, err, succeeds, want, output)
	}
}

func template(t *testing.T, name, extraImports, beforeRun string) string {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(os.Getenv("KRANBELK_BACKGROUND_TEMPLATES"), name+".km"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(extraImports, "\n") {
		if strings.HasPrefix(line, "import ") && strings.Contains(string(contents), line+"\n") {
			extraImports = strings.ReplaceAll(extraImports, line+"\n", "")
		}
	}
	source := extraImports + string(contents)
	needle := "  return " + map[string]string{"worker": "worker", "scheduler": "scheduler"}[name] + ".run(context);"
	if !strings.Contains(source, needle) {
		t.Fatalf("generated %s entrypoint has no run call", name)
	}
	return strings.Replace(source, needle, beforeRun+"\n"+needle, 1)
}

func writeEntry(t *testing.T, name, source string) string {
	t.Helper()
	app := os.Getenv("KRANBELK_BACKGROUND_APP")
	path := filepath.Join(app, "app", name+".km")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestBackgroundCommandValidation(t *testing.T) {
	for _, name := range []string{"queue:work", "schedule:work", "outbox:work"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			run(t, dir, "--shutdown-grace", true, name, "--help")
			for _, duration := range []string{"0s", "-1s", "invalid"} {
				run(t, dir, "positive duration", false, name, "--shutdown-grace", duration)
			}
			run(t, dir, "error:", false, name, "unexpected")
			run(t, dir, "unavailable", false, name)
			entry := "worker.km"
			if name == "schedule:work" {
				entry = "scheduler.km"
			}
			if name == "outbox:work" {
				entry = "outbox.km"
			}
			if err := os.MkdirAll(filepath.Join(dir, "app", entry), 0o755); err != nil {
				t.Fatal(err)
			}
			run(t, dir, "regular file", false, name)
		})
	}
}

func TestOutboxAdminEntrypointAndHelp(t *testing.T) {
	for _, name := range []string{"outbox:failed", "outbox:retry"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			flag := "--limit"
			args := []string{name}
			if name == "outbox:retry" {
				flag = "--receipt"
				args = append(args, "--id", strings.Repeat("A", 26), "--receipt", "legacy")
			}
			run(t, dir, flag, true, name, "--help")
			run(t, dir, "unavailable", false, args...)
			if err := os.MkdirAll(filepath.Join(dir, "app", "outbox.km"), 0o755); err != nil {
				t.Fatal(err)
			}
			run(t, dir, "regular file", false, args...)
		})
	}
}

func TestBackgroundWorkerOnceAndFailure(t *testing.T) {
	source := template(t, "worker", "import go errors from \"errors\";\n", "")
	source = strings.Replace(source, "createMemoryJobQueue,", "Job, enqueueJob, createMemoryJobQueue,", 1)
	registration := `
  worker.handle("example", (context: contextpkg.Context, payload: bstring): Result<void> => {
    fmt.Println("processed " + payload);
    return ok();
  })?;
  enqueueJob(queue.adapter(), context, new Job("example", "first"))?;
  enqueueJob(queue.adapter(), context, new Job("example", "second"))?;
  enqueueJob(queue.adapter(), context, new Job("example", "third"))?;
`
	source = strings.Replace(source, "  // Import generated job classes", registration+"  // Import generated job classes", 1)
	app := writeEntry(t, "worker", source)
	output, err := command(t, app, "queue:work", "--once").CombinedOutput()
	if err != nil || !strings.Contains(string(output), "processed first") || strings.Contains(string(output), "processed second") {
		t.Fatalf("worker --once: %v\n%s", err, output)
	}
	output, err = command(t, app, "queue:work", "--max-jobs", "2").CombinedOutput()
	if err != nil || !strings.Contains(string(output), "processed first") || !strings.Contains(string(output), "processed second") || strings.Contains(string(output), "processed third") {
		t.Fatalf("worker --max-jobs: %v\n%s", err, output)
	}

	source = strings.Replace(source, "return ok();", `return fail(errors.New("handler failed"));`, 1)
	writeEntry(t, "worker", source)
	run(t, app, "handler failed", false, "queue:work", "--once")
	run(t, app, "handler failed", false, "queue:work", "--max-jobs", "2")
	writeEntry(t, "worker", "invalid Kinmokusei source")
	run(t, app, "error:", false, "queue:work", "--once")
}

func TestGeneratedJobRegistersWithWorker(t *testing.T) {
	source := template(t, "worker", "import { SendJob } from \"./jobs/reports/send_job\";\n", "")
	source = strings.Replace(source, "createMemoryJobQueue,", "Job, enqueueJob, createMemoryJobQueue,", 1)
	registration := `
  const send = new SendJob();
  worker.handle("reports.send", send.handle)?;
  enqueueJob(queue.adapter(), context, new Job("reports.send", "42"))?;
`
	source = strings.Replace(source, "  // Import generated job classes", registration+"  // Import generated job classes", 1)
	app := writeEntry(t, "worker", source)
	run(t, app, "implement SendJob.handle", false, "queue:work", "--once")
}

func TestBackgroundSchedulerOnceAndFailure(t *testing.T) {
	app := writeEntry(t, "scheduler", template(t, "scheduler", "", ""))
	run(t, app, "scheduler has no tasks", false, "schedule:work", "--once")
	source := template(t, "scheduler", "import go time from \"time\";\nimport go errors from \"errors\";\n", "")
	source = strings.Replace(source, "createTaskScheduler }", "createFakeClock, createTaskScheduler }", 1)
	registration := `
  const clock = createFakeClock(time.Unix(0, 0));
  scheduler.useClock(clock.now)?;
  scheduler.every("example", time.Hour, (context: contextpkg.Context): Result<void> => {
    fmt.Println("scheduled task ran");
    return ok();
  })?;
  clock.advance(time.Hour)?;
`
	source = strings.Replace(source, "  // Register scheduler.every", registration+"  // Register scheduler.every", 1)
	writeEntry(t, "scheduler", source)
	output, err := command(t, app, "schedule:work", "--once").CombinedOutput()
	if err != nil || strings.Count(string(output), "scheduled task ran") != 1 {
		t.Fatalf("scheduler --once: %v\n%s", err, output)
	}
	writeEntry(t, "scheduler", strings.Replace(source, "  clock.advance(time.Hour)?;", "", 1))
	output, err = command(t, app, "schedule:work", "--once").CombinedOutput()
	if err != nil || strings.Contains(string(output), "scheduled task ran") {
		t.Fatalf("scheduler ran a task before its first interval: %v\n%s", err, output)
	}
	source = strings.Replace(source, "return ok();", `return fail(errors.New("task failed"));`, 1)
	writeEntry(t, "scheduler", source)
	run(t, app, "task failed", false, "schedule:work", "--once")
}

func TestTaskGenerationSafety(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "--force", true, "make", "task", "--help")
	run(t, dir, "task", true, "make", "--help")
	for _, name := range []string{"../Escape", "Tasks/../Escape", "/Escape", "Task", "bad.name", "task;echo"} {
		run(t, dir, "invalid artifact name", false, "make", "task", name)
	}
	run(t, dir, "error:", false, "make", "task")
	run(t, dir, "error:", false, "make", "task", "One", "Two")
	run(t, dir, "generate_task.km", true, "make", "task", `Reports\GenerateTask`)
	path := filepath.Join(dir, "app", "tasks", "reports", "generate_task.km")
	const sentinel = "application-owned implementation\n"
	if err := os.WriteFile(path, []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "already exists", false, "make", "task", "Reports/Generate")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != sentinel {
		t.Fatalf("generation overwrote existing implementation: %v, %q", err, got)
	}
	run(t, dir, "generate_task.km", true, "make", "task", "Reports/Generate", "--force")
	got, err = os.ReadFile(path)
	if err != nil || !strings.Contains(string(got), "class GenerateTask") || strings.Contains(string(got), sentinel) {
		t.Fatalf("explicit overwrite failed: %v, %s", err, got)
	}
}

func TestScheduleListValidationAndLegacyEntrypoint(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "--shutdown-grace", true, "schedule:list", "--help")
	for _, duration := range []string{"0s", "-1s", "invalid"} {
		run(t, dir, "positive duration", false, "schedule:list", "--shutdown-grace", duration)
	}
	run(t, dir, "error:", false, "schedule:list", "unexpected")
	run(t, dir, "error:", false, "schedule:list", "--once")
	run(t, dir, "unavailable", false, "schedule:list")
	path := filepath.Join(dir, "app", "scheduler.km")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "regular file", false, "schedule:list")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"", "// export const schedulerControlVersion = 1;\n", "export const schedulerControlVersion = 2;\n"} {
		source := marker + "import go fmt from \"fmt\";\nfunction main(): void { fmt.Println(\"UNSAFE_LEGACY_EXECUTED\"); }\n"
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		output, err := command(t, dir, "schedule:list").CombinedOutput()
		if err == nil || !strings.Contains(string(output), "does not support schedule listing") || strings.Contains(string(output), "UNSAFE_LEGACY_EXECUTED") {
			t.Fatalf("listing executed an incompatible entrypoint: %v\n%s", err, output)
		}
	}
}

func TestScheduleListDoesNotExecuteCallbacks(t *testing.T) {
	app := writeEntry(t, "scheduler", template(t, "scheduler", "", ""))
	output, err := command(t, app, "schedule:list").CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "[]" {
		t.Fatalf("empty list: %v\n%s", err, output)
	}
	source := template(t, "scheduler", "import go errors from \"errors\";\n", "")
	source = strings.Replace(source, "createTaskScheduler }", "createFakeClock, createTaskScheduler }", 1)
	registration := `
  const clock = createFakeClock(time.Unix(0, 0));
  scheduler.useClock(clock.now)?;
  scheduler.every("second", 2 * time.Hour, (context: contextpkg.Context): Result<void> => {
    fmt.Println("CALLBACK_MUST_NOT_RUN");
    return fail(errors.New("business failure"));
  })?;
  scheduler.every("first", time.Hour, (context: contextpkg.Context): Result<void> => {
    fmt.Println("CALLBACK_MUST_NOT_RUN");
    return ok();
  })?;
  clock.advance(3 * time.Hour)?;
`
	source = strings.Replace(source, "  // Register scheduler.every", registration+"  // Register scheduler.every", 1)
	writeEntry(t, "scheduler", source)
	cmd := command(t, app, "schedule:list")
	cmd.Env = append(os.Environ(), "KRANBELK_SCHEDULER_ONCE=1", "KRANBELK_SCHEDULER_ACTION=work")
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("listing ran a due task or failed: %v\n%s", err, output)
	}
	var listed []struct {
		Name     string
		Interval string
		NextRun  string
		Running  bool
	}
	if err := json.Unmarshal(output, &listed); err != nil || len(listed) != 2 {
		t.Fatalf("listing is not a JSON schedule array: %v\n%s", err, output)
	}
	if listed[0].Name != "second" || listed[0].Interval != "2h0m0s" || listed[0].NextRun != "1970-01-01T02:00:00Z" || listed[0].Running || listed[1].Name != "first" || listed[1].Interval != "1h0m0s" || listed[1].NextRun != "1970-01-01T01:00:00Z" || listed[1].Running {
		t.Fatalf("listing reordered or rescheduled tasks: %+v", listed)
	}
	// Work must override an inherited list action and propagate the real handler error.
	cmd = command(t, app, "schedule:work", "--once")
	cmd.Env = append(os.Environ(), "KRANBELK_SCHEDULER_ACTION=list", "KRANBELK_SCHEDULER_ONCE=0")
	output, err = cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "business failure") || strings.Count(string(output), "CALLBACK_MUST_NOT_RUN") != 1 {
		t.Fatalf("work inherited list mode or lost failure: %v\n%s", err, output)
	}
	writeEntry(t, "scheduler", "export const schedulerControlVersion = 1;\ninvalid Kinmokusei source")
	run(t, app, "error:", false, "schedule:list")
}

func TestGeneratedTaskWithScheduler(t *testing.T) {
	app := os.Getenv("KRANBELK_BACKGROUND_APP")
	path := filepath.Join(app, "app", "tasks", "reports", "generate_task.km")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(path, original, 0o644); err != nil {
			t.Error(err)
		}
	})
	source := template(t, "scheduler", "import { GenerateTask } from \"./tasks/reports/generate_task\";\nimport go time from \"time\";\n", "")
	source = strings.Replace(source, "createTaskScheduler }", "createFakeClock, createTaskScheduler }", 1)
	registration := `
  const clock = createFakeClock(time.Unix(0, 0));
  scheduler.useClock(clock.now)?;
  const task = new GenerateTask();
  scheduler.every("reports.generate", time.Hour, task.handle)?;
`
	source = strings.Replace(source, "  // Register scheduler.every", registration+"  // Register scheduler.every", 1)
	writeEntry(t, "scheduler", source)
	// Registration alone must not run even an unimplemented handler.
	run(t, app, "", true, "schedule:work", "--once")
	source = strings.Replace(source, "  // Register scheduler.every", "  clock.advance(time.Hour)?;\n  // Register scheduler.every", 1)
	writeEntry(t, "scheduler", source)
	run(t, app, "implement GenerateTask.handle", false, "schedule:work", "--once")
	implemented := "import go fmt from \"fmt\";\n" + strings.Replace(string(original),
		`return fail(errors.New("implement GenerateTask.handle"));`,
		`fmt.Println("generated task ran"); return ok();`, 1)
	if err := os.WriteFile(path, []byte(implemented), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := command(t, app, "schedule:work", "--once").CombinedOutput()
	if err != nil || strings.Count(string(output), "generated task ran") != 1 {
		t.Fatalf("generated task did not run exactly once: %v\n%s", err, output)
	}
	failed := strings.Replace(implemented, `fmt.Println("generated task ran"); return ok();`,
		`return fail(errors.New("task storage failed"));`, 1)
	if err := os.WriteFile(path, []byte(failed), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, app, "task storage failed", false, "schedule:work", "--once")
}

// Start an actual CLI process, wait until its compiled child has installed its
// signal handling, and signal only the CLI (not the terminal process group).
func signalProcess(t *testing.T, name, source, grace string, signals int, succeeds bool, want string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("os.Process.Signal cannot forward POSIX signals on Windows")
	}
	entry := "worker"
	if name == "schedule:work" {
		entry = "scheduler"
	}
	app := writeEntry(t, entry, source)
	cmd := command(t, app, name, "--shutdown-grace", grace)
	// A continuous command must override inherited one-shot settings.
	cmd.Env = append(os.Environ(), "KRANBELK_WORKER_ONCE=1", "KRANBELK_SCHEDULER_ONCE=1")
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
	ready := make(chan string, 1)
	scanned := make(chan struct{})
	go func() {
		defer close(scanned)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "ready ") {
				ready <- scanner.Text()
			}
		}
	}()
	var executable string
	childFinished := false
	select {
	case line := <-ready:
		parts := strings.SplitN(line, " ", 3)
		pid, err := strconv.Atoi(parts[1])
		if err != nil || len(parts) != 3 {
			t.Fatalf("invalid readiness: %q", line)
		}
		executable = parts[2]
		child, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if !childFinished {
				_ = child.Kill()
			}
		})
	case <-scanned:
		_ = cmd.Wait()
		t.Fatalf("CLI exited before readiness: %s", &stderr)
	case <-time.After(60 * time.Second):
		t.Fatal("timed out waiting for child readiness")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if signals == 2 {
		time.Sleep(50 * time.Millisecond)
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
	}
	finished := make(chan error, 1)
	go func() { finished <- cmd.Wait() }()
	select {
	case err := <-finished:
		childFinished = true
		if (err == nil) != succeeds || !strings.Contains(stderr.String(), want) {
			t.Fatalf("shutdown: %v, want success %t containing %q; stderr: %s", err, succeeds, want, &stderr)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("CLI did not stop after shutdown signal")
	}
	if _, err := os.Stat(filepath.Dir(executable)); !os.IsNotExist(err) {
		t.Fatalf("temporary executable directory remains: %v", err)
	}
}

const readySource = `
  const [executable, executableError] = os.Executable();
  if (executableError != nil) { return fail(executableError); }
  fmt.Printf("ready %d %s\n", os.Getpid(), executable);
`

func TestBackgroundSignalShutdown(t *testing.T) {
	for _, entry := range []string{"worker", "scheduler"} {
		t.Run(entry, func(t *testing.T) {
			setup := ""
			if entry == "scheduler" {
				setup = `scheduler.every("example", time.Hour, (context: contextpkg.Context): Result<void> => { return ok(); })?;`
			}
			source := template(t, entry, "import go time from \"time\";\n", readySource+setup)
			signalProcess(t, map[string]string{"worker": "queue:work", "scheduler": "schedule:work"}[entry], source, "2s", 1, true, "")
		})
	}
}

func TestBackgroundActiveHandlerShutdown(t *testing.T) {
	source := template(t, "worker", "", "")
	source = strings.Replace(source, "createMemoryJobQueue,", "Job, enqueueJob, createMemoryJobQueue,", 1)
	registration := `
  worker.handle("example", (context: contextpkg.Context, payload: bstring): Result<void> => {
` + readySource + `
    <-context.Done();
    fmt.Fprintln(os.Stderr, "handler cleanup");
    return fail(context.Err());
  })?;
  enqueueJob(queue.adapter(), context, new Job("example", ""))?;
`
	source = strings.Replace(source, "  // Import generated job classes", registration+"  // Import generated job classes", 1)
	signalProcess(t, "queue:work", source, "2s", 1, true, "handler cleanup")
}

func TestBackgroundShutdownPreservesUnrelatedFailure(t *testing.T) {
	source := template(t, "worker", "import go errors from \"errors\";\n", "")
	injection := readySource + `
  <-context.Done();
  return fail(errors.Join(context.Err(), errors.New("cleanup failed")));
`
	source = strings.Replace(source, "  return worker.run(context);", injection, 1)
	signalProcess(t, "queue:work", source, "2s", 1, false, "cleanup failed")
}

func TestBackgroundForcedShutdown(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			source := template(t, "worker", "import go time from \"time\";\n", "")
			injection := "  signal.Ignore(os.Interrupt, syscall.SIGTERM);\n" + readySource + "  time.Sleep(time.Hour);\n"
			source = strings.Replace(source, "  // This queue", injection+"  // This queue", 1)
			grace, want := "100ms", "exceeded shutdown grace"
			if count == 2 {
				grace, want = "10s", "second signal"
			}
			signalProcess(t, "queue:work", source, grace, count, false, want)
		})
	}
}

func TestWorkerLimitValidationBeforeBuild(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "--max-jobs", true, "queue:work", "--help")
	for _, limit := range []string{"", "0", "-1", "1000001", "999999999999999999999999999999", "+1", "01", " 1", "1.5", "invalid"} {
		run(t, dir, "--max-jobs must be", false, "queue:work", "--max-jobs="+limit)
	}
	run(t, dir, "cannot be combined", false, "queue:work", "--once", "--max-jobs", "1")
	run(t, dir, "unavailable", false, "queue:work", "--max-jobs", "1000000")
	run(t, dir, "error:", false, "schedule:work", "--max-jobs", "1")
	// Outbox now recognizes the flag and requires its own capable entrypoint.
	run(t, dir, "app/outbox.km", false, "outbox:work", "--max-jobs", "1")
	if err := os.MkdirAll(filepath.Join(dir, "app", "worker.km"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "regular file", false, "queue:work", "--max-jobs", "1")
}

func TestWorkerLimitRejectsLegacyEntrypoint(t *testing.T) {
	for _, source := range []string{
		"function main(): void {}\n",
		"// export const workerControlVersion = 1;\nfunction main(): void {}\n",
		"export const workerControlVersion = 2;\nfunction main(): void {}\n",
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "app", "worker.km"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, dir, "does not support job limits", false, "queue:work", "--max-jobs", "1")
	}
}
