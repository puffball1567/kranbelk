package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	redis "github.com/redis/go-redis/v9"
)

type child struct {
	command *exec.Cmd
	done    chan struct{}
	err     error
	output  bytes.Buffer
}

func launch(t *testing.T, executable string, args []string, settings map[string]string) *child {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, executable, args...)
	command.Env = append(os.Environ(), "KRANBELK_SCHEDULER_ACTION=work", "KRANBELK_SCHEDULER_ONCE=1", "KRANBELK_SCHEDULER_TEST_MODE=stop", "KRANBELK_SCHEDULER_TEST_MARKER=")
	for key, value := range settings {
		command.Env = append(command.Env, key+"="+value)
	}
	c := &child{command: command, done: make(chan struct{})}
	command.Stdout = &c.output
	command.Stderr = &c.output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { c.err = command.Wait(); close(c.done) }()
	t.Cleanup(func() { _ = command.Process.Kill(); <-c.done })
	return c
}
func (c *child) wait(t *testing.T, success bool, needle string) string {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(65 * time.Second):
		t.Fatal("child did not finish")
	}
	output := c.output.String()
	if (c.err == nil) != success || (needle != "" && !strings.Contains(output, needle)) {
		t.Fatalf("child result %v, expected success=%v and %q:\n%s", c.err, success, needle, output)
	}
	return output
}
func leaseFixtureBinary() string { return os.Getenv("KRANBELK_SCHEDULER_TEST_BINARY") }
func settings(t *testing.T, mode, once string) map[string]string {
	t.Helper()
	return map[string]string{"KRANBELK_SCHEDULER_TEST_MARKER": filepath.Join(t.TempDir(), "work"), "KRANBELK_SCHEDULER_TEST_MODE": mode, "KRANBELK_SCHEDULER_ONCE": once, "KRANBELK_SCHEDULER_LEASE_NAME": fmt.Sprintf("test-%d", time.Now().UnixNano())}
}
func waitMarker(t *testing.T, c *child, path string) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-c.done:
			t.Fatalf("worker exited before marker: %v\n%s", c.err, c.output.String())
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("worker did not reach fixture marker")
}
func missing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected fixture marker: %v", err)
	}
}
func client(t *testing.T) *redis.Client {
	t.Helper()
	r, err := createRedisClient(os.Getenv("KRANBELK_SCHEDULER_REDIS_URL"), os.Getenv("KRANBELK_SCHEDULER_REDIS_ALLOW_INSECURE") == "1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}
func leaseKey(s map[string]string) string {
	prefix := os.Getenv("KRANBELK_SCHEDULER_LEASE_PREFIX")
	return "kranbelk.lease.v1:" + strconv.Itoa(len(prefix)) + ":" + prefix + ":" + s["KRANBELK_SCHEDULER_LEASE_NAME"]
}
func assertReleased(t *testing.T, r *redis.Client, s map[string]string) {
	t.Helper()
	count, err := r.Exists(context.Background(), leaseKey(s)).Result()
	if err != nil || count != 0 {
		t.Fatal("lease was not released", count, err)
	}
}
func foreignOwner(t *testing.T, r *redis.Client, s map[string]string) string {
	t.Helper()
	token := "v1:" + strings.Repeat("z", 43)
	key := leaseKey(s)
	if err := r.Set(context.Background(), key, token, 5*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Del(context.Background(), key).Err() })
	return token
}
func TestGeneratedSchedulerListingAndPreflight(t *testing.T) {
	s := settings(t, "stop", "0")
	s["KRANBELK_SCHEDULER_ACTION"] = "list"
	s["KRANBELK_SCHEDULER_REDIS_URL"] = "invalid://unused"
	s["KRANBELK_SCHEDULER_LEASE_DURATION"] = "invalid"
	s["KRANBELK_SCHEDULER_LEASE_NAME"] = "invalid/name"
	launch(t, leaseFixtureBinary(), nil, s).wait(t, true, `"name":"fixture"`)
	missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"])
	for _, test := range []struct{ key, value, needle string }{
		{"KRANBELK_SCHEDULER_ACTION", "bad", "scheduler action"}, {"KRANBELK_SCHEDULER_ONCE", "bad", "scheduler once"},
		{"KRANBELK_SCHEDULER_REDIS_ALLOW_INSECURE", "true", "insecure transport"}, {"KRANBELK_SCHEDULER_LEASE_NAME", "bad/name", "valid lease name"},
		{"KRANBELK_SCHEDULER_LEASE_DURATION", "1ns", "lease duration"}, {"KRANBELK_SCHEDULER_LEASE_DURATION", "1.000000001s", "lease duration"}, {"KRANBELK_SCHEDULER_LEASE_DURATION", "2h", "lease duration"},
		{"KRANBELK_SCHEDULER_LEASE_TIMEOUT", "0", "lease timeout"}, {"KRANBELK_SCHEDULER_LEASE_TIMEOUT", "25h", "lease timeout"},
		{"KRANBELK_SCHEDULER_REDIS_URL", "rediss://user:private-password@localhost/0?skip_verify=true", "Redis"},
		{"KRANBELK_SCHEDULER_LEASE_PREFIX", "bad*", "prefix"},
	} {
		t.Run(test.key+"/"+test.value, func(t *testing.T) {
			s := settings(t, "fail-config", "1")
			s[test.key] = test.value
			out := launch(t, leaseFixtureBinary(), nil, s).wait(t, false, test.needle)
			if strings.Contains(out, "private-password") {
				t.Fatal("connection secret exposed")
			}
			missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"]+"-configured")
		})
	}
	s = settings(t, "stop", "1")
	s["KRANBELK_SCHEDULER_ACTION"] = "list"
	launch(t, leaseFixtureBinary(), nil, s).wait(t, false, "cannot be combined")
	missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"]+"-configured")
}
func TestGeneratedSchedulerOnceAndBusy(t *testing.T) {
	r := client(t)
	s := settings(t, "stop", "1")
	launch(t, leaseFixtureBinary(), nil, s).wait(t, true, "")
	if _, err := os.Stat(s["KRANBELK_SCHEDULER_TEST_MARKER"]); err != nil {
		t.Fatal(err)
	}
	assertReleased(t, r, s)
	s = settings(t, "fail-config", "1")
	token := foreignOwner(t, r, s)
	launch(t, leaseFixtureBinary(), nil, s).wait(t, true, "")
	missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"]+"-configured")
	value, err := r.Get(context.Background(), leaseKey(s)).Result()
	if err != nil || value != token {
		t.Fatal("busy worker changed ownership", err)
	}
}
func TestGeneratedSchedulerStandbyTakeoverAndCancel(t *testing.T) {
	r := client(t)
	s := settings(t, "stop", "0")
	foreignOwner(t, r, s)
	c := launch(t, leaseFixtureBinary(), nil, s)
	time.Sleep(1200 * time.Millisecond)
	missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"]+"-configured")
	if err := r.Del(context.Background(), leaseKey(s)).Err(); err != nil {
		t.Fatal(err)
	}
	c.wait(t, true, "")
	if _, err := os.Stat(s["KRANBELK_SCHEDULER_TEST_MARKER"]); err != nil {
		t.Fatal(err)
	}
	assertReleased(t, r, s)
	s = settings(t, "fail-config", "0")
	token := foreignOwner(t, r, s)
	c = launch(t, leaseFixtureBinary(), nil, s)
	time.Sleep(300 * time.Millisecond)
	if err := c.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	c.wait(t, true, "")
	missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"]+"-configured")
	value, err := r.Get(context.Background(), leaseKey(s)).Result()
	if err != nil || value != token {
		t.Fatal("standby cancel changed ownership", err)
	}
}
func TestGeneratedSchedulerFailuresAndTimeout(t *testing.T) {
	r := client(t)
	for _, mode := range []string{"fail-config", "error"} {
		s := settings(t, mode, "1")
		launch(t, leaseFixtureBinary(), nil, s).wait(t, false, "scheduler fixture")
		assertReleased(t, r, s)
	}
	s := settings(t, "block", "0")
	s["KRANBELK_SCHEDULER_LEASE_TIMEOUT"] = "100ms"
	launch(t, leaseFixtureBinary(), nil, s).wait(t, false, "deadline exceeded")
	assertReleased(t, r, s)
}
func TestGeneratedSchedulerOwnershipLossAndSignals(t *testing.T) {
	r := client(t)
	s := settings(t, "block", "0")
	c := launch(t, leaseFixtureBinary(), nil, s)
	waitMarker(t, c, s["KRANBELK_SCHEDULER_TEST_MARKER"])
	token := foreignOwner(t, r, s)
	c.wait(t, false, "ownership was lost")
	value, err := r.Get(context.Background(), leaseKey(s)).Result()
	if err != nil || value != token {
		t.Fatal("old worker deleted new owner", err)
	}
	for _, mode := range []string{"block", "mixed"} {
		s := settings(t, mode, "0")
		c := launch(t, leaseFixtureBinary(), nil, s)
		waitMarker(t, c, s["KRANBELK_SCHEDULER_TEST_MARKER"])
		if err := c.command.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		needle := ""
		if mode == "mixed" {
			needle = "scheduler fixture independent failure"
		}
		c.wait(t, mode == "block", needle)
		assertReleased(t, r, s)
	}
}
func TestSchedulerLeaseGenerationProtectsApplication(t *testing.T) {
	dir := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	manifest := []byte("application-owned manifest\n")
	if err = os.WriteFile("kinmokusei.toml", manifest, 0600); err != nil {
		t.Fatal(err)
	}
	cli := os.Getenv("KRANBELK_SCHEDULER_TEST_CLI")
	launch(t, cli, []string{"make", "scheduler", "--backend", "interval", "--lease", "redis"}, nil).wait(t, true, "")
	source, err := os.ReadFile("app/scheduler.km")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"make", "scheduler", "--backend", "cron", "--timezone", "UTC", "--lease", "redis"}, {"make", "scheduler", "--backend", "interval", "--lease", "unknown", "--force"}, {"make", "scheduler", "--backend", "interval", "--lease", "", "--force"}, {"make", "scheduler", "--backend", "cron", "--lease", "redis", "--force"}} {
		launch(t, cli, args, nil).wait(t, false, "")
		current, err := os.ReadFile("app/scheduler.km")
		if err != nil || !bytes.Equal(current, source) {
			t.Fatal("refused generation changed source", err)
		}
	}
	current, err := os.ReadFile("kinmokusei.toml")
	if err != nil || !bytes.Equal(current, manifest) {
		t.Fatal("generation changed manifest", err)
	}
}
func TestStandardCLILeaseListingOnceAndForcedStop(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Clean(filepath.Join(cwd, "..", ".."))
	if err = os.Chdir(app); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	cli := os.Getenv("KRANBELK_SCHEDULER_TEST_CLI")
	s := settings(t, "stop", "1")
	s["KRANBELK_SCHEDULER_REDIS_URL"] = "invalid://unused"
	s["KRANBELK_SCHEDULER_ONCE"] = "bad"
	s["KRANBELK_SCHEDULER_ACTION"] = "bad"
	launch(t, cli, []string{"schedule:list"}, s).wait(t, true, `"name":"fixture"`)
	missing(t, s["KRANBELK_SCHEDULER_TEST_MARKER"])
	s = settings(t, "stop", "bad")
	s["KRANBELK_SCHEDULER_ACTION"] = "bad"
	launch(t, cli, []string{"schedule:work", "--once"}, s).wait(t, true, "")
	if _, err = os.Stat(s["KRANBELK_SCHEDULER_TEST_MARKER"]); err != nil {
		t.Fatal(err)
	}
	s = settings(t, "stubborn", "0")
	c := launch(t, cli, []string{"schedule:work", "--shutdown-grace", "100ms"}, s)
	waitMarker(t, c, s["KRANBELK_SCHEDULER_TEST_MARKER"])
	if err = c.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	c.wait(t, false, "")
	r := client(t)
	until := time.Now().Add(4 * time.Second)
	for time.Now().Before(until) {
		count, err := r.Exists(context.Background(), leaseKey(s)).Result()
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("forced worker's lease did not expire")
}
