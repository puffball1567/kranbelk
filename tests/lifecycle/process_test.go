package lifecycle

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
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

func TestGeneratedAppRejectsInvalidConfigurationBeforeServing(t *testing.T) {
	binary := os.Getenv("KRANBELK_BINARY")
	if binary == "" {
		t.Fatal("KRANBELK_BINARY is required")
	}
	for _, test := range []struct {
		name, key, value, file, want string
	}{
		{name: "empty process address", key: "KRANBELK_ADDRESS", value: "", want: "address"},
		{name: "invalid process duration", key: "KRANBELK_READ_TIMEOUT", value: "invalid-secret-value", want: "KRANBELK_READ_TIMEOUT"},
		{name: "zero shutdown grace", key: "KRANBELK_SHUTDOWN_GRACE", value: "0s", want: "KRANBELK_SHUTDOWN_GRACE"},
		{name: "negative file timeout", file: "KRANBELK_READ_TIMEOUT=-1s\n", want: "KRANBELK_READ_TIMEOUT"},
		{name: "malformed file", file: "KRANBELK_ADDRESS=\"unterminated\n", want: "unterminated"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary)
			cmd.Dir = t.TempDir()
			for _, variable := range os.Environ() {
				if !strings.HasPrefix(variable, "KRANBELK_") {
					cmd.Env = append(cmd.Env, variable)
				}
			}
			cmd.Env = append(cmd.Env, "GIN_MODE=release")
			if test.key != "" {
				cmd.Env = append(cmd.Env, test.key+"="+test.value)
			}
			if test.file != "" {
				if err := os.WriteFile(filepath.Join(cmd.Dir, ".env"), []byte(test.file), 0600); err != nil {
					t.Fatal(err)
				}
			}
			output, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatal("invalid configuration started or stalled the server")
			}
			if err == nil || !strings.Contains(string(output), test.want) || strings.Contains(string(output), "invalid-secret-value") {
				t.Fatalf("startup error = %v, output = %q", err, output)
			}
		})
	}
}

type appProcess struct {
	cmd    *exec.Cmd
	done   chan struct{}
	err    error
	output bytes.Buffer
}

func startApp(t *testing.T, address string) *appProcess {
	t.Helper()
	binary := os.Getenv("KRANBELK_BINARY")
	if binary == "" {
		t.Fatal("KRANBELK_BINARY is required")
	}
	process := &appProcess{cmd: exec.Command(binary), done: make(chan struct{})}
	process.cmd.Env = append(os.Environ(), "KRANBELK_ADDRESS="+address, "GIN_MODE=release", "KRANBELK_ROUTES=0")
	process.cmd.Stdout = &process.output
	process.cmd.Stderr = &process.output
	if err := process.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { process.err = process.cmd.Wait(); close(process.done) }()
	t.Cleanup(func() {
		select {
		case <-process.done:
			return
		default:
		}
		_ = process.cmd.Process.Kill()
		select {
		case <-process.done:
		case <-time.After(3 * time.Second):
			t.Error("test application did not terminate after cleanup")
		}
	})
	return process
}

func waitApp(t *testing.T, process *appProcess) error {
	t.Helper()
	select {
	case <-process.done:
		return process.err
	case <-time.After(3 * time.Second):
		t.Fatal("application did not terminate")
		return nil
	}
}

func waitHealthy(t *testing.T, process *appProcess, client *http.Client, address string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		response, err := client.Get("http://" + address + "/health")
		if err == nil {
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil || response.StatusCode != 200 || string(body) != "healthy" {
				t.Fatalf("health = %d %q %v", response.StatusCode, body, readErr)
			}
			return
		}
		select {
		case <-process.done:
			t.Fatalf("application exited during startup: %v\n%s", process.err, process.output.String())
		case <-time.After(5 * time.Millisecond):
		}
	}
	t.Fatal("application did not become healthy")
}

func TestGeneratedAppSignalAndActiveRequestMatrix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process signal tests")
	}
	for _, signal := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		for _, active := range []bool{false, true} {
			t.Run(fmt.Sprintf("signal=%s/active=%v", signal, active), func(t *testing.T) {
				reservation, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				address := reservation.Addr().String()
				reservation.Close()
				process := startApp(t, address)
				client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
				defer client.CloseIdleConnections()
				waitHealthy(t, process, client, address)
				var response *http.Response
				var reader *bufio.Reader
				if active {
					response, err = client.Get("http://" + address + "/slow")
					if err != nil {
						t.Fatal(err)
					}
					defer response.Body.Close()
					reader = bufio.NewReader(response.Body)
					line, err := reader.ReadString('\n')
					if err != nil || line != "started\n" {
						t.Fatalf("request did not start: %q %v", line, err)
					}
				}
				if err := process.cmd.Process.Signal(signal); err != nil {
					t.Fatal(err)
				}
				if active {
					remaining, err := io.ReadAll(reader)
					if err != nil || string(remaining) != "completed\n" || response.StatusCode != 200 {
						t.Fatalf("active request interrupted: %q %v", remaining, err)
					}
				}
				if err := waitApp(t, process); err != nil {
					t.Fatalf("signal exit = %v\n%s", err, process.output.String())
				}
			})
		}
	}
}

func TestGeneratedAppStartupFailureExit(t *testing.T) {
	process := startApp(t, "bad-address")
	if err := waitApp(t, process); err == nil {
		t.Fatal("invalid listen address exited successfully")
	}
	if !strings.Contains(process.output.String(), "missing port") {
		t.Fatalf("unexpected startup error: %s", process.output.String())
	}
}
