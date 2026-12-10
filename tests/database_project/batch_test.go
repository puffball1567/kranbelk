package databaseproject

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestBatchStatusAndSchema(t *testing.T) {
	cli, app := os.Getenv("KRANBELK_CLI_BINARY"), os.Getenv("KRANBELK_DATABASE_APP")
	if cli == "" || app == "" {
		t.Fatal("database project fixture is required")
	}
	command := func(source string, args ...string) *exec.Cmd {
		cmd := exec.Command(cli, args...)
		cmd.Dir = app
		cmd.Env = append(os.Environ(), "KRANBELK_DB_DSN="+source, "KRANBELK_BATCH_ACTION=unexpected", "KRANBELK_BATCH_RUN_KEY=ignored", "KRANBELK_BATCH_RUN_KEYS=ignored", "KRANBELK_BATCH_BACKEND=ignored", "KRANBELK_BATCH_LIMIT=invalid", "KRANBELK_BATCH_AFTER=ignored", "KRANBELK_BATCH_STATE=ignored")
		return cmd
	}
	var sqliteSchema []byte
	for _, test := range []struct{ backend, want string }{
		{"sqlite", "TEXT COLLATE BINARY"}, {"postgres", `TEXT COLLATE "C"`},
		{"mysql", "ENGINE=InnoDB"}, {"mariadb", "ENGINE=InnoDB"},
	} {
		output, err := command("", "batch:schema", "--backend", test.backend).CombinedOutput()
		if err != nil || !strings.HasPrefix(string(output), "CREATE TABLE kranbelk_batch_checkpoints ") ||
			!strings.HasSuffix(string(output), ";\n") || !strings.Contains(string(output), test.want) {
			t.Fatalf("schema %s: %v: %s", test.backend, err, output)
		}
		if test.backend == "sqlite" {
			sqliteSchema = output
		}
	}

	source := "file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "checkpoints.db"))
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	if output, err := command(source+"?mode=ro", "batch:status", "not-started").CombinedOutput(); err == nil || !strings.Contains(string(output), "kranbelk_batch_checkpoints") {
		t.Fatalf("expected missing schema error: %v: %s", err, output)
	}
	var stderr bytes.Buffer
	missing := command(source+"?mode=ro", "batch:statuses", "working", "empty")
	missing.Stderr = &stderr
	if output, err := missing.Output(); err == nil || len(output) != 0 || !strings.Contains(stderr.String(), "kranbelk_batch_checkpoints") {
		t.Fatalf("statuses without schema: %v, stdout %q, stderr %q", err, output, &stderr)
	}
	if _, err := db.Exec(string(sqliteSchema)); err != nil {
		t.Fatal(err)
	}
	const largeID int64 = 9007199254740993
	if _, err := db.Exec("INSERT INTO kranbelk_batch_checkpoints VALUES ('working',?,42,0),('empty',0,0,1)", largeID); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		key       string
		found     bool
		id, count int64
		done      bool
	}{{"not-started", false, 0, 0, false}, {"working", true, largeID, 42, false}, {"empty", true, 0, 0, true}} {
		output, err := command(source+"?mode=ro", "batch:status", test.key).CombinedOutput()
		if err != nil {
			t.Fatalf("status %s: %v: %s", test.key, err, output)
		}
		var status struct {
			Found    bool `json:"found"`
			Progress struct {
				LastID         int64 `json:"lastID"`
				CompletedItems int64 `json:"completedItems"`
				Done           bool  `json:"done"`
			} `json:"progress"`
		}
		if err := json.Unmarshal(output, &status); err != nil || !strings.Contains(string(output), `"lastID"`) ||
			status.Found != test.found || status.Progress.LastID != test.id || status.Progress.CompletedItems != test.count || status.Progress.Done != test.done {
			t.Fatalf("status %s: %v: %s", test.key, err, output)
		}
	}
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--limit", "1"}, `{"items":[{"runKey":"empty","progress":{"lastID":0,"completedItems":0,"done":true}}],"nextAfter":"empty"}`},
		{[]string{"--limit", "1", "--after", "empty"}, `{"items":[{"runKey":"working","progress":{"lastID":9007199254740993,"completedItems":42,"done":false}}],"nextAfter":""}`},
		{[]string{"--state", "unfinished"}, `{"items":[{"runKey":"working","progress":{"lastID":9007199254740993,"completedItems":42,"done":false}}],"nextAfter":""}`},
		{[]string{"--state", "completed", "--after", "empty"}, `{"items":[],"nextAfter":""}`},
	} {
		output, err := command(source+"?mode=ro", append([]string{"batch:list"}, test.args...)...).CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != test.want {
			t.Fatalf("list %v: %v: %s", test.args, err, output)
		}
	}
	for _, test := range []struct {
		keys []string
		want string
	}{
		{[]string{"empty"}, `[{"runKey":"empty","found":true,"progress":{"lastID":0,"completedItems":0,"done":true}}]`},
		{[]string{"working", "Working", "empty"}, `[{"runKey":"working","found":true,"progress":{"lastID":9007199254740993,"completedItems":42,"done":false}},{"runKey":"Working","found":false,"progress":{"lastID":0,"completedItems":0,"done":false}},{"runKey":"empty","found":true,"progress":{"lastID":0,"completedItems":0,"done":true}}]`},
	} {
		output, err := command(source+"?mode=ro", append([]string{"batch:statuses"}, test.keys...)...).CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != test.want {
			t.Fatalf("statuses %v: %v: %s", test.keys, err, output)
		}
	}
	keys := []string{"batch:statuses"}
	for n := 1; n <= 100; n++ {
		keys = append(keys, "unstarted-"+strconv.Itoa(n))
	}
	output, err := command(source+"?mode=ro", keys...).CombinedOutput()
	if err != nil {
		t.Fatalf("statuses at limit: %v: %s", err, output)
	}
	var statuses []struct {
		RunKey string `json:"runKey"`
		Found  bool   `json:"found"`
	}
	if err := json.Unmarshal(output, &statuses); err != nil || len(statuses) != 100 {
		t.Fatalf("statuses at limit: %v: %s", err, output)
	}
	for index, status := range statuses {
		if status.RunKey != keys[index+1] || status.Found {
			t.Fatalf("unexpected status for %q: %+v", keys[index+1], status)
		}
	}
	var rows int
	if err := db.QueryRow("SELECT COUNT(*) FROM kranbelk_batch_checkpoints").Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("status changed checkpoint count: %d %v", rows, err)
	}
}

func TestBatchCLIRequiresSupportedEntrypoint(t *testing.T) {
	cli := os.Getenv("KRANBELK_CLI_BINARY")
	if cli == "" {
		t.Fatal("CLI fixture is required")
	}
	project := t.TempDir()
	command := func(args ...string) (string, error) {
		cmd := exec.Command(cli, args...)
		cmd.Dir = project
		cmd.Env = append(os.Environ(), "KEIKA=compiler-should-not-run")
		output, err := cmd.CombinedOutput()
		return string(output), err
	}
	reject := func(message string, args ...string) {
		t.Helper()
		if output, err := command(args...); err == nil || !strings.Contains(output, message) {
			t.Fatalf("%v: %v: %s", args, err, output)
		}
	}
	reject("invalid SQL batch run key", "batch:status", "bad key")
	reject("invalid SQL batch run key", "batch:statuses", "valid", "comma,delimited")
	reject("duplicate SQL batch run key", "batch:statuses", "valid", "valid")
	reject("expected at least 1 positional", "batch:statuses")
	reject("expected at most 100 positional", append([]string{"batch:statuses"}, make([]string, 101)...)...)
	reject("--backend must be sqlite", "batch:schema", "--backend", "invalid")
	reject("--limit must be an integer from 1 to 100", "batch:list", "--limit", "101")
	reject("--after must be a valid SQL batch run key", "batch:list", "--after", "bad key")
	reject("run kranbelk make batch", "batch:status", "valid")
	reject("requires a database-enabled project", "make", "batch")
	if err := os.Mkdir(filepath.Join(project, "app"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "app", "database.km"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	entrypoint := filepath.Join(project, "app", "batch.km")
	if err := os.WriteFile(entrypoint, []byte("export const batchControlVersion = 0;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reject("does not support batch administration", "batch:status", "valid")
	if err := os.WriteFile(entrypoint, []byte("export const batchControlVersion = 1;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reject("does not support batch listing", "batch:list")
	reject("does not support batch:statuses", "batch:statuses", "valid")
	reject("compiler-should-not-run", "batch:status", "valid")
	reject("compiler-should-not-run", "batch:schema", "--backend", "sqlite")
	if err := os.WriteFile(entrypoint, []byte("export const batchControlVersion = 2;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reject("does not support batch:statuses", "batch:statuses", "valid")
	reject("compiler-should-not-run", "batch:list")
	reject("already exists", "make", "batch")
	if output, err := command("make", "batch", "--force"); err != nil {
		t.Fatalf("generate batch entrypoint: %v: %s", err, output)
	}
	generated, err := os.ReadFile(entrypoint)
	if err != nil || !strings.Contains(string(generated), "export const batchControlVersion = 3;") {
		t.Fatalf("generated entrypoint: %v: %s", err, generated)
	}
}
