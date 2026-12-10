package assetscli

import (
	"context"
	"fmt"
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

func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "asset-npm.exe":
		os.Exit(tool(true))
	case "asset-compiler.exe":
		os.Exit(tool(false))
	}
	os.Exit(m.Run())
}

func record(text string) {
	file, err := os.OpenFile(filepath.Join(os.Getenv("ASSET_PROJECT"), ".events"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	defer file.Close()
	fmt.Fprintln(file, text)
}

func tool(frontend bool) int {
	mode := os.Getenv("ASSET_MODE")
	if frontend {
		cwd, _ := os.Getwd()
		if len(os.Args) != 3 || os.Args[1] != "run" || os.Args[2] != "build" || filepath.Base(cwd) != "frontend" {
			return 40
		}
		record("FRONTEND")
		if mode == "fail" {
			return 17
		}
		if mode == "handoff" {
			parent, err := os.FindProcess(os.Getppid())
			if err != nil {
				return 45
			}
			if err := parent.Signal(syscall.SIGTERM); err != nil {
				return 46
			}
			return 0
		}
	} else {
		if len(os.Args) != 5 || os.Args[1] != "build" || os.Args[2] != "-o" || os.Args[4] != "app/main.km" {
			return 41
		}
		record("BACKEND")
		if os.Getenv("ASSET_BACKEND_FAIL") == "1" {
			return 19
		}
	}
	if mode == "wait" || mode == "ignore" || mode == "stop-error" {
		signals := make(chan os.Signal, 2)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)
		record("READY")
		for {
			<-signals
			record("SIGNAL")
			if mode == "ignore" {
				continue
			}
			if mode == "stop-error" {
				return 23
			}
			return 0
		}
	}
	if frontend {
		if err := os.MkdirAll("dist", 0700); err != nil {
			return 42
		}
		if err := os.WriteFile("dist/index.html", []byte("frontend built"), 0600); err != nil {
			return 43
		}
	} else if err := os.WriteFile(os.Args[3], []byte("backend built"), 0600); err != nil {
		return 44
	}
	return 0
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

func project(t *testing.T) (string, []string) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "project with spaces")
	write(t, filepath.Join(directory, "frontend/package.json"), `{"private":true,"scripts":{"build":"owned-script"}}`)
	write(t, filepath.Join(directory, "app/main.km"), "fixture")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"asset-npm.exe", "asset-compiler.exe"} {
		if err := os.WriteFile(filepath.Join(directory, name), binary, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return directory, append(os.Environ(), "KRANBELK_NPM_BINARY="+filepath.Join(directory, "asset-npm.exe"), "KEIKA="+filepath.Join(directory, "asset-compiler.exe"), "ASSET_PROJECT="+directory, "ASSET_MODE=success", "GORACE=atexit_sleep_ms=0")
}

func command(t *testing.T, directory string, environment []string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	cmd.Dir = directory
	cmd.Env = environment
	return cmd
}

func run(t *testing.T, directory string, environment []string, success bool, contains string, args ...string) {
	t.Helper()
	output, err := command(t, directory, environment, args...).CombinedOutput()
	if (err == nil) != success || !strings.Contains(string(output), contains) {
		t.Fatalf("%v: %v output=%s", args, err, output)
	}
}

func events(directory string) string {
	contents, _ := os.ReadFile(filepath.Join(directory, ".events"))
	return string(contents)
}

func TestAssetsBuildAndBackendOrdering(t *testing.T) {
	directory, environment := project(t)
	run(t, directory, environment, true, "", "assets:build")
	if events(directory) != "FRONTEND\n" {
		t.Fatal("standalone assets command built backend", events(directory))
	}
	if contents, err := os.ReadFile(filepath.Join(directory, "frontend/dist/index.html")); err != nil || string(contents) != "frontend built" {
		t.Fatal(string(contents), err)
	}
	if err := os.Remove(filepath.Join(directory, ".events")); err != nil {
		t.Fatal(err)
	}
	run(t, directory, environment, true, "", "build", "--frontend", "--output", "output dir/server")
	if events(directory) != "FRONTEND\nBACKEND\n" {
		t.Fatal("wrong build ordering", events(directory))
	}
	if contents, err := os.ReadFile(filepath.Join(directory, "output dir/server")); err != nil || string(contents) != "backend built" {
		t.Fatal(string(contents), err)
	}
}

func TestAssetsFailureStopsPipelineAndPlainBuildIsIndependent(t *testing.T) {
	directory, environment := project(t)
	run(t, directory, append(environment, "ASSET_MODE=fail"), false, "exit status 17", "build", "--frontend")
	if events(directory) != "FRONTEND\n" {
		t.Fatal("failed assets started backend", events(directory))
	}
	if _, err := os.Stat(filepath.Join(directory, "build")); !os.IsNotExist(err) {
		t.Fatal("backend output directory created after failure", err)
	}
	write(t, filepath.Join(directory, "frontend/package.json"), "invalid-private-metadata")
	run(t, directory, environment, true, "", "build")
	if !strings.HasSuffix(events(directory), "BACKEND\n") {
		t.Fatal("plain build depended on frontend metadata", events(directory))
	}
}

func TestAssetsRelativeExecutableAndBackendFailure(t *testing.T) {
	directory, environment := project(t)
	run(t, directory, append(environment, "KRANBELK_NPM_BINARY=./asset-npm.exe"), true, "", "assets:build")
	run(t, directory, append(environment, "ASSET_BACKEND_FAIL=1"), false, "exit status 19", "build", "--frontend")
	if events(directory) != "FRONTEND\nFRONTEND\nBACKEND\n" {
		t.Fatal(events(directory))
	}
	run(t, directory, append(environment, "KRANBELK_NPM_BINARY=./missing-asset-tool"), false, "missing-asset-tool", "build", "--frontend")
	if events(directory) != "FRONTEND\nFRONTEND\nBACKEND\n" {
		t.Fatal("missing tool executed a build", events(directory))
	}
}

func TestAssetsCancellationAtHandoff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal forwarding unsupported")
	}
	for i := 0; i < 5; i++ {
		directory, environment := project(t)
		_, _ = command(t, directory, append(environment, "ASSET_MODE=handoff"), "build", "--frontend").CombinedOutput()
		if events(directory) != "FRONTEND\n" {
			t.Fatal("cancellation at handoff started backend", events(directory))
		}
	}
}

func TestAssetsValidationDoesNotStartProcessesOrExposeMetadata(t *testing.T) {
	for _, metadata := range []string{"invalid-private-metadata", `[]`, `null`, `{}`, `{"scripts":null}`, `{"scripts":{"build":3}}`, `{"scripts":{"build":"  "}}`, strings.Repeat("x", 1048577)} {
		t.Run(fmt.Sprintf("metadata-%d", len(metadata)), func(t *testing.T) {
			directory, environment := project(t)
			write(t, filepath.Join(directory, "frontend/package.json"), metadata)
			output, err := command(t, directory, environment, "build", "--frontend").CombinedOutput()
			if err == nil || strings.Contains(string(output), "private-metadata") || events(directory) != "" {
				t.Fatal("invalid metadata executed or leaked", err, string(output), events(directory))
			}
		})
	}
	directory, environment := project(t)
	run(t, directory, environment, true, "assets:build", "assets:build", "--help")
	run(t, directory, environment, true, "--frontend", "build", "--help")
	run(t, directory, environment, false, "positive duration", "assets:build", "--shutdown-grace", "0s")
	if err := os.RemoveAll(filepath.Join(directory, "frontend")); err != nil {
		t.Fatal(err)
	}
	run(t, directory, environment, false, "regular frontend directory", "assets:build")
	if events(directory) != "" {
		t.Fatal("validation invoked a tool", events(directory))
	}
}

func TestAssetsSymlinksAndExactMetadataBound(t *testing.T) {
	directory, environment := project(t)
	t.Chdir(directory)
	base := `{"scripts":{"build":"owned"}}`
	write(t, "frontend/package.json", base+strings.Repeat(" ", 1048576-len(base)))
	if _, err := frontendBuildCommandWithEnvironmentForTest(t, environment); err != nil {
		t.Fatal("exact bound refused", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.Rename("frontend/package.json", "frontend/actual.json"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual.json", "frontend/package.json"); err != nil {
		t.Fatal(err)
	}
	run(t, directory, environment, false, "regular frontend/package.json", "assets:build")
	if err := os.RemoveAll("frontend"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("outside", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("outside", "frontend"); err != nil {
		t.Fatal(err)
	}
	run(t, directory, environment, false, "regular frontend directory", "assets:build")
}

func frontendBuildCommandWithEnvironmentForTest(t *testing.T, environment []string) (*exec.Cmd, error) {
	t.Helper()
	for _, variable := range environment {
		if strings.HasPrefix(variable, "KRANBELK_NPM_BINARY=") {
			t.Setenv("KRANBELK_NPM_BINARY", strings.TrimPrefix(variable, "KRANBELK_NPM_BINARY="))
		}
	}
	return frontendBuildCommand()
}

func TestAssetsSignalsAndCancellationSkipBackend(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal forwarding unsupported")
	}
	for _, mode := range []string{"wait", "ignore", "stop-error"} {
		t.Run(mode, func(t *testing.T) {
			directory, environment := project(t)
			cmd := command(t, directory, append(environment, "ASSET_MODE="+mode), "build", "--frontend", "--shutdown-grace", "150ms")
			output, err := os.Create(filepath.Join(directory, ".output"))
			if err != nil {
				t.Fatal(err)
			}
			defer output.Close()
			cmd.Stdout = output
			cmd.Stderr = output
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			waited := false
			t.Cleanup(func() {
				if !waited {
					cmd.Process.Signal(syscall.SIGTERM)
					select {
					case <-done:
					case <-time.After(time.Second):
						cmd.Process.Kill()
						<-done
					}
				}
			})
			deadline := time.Now().Add(4 * time.Second)
			for !strings.Contains(events(directory), "READY") && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if !strings.Contains(events(directory), "READY") {
				t.Fatal("build did not start", events(directory))
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				waited = true
				if (err == nil) != (mode == "wait") {
					t.Fatal("wrong shutdown result", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("build did not stop")
			}
			if strings.Contains(events(directory), "BACKEND") {
				t.Fatal("canceled frontend build continued pipeline", events(directory))
			}
			contents, _ := os.ReadFile(filepath.Join(directory, ".output"))
			if mode == "stop-error" && !strings.Contains(string(contents), "exit status 23") {
				t.Fatal("stop failure was lost", string(contents))
			}
			if mode == "ignore" && !strings.Contains(string(contents), "shutdown grace") {
				t.Fatal("forced shutdown was not reported", string(contents))
			}
		})
	}
}

func TestRealNPMBuildWithoutInstallingDependencies(t *testing.T) {
	if os.Getenv("KRANBELK_REAL_NPM") != "1" {
		t.Skip("set KRANBELK_REAL_NPM=1 for local npm integration")
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Fatal(err)
	}
	directory, environment := project(t)
	write(t, filepath.Join(directory, "frontend/package.json"), `{"private":true,"scripts":{"build":"node build.cjs"}}`)
	write(t, filepath.Join(directory, "frontend/build.cjs"), `const fs=require('node:fs'); fs.mkdirSync('dist',{recursive:true}); fs.writeFileSync('dist/index.html','real frontend built');`)
	run(t, directory, append(environment, "KRANBELK_NPM_BINARY="+npm), true, "", "assets:build")
	if contents, err := os.ReadFile(filepath.Join(directory, "frontend/dist/index.html")); err != nil || string(contents) != "real frontend built" {
		t.Fatal(string(contents), err)
	}
}
