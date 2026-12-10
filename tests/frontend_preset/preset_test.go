package frontendpreset

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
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

func appDirectory(t *testing.T) string {
	t.Helper()
	value := os.Getenv("KRANBELK_FRONTEND_APP")
	if value == "" {
		t.Fatal("frontend app required")
	}
	return value
}
func buildOutput(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"index.html": "<!doctype html><h1>Preset</h1>", "assets/app.js": "console.log('preset');"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}
func environment(frontend string) []string {
	return append(os.Environ(), "KRANBELK_FRONTEND_DIR="+frontend, "GIN_MODE=release")
}

func TestFrontendPresetSmokeAndRoutes(t *testing.T) {
	directory := buildOutput(t)
	configuration := filepath.Join(appDirectory(t), ".env")
	t.Cleanup(func() { os.Remove(configuration) })
	for _, configured := range []string{directory, "private-missing-directory"} {
		if err := os.WriteFile(configuration, []byte("KRANBELK_FRONTEND_DIR="+strconv.Quote(configured)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"test"}, {"routes"}} {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
			command.Dir = appDirectory(t)
			command.Env = append(os.Environ(), "GIN_MODE=release")
			output, err := command.CombinedOutput()
			cancel()
			if configured == directory && err != nil {
				t.Fatal("dotenv frontend configuration failed", args, err, string(output))
			}
			if configured != directory && (err == nil || strings.Contains(string(output), configured)) {
				t.Fatal("dotenv frontend failure was ignored or leaked", args, err, string(output))
			}
		}
	}
	if err := os.Remove(configuration); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"test"}, {"routes"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
		command.Dir = appDirectory(t)
		command.Env = environment(directory)
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatal(args, err, string(output))
		}
		if args[0] == "routes" {
			for _, path := range []string{"GET      /\n", "GET      /api/hello", "GET      /health"} {
				if !strings.Contains(string(output), path) {
					t.Fatal("route listing missing endpoint", string(output))
				}
			}
		}
	}
	for _, args := range [][]string{{"test"}, {"routes"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
		command.Dir = appDirectory(t)
		command.Env = environment("private-missing-directory")
		output, err := command.CombinedOutput()
		cancel()
		if err == nil || strings.Contains(string(output), "private-missing-directory") {
			t.Fatal("frontend registration failure was lost or leaked", err, string(output))
		}
	}
}

func TestFrontendPresetHTTPAndStartupFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal forwarding unsupported")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_FRONTEND_SERVER"))
	command.Dir = appDirectory(t)
	command.Env = append(environment(buildOutput(t)), "KRANBELK_ADDRESS="+address)
	output, err := os.Create(filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	waited := false
	t.Cleanup(func() {
		if !waited {
			command.Process.Signal(syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				command.Process.Kill()
				<-done
			}
		}
	})
	transport := &http.Transport{DisableKeepAlives: true}
	client := &http.Client{Transport: transport, Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		response, err := client.Get("http://" + address + "/health")
		if err == nil {
			_, readErr := io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if readErr == nil && response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready {
		t.Fatal("frontend app did not start")
	}
	for path, want := range map[string]int{"/": 200, "/assets/app.js": 200, "/api/hello": 200, "/api/missing": 404, "/client/missing": 404} {
		response, err := client.Get("http://" + address + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != want {
			t.Fatal(path, response.StatusCode, string(body), err)
		}
		if path == "/" && (!strings.Contains(string(body), "Preset") || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html")) {
			t.Fatal(response.Header, string(body))
		}
		if path == "/api/hello" {
			var message map[string]string
			if err := json.Unmarshal(body, &message); err != nil || message["message"] != "Hello from Kranbelk!" {
				t.Fatal(string(body), err)
			}
		}
		if response.Header.Get("X-Request-ID") == "" {
			t.Fatal("provider middleware was bypassed", path, response.Header)
		}
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		waited = true
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	bad := exec.CommandContext(ctx2, os.Getenv("KRANBELK_FRONTEND_SERVER"))
	bad.Dir = appDirectory(t)
	bad.Env = environment("private-missing-directory")
	failure, err := bad.CombinedOutput()
	if err == nil || ctx2.Err() != nil || strings.Contains(string(failure), "private-missing-directory") {
		t.Fatal("bad frontend configuration did not fail before listening", err, string(failure))
	}
}
