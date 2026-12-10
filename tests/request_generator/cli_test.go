package requestgenerator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, dir string, succeeds bool, want string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if (err == nil) != succeeds || !strings.Contains(string(output), want) {
		t.Fatalf("%v: %v, want success=%t containing %q\n%s", args, err, succeeds, want, output)
	}
	return string(output)
}

func TestRequestCLIHelpAndInputValidation(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, true, "--fields", "make", "request", "--help")
	run(t, dir, true, "--source", "make", "request", "--help")
	run(t, dir, true, "request", "make", "--help")
	run(t, dir, false, "error:", "make", "request", "Create")
	run(t, dir, false, "error:", "make", "request", "--fields", "title:string")
	run(t, dir, false, "error:", "make", "request", "One", "Two", "--fields", "title:string")
	run(t, dir, false, "error:", "make", "request", "Create", "--fields", "title:string", "--source", "body")
	for _, name := range []string{"../Escape", "Admin/../Escape", "Request", "bad;name"} {
		run(t, dir, false, "invalid artifact name", "make", "request", name, "--fields", "title:string")
	}
	for _, fields := range []string{"", "name", "constructor:string", "field:bytes", "title:string:required", "title:string,title:int"} {
		run(t, dir, false, "error:", "make", "request", "Create", "--fields", fields)
	}
	if _, err := os.Stat(filepath.Join(dir, "app")); !os.IsNotExist(err) {
		t.Fatal("invalid generation wrote application files", err)
	}
}

func TestRequestCLIProtectsExistingImplementation(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, true, "create_report_request.km", "make", "request", `Reports\CreateReportRequest`, "--fields", "title:string")
	path := filepath.Join(dir, "app", "requests", "reports", "create_report_request.km")
	const implementation = "application-owned implementation\n"
	if err := os.WriteFile(path, []byte(implementation), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, dir, false, "already exists", "make", "request", "Reports/CreateReport", "--fields", "title:string")
	run(t, dir, false, "unsupported request field type", "make", "request", "Reports/CreateReport", "--fields", "title:bad", "--force")
	run(t, dir, false, "error:", "make", "request", "Reports/CreateReport", "--fields", "title:string", "--source", "unknown", "--force")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != implementation {
		t.Fatal("generation overwrote existing implementation", err, string(got))
	}
	run(t, dir, true, "create_report_request.km", "make", "request", "Reports/CreateReport", "--fields", "title:string,active:bool", "--force")
	got, err = os.ReadFile(path)
	if err != nil || strings.Contains(string(got), implementation) || !strings.Contains(string(got), "inputCreateReportRequest") {
		t.Fatal("explicit overwrite failed", err, string(got))
	}
}
