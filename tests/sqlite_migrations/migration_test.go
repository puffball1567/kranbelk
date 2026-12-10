package kranbelkcli

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func sqliteMigrationCommand(t *testing.T, root string, succeeds bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Getenv("KRANBELK_CLI_BINARY"), args...)
	command.Dir = root
	command.Env = append(os.Environ(),
		"KRANBELK_MIGRATION_DATABASE_URL=sqlite://"+filepath.ToSlash(filepath.Join(root, "test.db"))+"?_pragma=foreign_keys(1)",
		// Plain SQL migrations must not need the framework or the compiler.
		"KEIKA="+filepath.Join(root, "no-compiler"))
	output, err := command.CombinedOutput()
	if (err == nil) != succeeds {
		t.Fatalf("%v: success=%t, error=%v\n%s", args, succeeds, err, output)
	}
	return string(output)
}

func sqliteMigrationPool(t *testing.T, root string) *sql.DB {
	t.Helper()
	pool, err := sql.Open("sqlite", filepath.Join(root, "test.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func TestSQLiteMigrationCLIApplyRollbackAndReapply(t *testing.T) {
	root := t.TempDir()
	sqliteMigrationCommand(t, root, true, "make", "migration", "create_teams", "--backend", "sqlite", "--table", "teams", "--fields", "name:string:required:unique")
	sqliteMigrationCommand(t, root, true, "make", "migration", "create_users", "--backend", "sqlite", "--table", "users", "--fields",
		"name:string:required,email:string:unique,active:bool:default_boolean=true,score:float64,avatar:bytes,visits:uint64:default_integer=0,nickname:string:default_string=O%27Brien,seen:time.Time:default_current_timestamp=", "--belongs-to", "Team:teams")
	sqliteMigrationCommand(t, root, true, "migrate")
	pool := sqliteMigrationPool(t, root)
	if _, err := pool.Exec("INSERT INTO teams (name,created_at,updated_at) VALUES ('開発',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec("INSERT INTO users (name,email,team_id,score,avatar,created_at,updated_at) VALUES ('Alice','alice@example.test',1,1.5,x'00ff',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)"); err != nil {
		t.Fatal(err)
	}
	var active bool
	var visits int64
	var score float64
	var nickname, seen string
	var avatar []byte
	if err := pool.QueryRow("SELECT active,visits,score,avatar,nickname,CAST(seen AS TEXT) FROM users").Scan(&active, &visits, &score, &avatar, &nickname, &seen); err != nil {
		t.Fatal(err)
	}
	if !active || visits != 0 || score != 1.5 || len(avatar) != 2 || avatar[1] != 255 || nickname != "O'Brien" || seen == "" {
		t.Fatalf("SQLite field/default round trip: %v %d %f %v %q %q", active, visits, score, avatar, nickname, seen)
	}
	for _, query := range []string{
		"INSERT INTO users (name,email,team_id,created_at,updated_at) VALUES ('duplicate','alice@example.test',1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		"INSERT INTO users (name,team_id,created_at,updated_at) VALUES ('orphan',999,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		"INSERT INTO users (team_id,created_at,updated_at) VALUES (1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		"DELETE FROM teams WHERE id=1",
	} {
		if _, err := pool.Exec(query); err == nil {
			t.Fatal("generated constraint did not reject:", query)
		}
	}
	var indexes int
	if err := pool.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name IN ('uq_users_email','ix_users_team_id')").Scan(&indexes); err != nil || indexes != 2 {
		t.Fatalf("generated indexes = %d, %v", indexes, err)
	}
	// Both ordinary and precompiled paths operate on SQL pairs alone.
	sqliteMigrationCommand(t, root, true, "migrate:rollback", "--precompiled")
	if _, err := pool.Exec("SELECT * FROM users"); err == nil {
		t.Fatal("down migration did not remove users")
	}
	sqliteMigrationCommand(t, root, true, "migrate", "--precompiled")
	var count int
	if err := pool.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil || count != 0 {
		t.Fatalf("reapplied table: count=%d, %v", count, err)
	}
	sqliteMigrationCommand(t, root, true, "migrate:rollback")
	sqliteMigrationCommand(t, root, true, "migrate:rollback")
	if _, err := pool.Exec("SELECT * FROM teams"); err == nil {
		t.Fatal("parent down migration did not remove teams")
	}
}

func TestSQLiteMigrationCLIFailureRollsBackDDL(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "database", "migrations")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"000001_broken.up.sql":   "CREATE TABLE partial (id INTEGER PRIMARY KEY); INSERT INTO nonexistent VALUES (1);",
		"000001_broken.down.sql": "DROP TABLE partial;",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sqliteMigrationCommand(t, root, false, "migrate", "--precompiled")
	pool := sqliteMigrationPool(t, root)
	var count int
	if err := pool.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='partial'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed SQLite migration left partial DDL: count=%d, %v", count, err)
	}
	var dirty bool
	if err := pool.QueryRow("SELECT dirty FROM schema_migrations").Scan(&dirty); err != nil || !dirty {
		t.Fatalf("migration failure lost dirty state: %v, %v", dirty, err)
	}
}

func TestSQLiteMigrationCLIRejectsUnsupportedBlueprint(t *testing.T) {
	root := t.TempDir()
	for _, extra := range [][]string{{"--blueprint"}, {"--blueprint", "--alter"}} {
		args := append([]string{"make", "migration", "create_users", "--backend", "sqlite", "--table", "users"}, extra...)
		output := sqliteMigrationCommand(t, root, false, args...)
		if !strings.Contains(output, "--blueprint is not supported") {
			t.Fatalf("unexpected SQLite blueprint error: %s", output)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "database")); !os.IsNotExist(err) {
		t.Fatalf("invalid blueprint created files: %v", err)
	}
}

func TestSQLiteCompositeKeysAndIndexesExecute(t *testing.T) {
	pool := sqliteMigrationPool(t, t.TempDir())
	generated, err := generateCreateTableBlueprintMigration("sqlite", "memberships", "code:string,data:bytes,active:bool", "", false, false, "code,data",
		"add_named_index|memberships|ix_memberships_code_active|code,active")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(generated.Up); err != nil {
		t.Fatal("execute generated composite schema:", err, generated.Up)
	}
	if _, err := pool.Exec("INSERT INTO memberships (code,data) VALUES ('a',x'ff')"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"INSERT INTO memberships (code,data) VALUES ('a',x'ff')",
		"INSERT INTO memberships (data) VALUES (x'ff')",
		"INSERT INTO memberships (code) VALUES ('b')",
	} {
		if _, err := pool.Exec(query); err == nil {
			t.Fatal("SQLite composite primary key accepted invalid row:", query)
		}
	}
	if _, err := pool.Exec(generated.Down); err != nil {
		t.Fatal(err)
	}
}
