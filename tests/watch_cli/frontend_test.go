package watchcli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func helperFrontend() int {
	cwd, _ := os.Getwd()
	if len(os.Args) != 3 || os.Args[1] != "run" || os.Args[2] != "dev" || filepath.Base(cwd) != "frontend" {
		return 48
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("WATCH_FIXTURE"), ".frontend-pid"), []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
		return 49
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if os.Getenv("FRONTEND_HTTP") == "1" {
		backend, err := url.Parse(os.Getenv("FRONTEND_BACKEND"))
		if err != nil {
			return 51
		}
		proxy := httputil.NewSingleHostReverseProxy(backend)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 52
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/health" || strings.HasPrefix(r.URL.Path, "/api/") {
				proxy.ServeHTTP(w, r)
				return
			}
			fmt.Fprint(w, "frontend fixture")
		})}
		defer server.Close()
		go server.Serve(listener)
		if err := os.WriteFile(filepath.Join(os.Getenv("WATCH_FIXTURE"), ".frontend-address"), []byte(listener.Addr().String()), 0600); err != nil {
			return 53
		}
	}
	event("FRONTEND-READY")
	for {
		select {
		case <-signals:
			if os.Getenv("FRONTEND_MODE") == "ignore" {
				event("FRONTEND-IGNORED")
				continue
			}
			event("FRONTEND-STOP")
			if os.Getenv("FRONTEND_MODE") == "stop-error" {
				return 23
			}
			return 0
		case <-time.After(10 * time.Millisecond):
			if data, err := os.ReadFile(filepath.Join(os.Getenv("WATCH_FIXTURE"), ".frontend-exit")); err == nil {
				code, err := strconv.Atoi(string(data))
				if err != nil {
					return 50
				}
				return code
			}
		}
	}
}

func frontendProject(t *testing.T, version string) (string, []string, []byte) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("os.Process.Signal forwarding is unsupported on Windows")
	}
	directory := filepath.Join(t.TempDir(), "project with spaces")
	write(t, filepath.Join(directory, "app/main.km"), version)
	write(t, filepath.Join(directory, "frontend/package.json"), `{"scripts":{"dev":"owned-development-script"}}`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fixture-compiler.exe", "fixture-npm.exe", "fixture-development.exe"} {
		if err := os.WriteFile(filepath.Join(directory, name), binary, 0700); err != nil {
			t.Fatal(err)
		}
	}
	environment := append(os.Environ(), "KEIKA="+filepath.Join(directory, "fixture-compiler.exe"), "KRANBELK_NPM_BINARY=./fixture-npm.exe", "WATCH_FIXTURE="+directory, "FRONTEND_MODE=normal", "GORACE=atexit_sleep_ms=0")
	return directory, environment, binary
}

func frontendWatcher(t *testing.T, version, mode, grace string, watch, direct bool) *watcher {
	t.Helper()
	directory, environment, _ := frontendProject(t, version)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	args := []string{"serve", "--frontend", "--address", "127.0.0.1:6543", "--shutdown-grace", grace}
	if watch {
		args = append(args, "--watch")
	}
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	if direct {
		command = exec.CommandContext(ctx, filepath.Join(directory, "fixture-development.exe"))
		environment = append(environment, "KRANBELK_NPM_BINARY="+filepath.Join(directory, "fixture-npm.exe"))
	}
	command.Dir = directory
	command.Env = append(environment, "FRONTEND_MODE="+mode)
	return launchWatcher(t, directory, command)
}

func finishFrontendWatcher(t *testing.T, w *watcher, success bool) {
	t.Helper()
	select {
	case err := <-w.done:
		w.waited = true
		if (err == nil) != success {
			t.Fatal(err, w.output(), w.events())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("development processes did not finish", w.events(), w.output())
	}
	for _, name := range []string{".frontend-pid", ".backend-pid"} {
		if data, err := os.ReadFile(filepath.Join(w.directory, name)); err == nil {
			pid, err := strconv.Atoi(string(data))
			if err != nil {
				t.Fatal(err)
			}
			process, err := os.FindProcess(pid)
			if err == nil && process.Signal(syscall.Signal(0)) == nil {
				process.Kill()
				t.Fatal("development child was left running", name)
			}
		}
	}
}

func TestFrontendWatchRestartsOnlyBackendAndRecoversBuild(t *testing.T) {
	for _, direct := range []bool{false, true} {
		t.Run(fmt.Sprint(direct), func(t *testing.T) {
			w := frontendWatcher(t, "compile-error", "normal", "1s", true, direct)
			w.wait(t, func() bool {
				return strings.Contains(w.output(), "build failed; waiting") && strings.Contains(w.events(), "FRONTEND-READY")
			})
			write(t, filepath.Join(w.directory, "app/main.km"), "v1")
			w.wait(t, func() bool { return strings.Contains(w.events(), "START v1 127.0.0.1:6543") })
			write(t, filepath.Join(w.directory, "app/main.km"), "v2")
			w.wait(t, func() bool { return strings.Contains(w.events(), "START v2 ") })
			if strings.Count(w.events(), "FRONTEND-READY") != 1 || strings.Contains(w.events(), "FRONTEND-STOP") {
				t.Fatal("frontend was restarted with backend", w.events())
			}
			w.stop(t, true)
			if !strings.Contains(w.events(), "FRONTEND-STOP") || !strings.Contains(w.events(), "STOP v2") {
				t.Fatal("shutdown did not join both servers", w.events())
			}
		})
	}
}

func TestFrontendServeWithoutWatchAndIndependentExits(t *testing.T) {
	for _, code := range []string{"0", "17"} {
		t.Run(code, func(t *testing.T) {
			w := frontendWatcher(t, "v1", "normal", "1s", false, false)
			w.wait(t, func() bool { return strings.Contains(w.events(), "START v1 ") })
			write(t, filepath.Join(w.directory, "app/main.km"), "v2")
			time.Sleep(600 * time.Millisecond)
			if strings.Count(w.events(), "BUILD ") != 1 {
				t.Fatal("serve without watch rebuilt the backend", w.events())
			}
			write(t, filepath.Join(w.directory, ".frontend-exit"), code)
			finishFrontendWatcher(t, w, code == "0")
			if !strings.Contains(w.events(), "STOP v1") || (code != "0" && !strings.Contains(w.output(), "exit status 17")) {
				t.Fatal("frontend exit or peer cleanup was lost", w.events(), w.output())
			}
		})
	}
	for _, version := range []string{"compile-error", "exit-ok", "exit-error"} {
		t.Run(version, func(t *testing.T) {
			w := frontendWatcher(t, version, "stop-error", "1s", false, false)
			finishFrontendWatcher(t, w, false)
			if !strings.Contains(w.events(), "FRONTEND-STOP") || !strings.Contains(w.output(), "exit status 23") {
				t.Fatal("backend exit did not preserve frontend cleanup failure", w.events(), w.output())
			}
			if version == "exit-error" && !strings.Contains(w.output(), "exit status 7") {
				t.Fatal("independent backend failure was lost", w.output())
			}
		})
	}
}

func TestFrontendExitCancelsActiveBuild(t *testing.T) {
	w := frontendWatcher(t, "slow", "normal", "1s", true, false)
	w.wait(t, func() bool {
		return strings.Contains(w.events(), "BUILD slow") && strings.Contains(w.events(), "FRONTEND-READY")
	})
	write(t, filepath.Join(w.directory, ".frontend-exit"), "17")
	finishFrontendWatcher(t, w, false)
	if !strings.Contains(w.events(), "BUILD-STOP slow") || strings.Contains(w.events(), "START ") {
		t.Fatal("active compiler was not canceled", w.events())
	}
}

func TestFrontendSharedShutdownDeadlineAndSecondSignal(t *testing.T) {
	for _, second := range []bool{false, true} {
		t.Run(fmt.Sprint(second), func(t *testing.T) {
			grace := "1s"
			if second {
				grace = "5s"
			}
			w := frontendWatcher(t, "ignore", "ignore", grace, true, false)
			w.wait(t, func() bool {
				return strings.Contains(w.events(), "START ignore ") && strings.Contains(w.events(), "FRONTEND-READY")
			})
			started := time.Now()
			w.command.Process.Signal(syscall.SIGTERM)
			w.wait(t, func() bool {
				return strings.Contains("\n"+w.events(), "\nIGNORED\n") && strings.Contains(w.events(), "FRONTEND-IGNORED")
			})
			if time.Since(started) > 600*time.Millisecond {
				t.Fatal("shutdown signals were not forwarded to both children before waiting", w.events())
			}
			if second {
				w.command.Process.Signal(syscall.SIGTERM)
			}
			finishFrontendWatcher(t, w, false)
			if time.Since(started) > 1700*time.Millisecond {
				t.Fatal("shutdown deadline or second signal did not cover both children", w.output())
			}
		})
	}
}

func TestFrontendDevelopmentValidation(t *testing.T) {
	for _, metadata := range []string{`{private-input`, `{"scripts":{"build":"private-input"}}`, `{"scripts":{"dev":" "}}`, `{"scripts":{"dev":42}}`, `null`} {
		directory, environment, _ := frontendProject(t, "v1")
		write(t, filepath.Join(directory, "frontend/package.json"), metadata)
		command := exec.Command(os.Getenv("KRANBELK_CLI_BINARY"), "serve", "--frontend")
		command.Dir = directory
		command.Env = environment
		output, err := command.CombinedOutput()
		if err == nil || strings.Contains(string(output), "private-input") || strings.Contains(string(output), metadata) || len((&watcher{directory: directory}).events()) != 0 {
			t.Fatal("invalid dev metadata started tools or exposed contents", err, string(output))
		}
	}
}

func TestFrontendStartFailuresDoNotLeavePeers(t *testing.T) {
	for _, failure := range []string{"frontend", "compiler", "entrypoint"} {
		t.Run(failure, func(t *testing.T) {
			directory, environment, _ := frontendProject(t, "v1")
			switch failure {
			case "frontend":
				write(t, filepath.Join(directory, "fixture-npm.exe"), "not an executable")
			case "compiler":
				environment = append(environment, "KEIKA="+filepath.Join(directory, "missing-compiler"))
			case "entrypoint":
				if err := os.Remove(filepath.Join(directory, "app/main.km")); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), "serve", "--frontend")
			command.Dir = directory
			command.Env = environment
			w := launchWatcher(t, directory, command)
			finishFrontendWatcher(t, w, false)
			if strings.Contains(w.events(), "BUILD ") || strings.Contains(w.events(), "START ") {
				t.Fatal("backend launched after startup failure", w.events(), w.output())
			}
		})
	}
}
