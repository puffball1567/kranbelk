package watchcli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestProcessFailureCausesSurviveShutdown(t *testing.T) {
	application := errors.New("application failed")
	shutdown := errors.New("shutdown failed")
	wait := errors.New("wait failed")
	for _, tc := range []struct {
		name   string
		err    error
		causes []error
	}{
		{"clean exit", joinProcessErrors(nil, nil), nil},
		{"application only", joinProcessErrors(application, nil), []error{application}},
		{"shutdown only", joinProcessErrors(nil, shutdown), []error{shutdown}},
		{"both failures", joinProcessErrors(application, shutdown), []error{application, shutdown}},
		{"failure during forced stop", joinProcessErrors(joinProcessErrors(application, shutdown), wait), []error{application, shutdown, wait}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.causes) == 0 {
				if tc.err != nil {
					t.Fatalf("successful shutdown returned %v", tc.err)
				}
				return
			}
			for _, cause := range tc.causes {
				if !errors.Is(tc.err, cause) {
					t.Errorf("shutdown lost cause %v: %v", cause, tc.err)
				}
			}
		})
	}
}

// The subprocess fixture is a compiler and a signal-aware application. Copying
// the test executable keeps argument handling and process behavior portable.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "fixture-compiler.exe":
		os.Exit(helperCompiler())
	case "application.exe":
		os.Exit(helperApplication())
	case "fixture-npm.exe":
		os.Exit(helperFrontend())
	case "fixture-development.exe":
		command := exec.Command(os.Getenv("KRANBELK_NPM_BINARY"), "run", "dev")
		command.Dir = "frontend"
		if err := runDevelopmentServers([]string{"KRANBELK_ADDRESS=127.0.0.1:6543"}, time.Second, true, command); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	case "fixture-watch.exe":
		if err := runDevelopmentWatch([]string{"KRANBELK_ADDRESS=127.0.0.1:6543"}, time.Second); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func event(text string) {
	file, err := os.OpenFile(filepath.Join(os.Getenv("WATCH_FIXTURE"), ".events"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	defer file.Close()
	fmt.Fprintln(file, text)
}

func helperCompiler() int {
	if len(os.Args) != 5 || os.Args[1] != "build" || os.Args[2] != "-o" || os.Args[4] != "app/main.km" {
		return 40
	}
	contents, err := os.ReadFile("app/main.km")
	if err != nil {
		return 41
	}
	version := string(contents)
	event("BUILD " + version)
	if version == "compile-error" {
		fmt.Fprintln(os.Stderr, "fixture compile error")
		return 2
	}
	if version == "slow" {
		signals := make(chan os.Signal, 2)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)
		for {
			if _, err := os.Stat(".release"); err == nil {
				break
			}
			select {
			case <-signals:
				event("BUILD-STOP slow")
				return 0
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	self, err := os.Executable()
	if err != nil {
		return 42
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		return 43
	}
	if err := os.WriteFile(os.Args[3], binary, 0700); err != nil {
		return 44
	}
	if err := os.WriteFile(os.Args[3]+".version", contents, 0600); err != nil {
		return 45
	}
	return 0
}

func helperApplication() int {
	if os.Getenv("FRONTEND_MODE") != "" {
		if err := os.WriteFile(filepath.Join(os.Getenv("WATCH_FIXTURE"), ".backend-pid"), []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
			return 47
		}
	}
	contents, err := os.ReadFile(os.Args[0] + ".version")
	if err != nil {
		return 46
	}
	version := string(contents)
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	event("START " + version + " " + os.Getenv("KRANBELK_ADDRESS"))
	if version == "exit-error" {
		return 7
	}
	if version == "exit-ok" {
		return 0
	}
	for {
		<-signals
		if version == "ignore" {
			event("IGNORED")
			continue
		}
		event("STOP " + version)
		if version == "stop-error" {
			return 8
		}
		return 0
	}
}

type watcher struct {
	directory string
	log       string
	command   *exec.Cmd
	done      chan error
	waited    bool
}

func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func startWatcher(t *testing.T, version, grace string) *watcher {
	t.Helper()
	return startWatcherMode(t, version, grace, false)
}

func startWatcherMode(t *testing.T, version, grace string, direct bool) *watcher {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("os.Process.Signal forwarding is unsupported on Windows")
	}
	directory := t.TempDir()
	write(t, filepath.Join(directory, "app/main.km"), version)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	compiler := filepath.Join(directory, "fixture-compiler.exe")
	if err := os.WriteFile(compiler, binary, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), "serve", "--watch", "--address", "127.0.0.1:6543", "--shutdown-grace", grace)
	if direct {
		watchBinary := filepath.Join(directory, "fixture-watch.exe")
		if err := os.WriteFile(watchBinary, binary, 0700); err != nil {
			t.Fatal(err)
		}
		command = exec.CommandContext(ctx, watchBinary)
	}
	command.Dir = directory
	command.Env = append(os.Environ(), "KEIKA="+compiler, "WATCH_FIXTURE="+directory, "GORACE=atexit_sleep_ms=0")
	return launchWatcher(t, directory, command)
}

func launchWatcher(t *testing.T, directory string, command *exec.Cmd) *watcher {
	t.Helper()
	logPath := filepath.Join(directory, ".output")
	output, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { output.Close() })
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	w := &watcher{directory: directory, log: logPath, command: command, done: done}
	t.Cleanup(func() {
		if !w.waited {
			command.Process.Signal(syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				command.Process.Kill()
				<-done
			}
		}
	})
	return w
}

func (w *watcher) events() string {
	data, _ := os.ReadFile(filepath.Join(w.directory, ".events"))
	return string(data)
}
func (w *watcher) output() string { data, _ := os.ReadFile(w.log); return string(data) }
func (w *watcher) wait(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("watch condition timed out; events=%s output=%s", w.events(), w.output())
}
func (w *watcher) stop(t *testing.T, success bool) {
	t.Helper()
	if err := w.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-w.done:
		w.waited = true
		if (err == nil) != success {
			t.Fatalf("watch exit=%v output=%s", err, w.output())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watch did not stop")
	}
}

func TestWatchContentChangesIgnoreOutputsAndRecoverBuild(t *testing.T) {
	w := startWatcher(t, "v1", "1s")
	w.wait(t, func() bool { return strings.Contains(w.events(), "START v1 127.0.0.1:6543") })
	for _, name := range []string{".kinmokusei/gen/main.go", "build/server.go", "node_modules/module/main.km", "frontend/src/main.go", "vendor/pkg/foo.go", "storage/data.html", "notes.txt"} {
		write(t, filepath.Join(w.directory, name), "ignored")
	}
	time.Sleep(800 * time.Millisecond)
	if strings.Count(w.events(), "BUILD ") != 1 {
		t.Fatal("excluded files triggered rebuild", w.events())
	}
	path := filepath.Join(w.directory, "app/main.km")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "v2")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	w.wait(t, func() bool { return strings.Contains(w.events(), "START v2 ") })
	if strings.Index(w.events(), "STOP v1") > strings.Index(w.events(), "START v2") {
		t.Fatal("server overlapped restart", w.events())
	}
	builds := strings.Count(w.events(), "BUILD ")
	for _, version := range []string{"burst-one", "burst-two", "burst-final"} {
		write(t, path, version)
		time.Sleep(100 * time.Millisecond)
	}
	w.wait(t, func() bool { return strings.Contains(w.events(), "START burst-final ") })
	if strings.Count(w.events(), "BUILD ") != builds+1 {
		t.Fatal("save burst was not coalesced", w.events())
	}
	write(t, path, "compile-error")
	w.wait(t, func() bool { return strings.Contains(w.output(), "build failed; waiting") })
	write(t, path, "v3")
	w.wait(t, func() bool { return strings.Contains(w.events(), "START v3 ") })
	w.stop(t, true)
	if !strings.Contains(w.events(), "STOP v3") {
		t.Fatal("server was not joined", w.events())
	}
}

func TestWatchInitialFailureAndChangesDuringBuild(t *testing.T) {
	w := startWatcher(t, "compile-error", "1s")
	w.wait(t, func() bool { return strings.Contains(w.output(), "build failed; waiting") })
	write(t, filepath.Join(w.directory, "app/main.km"), "slow")
	w.wait(t, func() bool { return strings.Contains(w.events(), "BUILD slow") })
	write(t, filepath.Join(w.directory, "app/main.km"), "newest")
	time.Sleep(600 * time.Millisecond)
	write(t, filepath.Join(w.directory, ".release"), "")
	w.wait(t, func() bool { return strings.Contains(w.events(), "START newest ") })
	if strings.Contains(w.events(), "START slow") {
		t.Fatal("stale build was started", w.events())
	}
	w.stop(t, true)
}

func TestWatchInterruptsAnActiveBuild(t *testing.T) {
	w := startWatcher(t, "slow", "1s")
	w.wait(t, func() bool { return strings.Contains(w.events(), "BUILD slow") })
	w.stop(t, true)
	if !strings.Contains(w.events(), "BUILD-STOP slow") {
		t.Fatal("compiler was not joined", w.events())
	}
}

func TestWatchForcedShutdownAndIndependentFailure(t *testing.T) {
	for _, version := range []string{"ignore", "stop-error"} {
		t.Run(version, func(t *testing.T) {
			w := startWatcher(t, version, "150ms")
			w.wait(t, func() bool { return strings.Contains(w.events(), "START "+version+" ") })
			w.stop(t, false)
		})
	}
}

func TestWatchUnexpectedApplicationExit(t *testing.T) {
	for _, version := range []string{"exit-ok", "exit-error"} {
		t.Run(version, func(t *testing.T) {
			w := startWatcher(t, version, "1s")
			select {
			case err := <-w.done:
				w.waited = true
				if (err == nil) != (version == "exit-ok") {
					t.Fatal(err, w.output())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("unexpected exit was silently restarted")
			}
		})
	}
}

func TestWatchSecondSignalForcesStop(t *testing.T) {
	w := startWatcher(t, "ignore", "5s")
	w.wait(t, func() bool { return strings.Contains(w.events(), "START ignore ") })
	if err := w.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	w.wait(t, func() bool { return strings.Contains(w.events(), "IGNORED") })
	w.stop(t, false)
	if !strings.Contains(w.output(), "second signal") {
		t.Fatal("second signal did not force cleanup", w.output())
	}
}

func TestWatchLoopWithRaceInstrumentedSource(t *testing.T) {
	w := startWatcherMode(t, "v1", "1s", true)
	w.wait(t, func() bool { return strings.Contains(w.events(), "START v1 ") })
	write(t, filepath.Join(w.directory, "app/main.km"), "compile-error")
	w.wait(t, func() bool { return strings.Contains(w.output(), "build failed; waiting") })
	write(t, filepath.Join(w.directory, "app/main.km"), "v2")
	w.wait(t, func() bool { return strings.Contains(w.events(), "START v2 ") })
	w.stop(t, true)
}

func TestWatchCommandValidation(t *testing.T) {
	cli := os.Getenv("KRANBELK_CLI_BINARY")
	for _, test := range []struct {
		args    []string
		want    string
		success bool
	}{
		{[]string{"serve", "--help"}, "--watch", true},
		{[]string{"serve", "--watch"}, "regular app/main.km", false},
		{[]string{"serve", "--watch", "--shutdown-grace", "0s"}, "positive duration", false},
	} {
		command := exec.Command(cli, test.args...)
		command.Dir = t.TempDir()
		output, err := command.CombinedOutput()
		if (err == nil) != test.success || !strings.Contains(string(output), test.want) {
			t.Fatal(test.args, err, string(output))
		}
	}
}

func TestWatchGeneratedHTTPApplication(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Process.Signal forwarding is unsupported on Windows")
	}
	directory := filepath.Join(t.TempDir(), "app")
	cli := os.Getenv("KRANBELK_CLI_BINARY")
	compiler := os.Getenv("KEIKA")
	if compiler == "" {
		compiler = "keika"
	}
	setup := func(dir, name string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, name, args...)
		command.Dir = dir
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("setup %s: %v\n%s", name, err, output)
		}
	}
	setup("", cli, "new", directory, "--module", "example.com/watch-real")
	setup(directory, compiler, "deps", "remove", "github.com/puffball1567/kranbelk")
	library, err := filepath.Rel(directory, os.Getenv("KRANBELK_WATCH_LIBRARY"))
	if err != nil {
		t.Fatal(err)
	}
	setup(directory, compiler, "deps", "add", "--offline", "--replace", library, "github.com/puffball1567/kranbelk@v0.1.0")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	t.Cleanup(cancel)
	write(t, filepath.Join(directory, "frontend/package.json"), `{"scripts":{"dev":"owned-development-script"}}`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	npm := filepath.Join(directory, "fixture-npm.exe")
	if err := os.WriteFile(npm, binary, 0700); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(ctx, cli, "serve", "--watch", "--frontend", "--address", address, "--shutdown-grace", "2s")
	command.Dir = directory
	command.Env = append(os.Environ(), "KEIKA="+compiler, "GIN_MODE=release", "KRANBELK_NPM_BINARY="+npm, "WATCH_FIXTURE="+directory, "FRONTEND_MODE=normal", "FRONTEND_HTTP=1", "FRONTEND_BACKEND=http://"+address, "GORACE=atexit_sleep_ms=0")
	w := launchWatcher(t, directory, command)
	client := &http.Client{Timeout: 200 * time.Millisecond}
	awaitBody := func(path, expected string) {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for time.Now().Before(deadline) {
			response, err := client.Get("http://" + address + path)
			if err == nil {
				body, readErr := io.ReadAll(response.Body)
				response.Body.Close()
				if readErr == nil && response.StatusCode == 200 && string(body) == expected {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("real compiler/server did not serve expected body", w.output())
	}
	awaitBody("/health", "{\"status\":\"ok\"}")
	frontendAddress, err := os.ReadFile(filepath.Join(directory, ".frontend-address"))
	if err != nil {
		t.Fatal(err)
	}
	probeFrontend := func() {
		t.Helper()
		for path, expected := range map[string]string{"/": "frontend fixture", "/health": "{\"status\":\"ok\"}"} {
			response, err := client.Get("http://" + string(frontendAddress) + path)
			if err != nil {
				t.Fatal(err)
			}
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil || response.StatusCode != 200 || string(body) != expected {
				t.Fatal("frontend or proxy response failed", path, response.StatusCode, string(body), readErr)
			}
		}
	}
	probeFrontend()
	write(t, filepath.Join(directory, "app/routes.km"), `import { Application, Context } from "kranbelk";
export function registerRoutes(app: Application): void {
  app.get("/", (context: Context): void => { context.text(200, "watch-v2"); });
  app.get("/health", (context: Context): void => { context.json(200, { status: "ok" }); });
}
`)
	awaitBody("/", "watch-v2")
	probeFrontend()
	if strings.Count(w.events(), "FRONTEND-READY") != 1 {
		t.Fatal("frontend was restarted during backend reload", w.events())
	}
	w.stop(t, true)
}

func TestProjectSnapshotUsesContentsAndBounds(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "app/main.km", "v1")
	before, err := projectSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	write(t, ".env", "TOKEN=private-fixture")
	after, err := projectSnapshot()
	if err != nil || after == before || strings.Contains(after, "private-fixture") {
		t.Fatal(after, err)
	}
	write(t, "app/large.km", strings.Repeat("x", 8388608))
	if _, err := projectSnapshot(); err != nil {
		t.Fatal("exact per-file bound refused", err)
	}
	write(t, "app/large.km", strings.Repeat("x", 8388609))
	if _, err := projectSnapshot(); err == nil {
		t.Fatal("oversized source accepted")
	}
	if err := os.Remove("app/large.km"); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("missing-private-path", "app/link.km"); err != nil {
			t.Fatal(err)
		}
		if got, err := projectSnapshot(); err != nil || got != after {
			t.Fatal("symlink was followed", got, err)
		}
	}
}

func TestProjectSnapshotTotalAndFileCountBounds(t *testing.T) {
	t.Run("total bytes", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for i := 0; i < 8; i++ {
			write(t, fmt.Sprintf("%d.km", i), strings.Repeat("x", 8388608))
		}
		if _, err := projectSnapshot(); err != nil {
			t.Fatal("exact total bound refused", err)
		}
		write(t, "extra.km", "x")
		if _, err := projectSnapshot(); err == nil {
			t.Fatal("total size overflow accepted")
		}
	})
	t.Run("file count", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for i := 0; i < 8192; i++ {
			write(t, fmt.Sprintf("%d.km", i), "")
		}
		if _, err := projectSnapshot(); err != nil {
			t.Fatal("exact file count refused", err)
		}
		write(t, "extra.km", "")
		if _, err := projectSnapshot(); err == nil {
			t.Fatal("file count overflow accepted")
		}
	})
}
