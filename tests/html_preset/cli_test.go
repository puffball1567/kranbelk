package htmlpreset

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cli(t *testing.T, args ...string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	command.Dir = os.Getenv("KRANBELK_HTML_APP")
	command.Env = append(os.Environ(), "GIN_MODE=release")
	return command.CombinedOutput()
}

func TestHTMLPresetCLIAndBrokenTemplates(t *testing.T) {
	for _, args := range [][]string{{"routes"}, {"test"}} {
		output, err := cli(t, args...)
		if err != nil || (args[0] == "routes" && (!strings.Contains(string(output), "/hello/:name") || !strings.Contains(string(output), "/health"))) {
			t.Fatalf("valid HTML app %v: %v\n%s", args, err, output)
		}
	}
	path := filepath.Join(os.Getenv("KRANBELK_HTML_APP"), "resources", "views", "pages", "home.html")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Error(err)
		}
	})
	if err := os.WriteFile(path, []byte(`{{define "body"}}{{end`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"routes"}, {"test"}} {
		if output, err := cli(t, args...); err == nil {
			t.Fatalf("broken template accepted by %v:\n%s", args, output)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_HTML_SERVER"))
	command.Dir = os.Getenv("KRANBELK_HTML_APP")
	command.Env = append(os.Environ(), "GIN_MODE=release", "KRANBELK_ADDRESS=127.0.0.1:0")
	output, err := command.CombinedOutput()
	if err == nil || ctx.Err() != nil || strings.Contains(string(output), "Listening and serving") {
		t.Fatalf("broken-template application did not stop before serving: %v\n%s", err, output)
	}
}

func TestHTMLPresetRealHTTP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	log, err := os.CreateTemp(t.TempDir(), "server-log")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_HTML_SERVER"))
	command.Dir = os.Getenv("KRANBELK_HTML_APP")
	command.Env = append(os.Environ(), "GIN_MODE=release", "KRANBELK_ADDRESS="+address)
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = command.Wait()
	})
	client := &http.Client{Timeout: time.Second}
	base := "http://" + address
	ready := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		response, err := client.Get(base + "/health")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready {
		data, _ := os.ReadFile(log.Name())
		t.Fatalf("HTML server never became healthy:\n%s", data)
	}
	for _, path := range []string{"/", "/hello/%3Cimg%20src=x%20onerror=alert(1)%3E", "/health", "/missing"} {
		response, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		wantStatus := http.StatusOK
		if path == "/missing" {
			wantStatus = http.StatusNotFound
		}
		if response.StatusCode != wantStatus || response.Header.Get("Cache-Control") != "no-store" || !strings.Contains(response.Header.Get("Content-Security-Policy"), "script-src 'none'") || response.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("response policies/status missing for %s: %d %+v", path, response.StatusCode, response.Header)
		}
		if path == "/" && (!strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(body), "<h1>Hello, world!</h1>")) {
			t.Fatal("HTML home response changed", string(body))
		}
		if strings.HasPrefix(path, "/hello/") && (strings.Contains(string(body), "<img") || !strings.Contains(string(body), "&lt;img src=x onerror=alert(1)&gt;")) {
			t.Fatal("HTTP greeting was not escaped", string(body))
		}
		if path == "/health" && (!strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") || !strings.Contains(string(body), `"status":"ok"`)) {
			t.Fatal("health response changed", string(body))
		}
	}
	response, err := client.Post(base+"/health", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatal(fmt.Sprintf("method mismatch returned %d", response.StatusCode))
	}
}
