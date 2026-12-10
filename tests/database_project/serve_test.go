package databaseproject

import (
	"bytes"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestServeKeepsProjectDirectoryAndStops(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process signal assertions require Unix")
	}
	cli, app := os.Getenv("KRANBELK_CLI_BINARY"), os.Getenv("KRANBELK_DATABASE_APP")
	if cli == "" || app == "" {
		t.Fatal("database project fixture is required")
	}
	if err := os.WriteFile(filepath.Join(app, ".env"), []byte("KRANBELK_DB_DSN=file:database/serve.db\n"), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	cmd := exec.Command(cli, "serve", "--address", address, "--shutdown-grace", "3s")
	cmd.Dir = app
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "KRANBELK_DB_DSN=") && !strings.HasPrefix(value, "KRANBELK_ROUTES=") {
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.Env = append(cmd.Env, "GIN_MODE=release")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- cmd.Wait() }()
	done := false
	t.Cleanup(func() {
		if !done {
			cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-finished:
			case <-time.After(8 * time.Second):
				cmd.Process.Kill()
				<-finished
			}
		}
		if t.Failed() {
			t.Log(output.String())
		}
	})
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(90 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case err := <-finished:
			done = true
			t.Fatalf("serve exited before readiness: %v", err)
		default:
		}
		response, err := client.Get("http://" + address + "/health")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatal("serve did not become ready")
	}
	if _, err := os.Stat(filepath.Join(app, "database", "serve.db")); err != nil {
		t.Fatal("serve lost project .env or relative database path:", err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		done = true
		if err != nil {
			t.Fatal("serve shutdown failed:", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("serve did not forward shutdown")
	}
	connection, err := net.DialTimeout("tcp", address, time.Second)
	if err == nil {
		connection.Close()
		t.Fatal("serve left its HTTP child running")
	}
}

func TestServeRejectsInvalidShutdownGrace(t *testing.T) {
	cli := os.Getenv("KRANBELK_CLI_BINARY")
	if cli == "" {
		t.Fatal("CLI fixture is required")
	}
	for _, grace := range []string{"bad", "0s", "-1s"} {
		output, err := exec.Command(cli, "serve", "--shutdown-grace="+grace).CombinedOutput()
		if err == nil || !strings.Contains(string(output), "--shutdown-grace must be a positive duration") {
			t.Fatalf("invalid grace %q: %v: %s", grace, err, output)
		}
	}
}
