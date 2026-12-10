package kranbelkcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateArtifactMatrix(t *testing.T) {
	tests := []struct {
		kind        string
		name        string
		wantPath    string
		wantSnippet string
	}{
		{"controller", "User", filepath.Join("app", "controllers", "user_controller.km"), "class UserController"},
		{"controller", "Admin/User", filepath.Join("app", "controllers", "admin", "user_controller.km"), "class UserController"},
		{"controller", `Admin\UserController`, filepath.Join("app", "controllers", "admin", "user_controller.km"), "class UserController"},
		{"controller", "admin_api/user-profile", filepath.Join("app", "controllers", "admin_api", "user_profile_controller.km"), "class UserProfileController"},
		{"model", "BlogPost", filepath.Join("app", "models", "blog_post.km"), "struct BlogPost"},
		{"seeder", "Accounts", filepath.Join("database", "seeders", "accounts_seeder.km"), "function seedAccounts"},
		{"seeder", "Demo/UsersSeeder", filepath.Join("database", "seeders", "demo", "users_seeder.km"), "function seedUsers"},
		{"job", "SendReport", filepath.Join("app", "jobs", "send_report_job.km"), "class SendReportJob"},
		{"job", "Reports/SendJob", filepath.Join("app", "jobs", "reports", "send_job.km"), "class SendJob"},
		{"task", "Cleanup", filepath.Join("app", "tasks", "cleanup_task.km"), "class CleanupTask"},
		{"task", `Reports\GenerateTask`, filepath.Join("app", "tasks", "reports", "generate_task.km"), "class GenerateTask"},
		{"service", "BillingService", filepath.Join("app", "services", "billing_service.km"), "class BillingService"},
		{"middleware", "Api/Auth", filepath.Join("app", "middleware", "api", "auth_middleware.km"), "class AuthMiddleware"},
	}

	for _, test := range tests {
		t.Run(test.kind+"/"+test.name, func(t *testing.T) {
			generated, err := generateArtifact(test.kind, test.name)
			if err != nil {
				t.Fatal(err)
			}
			if generated.Path != test.wantPath {
				t.Fatalf("path = %q, want %q", generated.Path, test.wantPath)
			}
			if !strings.Contains(generated.Contents, test.wantSnippet) {
				t.Fatalf("contents do not contain %q:\n%s", test.wantSnippet, generated.Contents)
			}
		})
	}
}

func TestGenerateArtifactRejectsInvalidInput(t *testing.T) {
	invalidNames := []string{
		"", " ", "/User", "User/", "Admin//User", ".", "..", "Admin/../User",
		"9User", "User Name", "User.name", "ユーザー", "Admin/.hidden", "Admin/",
	}
	for _, name := range invalidNames {
		t.Run(name, func(t *testing.T) {
			if _, err := generateArtifact("controller", name); err == nil {
				t.Fatalf("generateArtifact(%q) unexpectedly succeeded", name)
			}
		})
	}
	if _, err := generateArtifact("repository", "User"); err == nil {
		t.Fatal("unknown artifact kind unexpectedly succeeded")
	}
}

func TestGORMModelGenerationAndManifest(t *testing.T) {
	root := t.TempDir()
	manifest := "[project]\nname = \"demo\"\ngo-module = \"example.com/demo\"\ngo-version = \"1.25\"\n\n[dependencies]\n\"github.com/puffball1567/kranbelk\" = \"v0.1.0\"\n"
	if err := os.WriteFile(filepath.Join(root, "kinmokusei.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	first, err := writeGORMModel(root, "User", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[0] != filepath.Join(root, "orm-models", "user.go") || first[1] != filepath.Join(root, "app", "repositories", "user_repository.km") {
		t.Fatalf("unexpected paths %q", first)
	}
	generated, err := os.ReadFile(first[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"package models", "type User struct", "ID uint64 `gorm:\"primaryKey\"`", "CreatedAt time.Time"} {
		if !strings.Contains(string(generated), part) {
			t.Errorf("generated model missing %q", part)
		}
	}
	module, err := os.ReadFile(filepath.Join(root, "orm-models", "go.mod"))
	if err != nil || !strings.Contains(string(module), "module example.com/demo/orm-models") {
		t.Fatalf("module = %q, %v", module, err)
	}
	updated, err := os.ReadFile(filepath.Join(root, "kinmokusei.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"[go.dependencies]", `"example.com/demo/orm-models" = "v0.1.0"`, `"gorm.io/gorm" = "v1.31.2"`, "[go.replacements]", `"example.com/demo/orm-models" = "./orm-models"`} {
		if !strings.Contains(string(updated), part) {
			t.Errorf("manifest missing %q", part)
		}
	}
	repository, err := os.ReadFile(filepath.Join(root, "app", "repositories", "user_repository.km"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"class UserRepository", "function create", "function findByID", "function findByIDWith", "function save", "function deleteByID", "function page", "function pageWith", "UserRepositoryKey", "provideUserRepository", `example.com/demo/orm-models`} {
		if !strings.Contains(string(repository), part) {
			t.Errorf("repository missing %q", part)
		}
	}
	if _, err := writeGORMModel(root, "User", false); err == nil {
		t.Fatal("existing model overwritten")
	}
	if _, err := writeGORMModel(root, "User", true); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(root, "kinmokusei.toml"))
	if err != nil || string(second) != string(updated) {
		t.Fatalf("manifest changed on repeat: %v", err)
	}
	nested, err := writeGORMModel(root, "Admin/Account", false)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(nested[0])
	if err != nil || !strings.Contains(string(contents), "package admin") {
		t.Fatalf("nested model = %q, %v", contents, err)
	}
	nestedRepository, err := os.ReadFile(filepath.Join(root, "app", "repositories", "admin", "account_repository.km"))
	if err != nil || !strings.Contains(string(nestedRepository), `example.com/demo/orm-models/admin`) {
		t.Fatalf("nested repository = %q, %v", nestedRepository, err)
	}
}

func TestGORMModelRejectsConflictingProjectState(t *testing.T) {
	if _, err := generateGORMModel("../User"); err == nil {
		t.Fatal("unsafe model name accepted")
	}
	if _, err := generateGORMRepository("User", ""); err == nil {
		t.Fatal("missing model module accepted")
	}
	root := t.TempDir()
	if _, err := writeGORMModel(root, "User", false); err == nil {
		t.Fatal("missing manifest accepted")
	}
	manifestPath := filepath.Join(root, "kinmokusei.toml")
	if err := os.WriteFile(manifestPath, []byte("[project]\nname = \"demo\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMModel(root, "User", false); err == nil {
		t.Fatal("missing go-module accepted")
	}
	base := "[project]\ngo-module = \"example.com/demo\"\n\n[go.dependencies]\n\"example.com/demo/orm-models\" = \"v9.0.0\"\n"
	if err := os.WriteFile(manifestPath, []byte(base), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMModel(root, "User", false); err == nil {
		t.Fatal("conflicting dependency accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "orm-models", "user.go")); !os.IsNotExist(err) {
		t.Fatalf("failed generation left model behind: %v", err)
	}
	if err := os.WriteFile(manifestPath, []byte("[project]\ngo-module = \"example.com/demo\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "orm-models"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "orm-models", "go.mod"), []byte("module another.example/model\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMModel(root, "User", false); err == nil {
		t.Fatal("conflicting module accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "orm-models", "user.go")); !os.IsNotExist(err) {
		t.Fatalf("conflicting module left model behind: %v", err)
	}
}

func TestGORMModelFields(t *testing.T) {
	generated, err := generateGORMModelWithFields("User", "name:string:required,email:string:unique,active:bool,group_id:uint64:index,avatar:bytes,joined:time.Time")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"Name string `gorm:\"not null\"`", "Email string `gorm:\"size:191;uniqueIndex\"`",
		"Active bool", "GroupID uint64 `gorm:\"index\"`", "Avatar []byte", "Joined time.Time",
	} {
		if !strings.Contains(generated.Contents, part) {
			t.Errorf("model missing %q", part)
		}
	}
	for _, fields := range []string{
		"name", "name:decimal", "ID:string", "created_at:string", "name:string,name:int",
		"name:string:required:required", "name:string:unknown", "name:string:unique:index",
		"payload:bytes:index", "9name:string", "name:string,",
	} {
		if _, err := generateGORMModelWithFields("User", fields); err == nil {
			t.Errorf("invalid fields %q accepted", fields)
		}
	}
}

func TestGORMModelExplicitTable(t *testing.T) {
	generated, err := generateGORMModelWithTable("Admin/Account", "name:string", "", "", "admin_accounts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(generated.Contents, `func (Account) TableName() string { return "admin_accounts" }`) {
		t.Fatal("explicit table name was not generated")
	}
	if _, err := generateGORMModelWithTable("User", "", "", "", "users;drop"); err == nil {
		t.Fatal("unsafe table name accepted")
	}
}

func TestGORMModelRelations(t *testing.T) {
	child, err := generateGORMModelWithRelations("User", "name:string:required", "Team", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"TeamID uint64 `gorm:\"index\"`", "Team Team `gorm:\"foreignKey:TeamID\"`"} {
		if !strings.Contains(child.Contents, part) {
			t.Errorf("belongs-to model missing %q", part)
		}
	}
	parent, err := generateGORMModelWithRelations("Team", "name:string", "", "Users:User:TeamID")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parent.Contents, "Users []User `gorm:\"foreignKey:TeamID\"`") {
		t.Fatal("has-many model missing expected association")
	}
	repository, err := generateGORMRepositoryWithRelations("User", "example.com/demo/orm-models", "Team", "Notes:Note:UserID")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`association == "Team"`, `association == "Notes"`, "function findByIDWith", "function pageWith", "unknown model association"} {
		if !strings.Contains(repository.Contents, part) {
			t.Errorf("repository missing %q", part)
		}
	}
	for _, test := range []struct{ fields, belongsTo, hasMany string }{
		{"team_id:uint64", "Team", ""},
		{"team:string", "Team", ""},
		{"", "Team,Team", ""},
		{"", "other/Team", ""},
		{"", "Team,", ""},
		{"", "", "Users:User"},
		{"", "", "Users:User:WrongID"},
		{"users:string", "", "Users:User:TeamID"},
		{"", "", "Users:User:TeamID,Users:User:TeamID"},
	} {
		if _, err := generateGORMModelWithRelations("Team", test.fields, test.belongsTo, test.hasMany); err == nil {
			t.Errorf("invalid relations accepted: %+v", test)
		}
	}
}

func TestGORMModelDoesNotOverwriteExistingRepository(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "kinmokusei.toml"), []byte("[project]\ngo-module = \"example.com/demo\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	repositoryPath := filepath.Join(root, "app", "repositories", "user_repository.km")
	if err := os.MkdirAll(filepath.Dir(repositoryPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(repositoryPath, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMModel(root, "User", false); err == nil {
		t.Fatal("existing repository was overwritten")
	}
	if _, err := os.Stat(filepath.Join(root, "orm-models", "user.go")); !os.IsNotExist(err) {
		t.Fatalf("model was partially written: %v", err)
	}
	contents, err := os.ReadFile(repositoryPath)
	if err != nil || string(contents) != "custom" {
		t.Fatalf("repository changed to %q: %v", contents, err)
	}
}

func TestCreateTableMigrationGeneration(t *testing.T) {
	for _, test := range []struct{ backend, idType, timestampType, binaryType, quote, textType string }{
		{"postgres", "BIGINT GENERATED BY DEFAULT AS IDENTITY", "TIMESTAMPTZ", "BYTEA", `"`, "VARCHAR(191)"},
		{"mariadb", "BIGINT UNSIGNED AUTO_INCREMENT", "DATETIME(6)", "LONGBLOB", "`", "VARCHAR(191)"},
		{"mysql", "BIGINT UNSIGNED AUTO_INCREMENT", "DATETIME(6)", "LONGBLOB", "`", "VARCHAR(191)"},
		{"sqlite", "INTEGER PRIMARY KEY AUTOINCREMENT", "DATETIME", "BLOB", `"`, "TEXT"},
	} {
		t.Run(test.backend, func(t *testing.T) {
			generated, err := generateCreateTableMigration(test.backend, "users", "name:string:required,email:string:unique,active:bool,avatar:bytes", "Team:teams")
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range []string{
				"CREATE TABLE", test.idType, test.timestampType, test.binaryType,
				test.quote + "team_id" + test.quote, "REFERENCES " + test.quote + "teams" + test.quote,
				"CREATE UNIQUE INDEX", test.textType, "NOT NULL",
			} {
				if !strings.Contains(generated.Up, part) {
					t.Errorf("up SQL missing %q: %s", part, generated.Up)
				}
			}
			if generated.Down != "DROP TABLE "+test.quote+"users"+test.quote+";\n" {
				t.Fatalf("down SQL = %q", generated.Down)
			}
		})
	}
	for _, test := range []struct{ backend, table, fields, belongsTo string }{
		{"unknown", "users", "", ""},
		{"postgres", "users;drop", "", ""},
		{"postgres", "users", "team_id:uint64", "Team:teams"},
		{"postgres", "users", "", "Team"},
		{"postgres", "users", "", "Team:bad-table"},
		{"postgres", "users", "", "Team:teams,Team:teams"},
	} {
		if _, err := generateCreateTableMigration(test.backend, test.table, test.fields, test.belongsTo); err == nil {
			t.Errorf("invalid migration accepted: %+v", test)
		}
	}
}

func TestCreateTableCompositeIndexes(t *testing.T) {
	indexes := "add_named_index|events|ix_events_processed_created|processed,created_at\nadd_named_unique|events|uq_events_message_team|message,team_id"
	for _, backend := range []string{"postgres", "mariadb", "mysql", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			generated, err := generateCreateTableMigrationWithIndexes(backend, "events", "message:string:index,processed:bool", "Team:teams", indexes)
			if err != nil {
				t.Fatal(err)
			}
			quote := "`"
			if backend == "postgres" || backend == "sqlite" {
				quote = `"`
			}
			for _, want := range []string{
				"CREATE TABLE " + quote + "events" + quote,
				"CREATE INDEX " + quote + "ix_events_processed_created" + quote + " ON " + quote + "events" + quote + " (" + quote + "processed" + quote + ", " + quote + "created_at" + quote + ")",
				"CREATE UNIQUE INDEX " + quote + "uq_events_message_team" + quote + " ON " + quote + "events" + quote + " (" + quote + "message" + quote + ", " + quote + "team_id" + quote + ")",
			} {
				if !strings.Contains(generated.Up, want) {
					t.Errorf("up SQL missing %q: %s", want, generated.Up)
				}
			}
			if generated.Down != "DROP TABLE "+quote+"events"+quote+";\n" {
				t.Fatalf("down SQL = %q", generated.Down)
			}
		})
	}
	for _, test := range []struct{ backend, fields, indexes string }{
		{"postgres", "message:string:index,processed:bool", "add_named_index|other|ix_wrong|processed,created_at"},
		{"postgres", "message:string:index,processed:bool", "drop_named_index|events|ix_wrong"},
		{"postgres", "message:string:index,processed:bool", "add_named_index|events|ix_unknown|processed,missing"},
		{"postgres", "message:string:index,processed:bool", "add_named_index|events|ix_events_message|processed,created_at"},
		{"postgres", "message:string:index,processed:bool", indexes + "\nadd_named_unique|events|ix_events_processed_created|id,processed"},
		{"mysql", "message:string,processed:bool", "add_named_index|events|ix_text|message,processed"},
		{"mariadb", "payload:bytes,processed:bool", "add_named_index|events|ix_blob|payload,processed"},
	} {
		if _, err := generateCreateTableMigrationWithIndexes(test.backend, "events", test.fields, "Team:teams", test.indexes); err == nil {
			t.Errorf("invalid create indexes accepted: %+v", test)
		}
	}
}

func TestCreateTableBlueprintCompositePrimaryKey(t *testing.T) {
	for _, backend := range []string{"postgres", "mariadb", "mysql", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			generated, err := generateCreateTableBlueprintMigration(backend, "memberships", "role:string:required", "Team:teams,User:users", false, false, "team_id,user_id", "")
			if err != nil {
				t.Fatal(err)
			}
			quote := "`"
			if backend == "postgres" || backend == "sqlite" {
				quote = `"`
			}
			if strings.Contains(generated.Up, "\n  "+quote+"id"+quote+" ") || strings.Contains(generated.Up, quote+"created_at"+quote) || strings.Contains(generated.Up, quote+"updated_at"+quote) {
				t.Fatalf("unrequested standard columns: %s", generated.Up)
			}
			for _, want := range []string{"PRIMARY KEY (" + quote + "team_id" + quote + ", " + quote + "user_id" + quote + ")", "FOREIGN KEY (" + quote + "team_id" + quote + ")", "FOREIGN KEY (" + quote + "user_id" + quote + ")"} {
				if !strings.Contains(generated.Up, want) {
					t.Errorf("missing %q: %s", want, generated.Up)
				}
			}
			if generated.Down != "DROP TABLE "+quote+"memberships"+quote+";\n" {
				t.Fatalf("down SQL = %q", generated.Down)
			}
			withID, err := generateCreateTableBlueprintMigration(backend, "audit_entries", "name:string", "", true, false, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(withID.Up, "PRIMARY KEY") || strings.Contains(withID.Up, quote+"created_at"+quote) {
				t.Fatalf("id-only table: %s", withID.Up)
			}
		})
	}
	for _, test := range []struct {
		backend, fields, key, indexes string
		id, timestamps                bool
	}{
		{"postgres", "", "", "", false, false},
		{"postgres", "", "team_id,user_id", "", true, false},
		{"postgres", "", "team_id", "", false, false},
		{"postgres", "", "team_id,team_id", "", false, false},
		{"postgres", "", "team_id,missing", "", false, false},
		{"postgres", "", "team_id,bad-name", "", false, false},
		{"mysql", "code:string,active:bool", "code,active", "", false, false},
		{"mariadb", "data:bytes,active:bool", "data,active", "", false, false},
		{"mysql", "", "team_id,user_id", "add_named_index|memberships|ix_missing_time|team_id,created_at", false, false},
	} {
		if _, err := generateCreateTableBlueprintMigration(test.backend, "memberships", test.fields, "Team:teams,User:users", test.id, test.timestamps, test.key, test.indexes); err == nil {
			t.Errorf("invalid key accepted: %+v", test)
		}
	}
}

func TestAlterTableMigrationGeneration(t *testing.T) {
	up := strings.Join([]string{
		"add_column|users|nickname:string:required:index",
		"add_column|users|active:bool",
		"rename_column|users|name|display_name",
		"add_unique|users|active",
		"set_default_string|users|nickname|O%27Brien",
		"set_default_integer|users|age|2",
		"set_default_boolean|users|active|true",
		"set_default_current_timestamp|users|visited_at|",
		"add_reference|users|Team|teams",
		"rename_table|old_users|archived_users",
	}, "\n")
	down := strings.Join([]string{
		"rename_table|archived_users|old_users",
		"drop_reference|users|Team",
		"drop_unique|users|active",
		"drop_default|users|nickname",
		"drop_default|users|age",
		"drop_default|users|active",
		"drop_default|users|visited_at",
		"rename_column|users|display_name|name",
		"drop_index|users|nickname",
		"drop_column|users|nickname",
	}, "\n")
	for _, backend := range []string{"postgres", "mariadb", "mysql"} {
		t.Run(backend, func(t *testing.T) {
			generated, err := generateAlterTableMigration(backend, up, down)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"ADD COLUMN", "VARCHAR(191) NOT NULL", "CREATE INDEX", "CREATE UNIQUE INDEX", "RENAME COLUMN", "ADD CONSTRAINT", "FOREIGN KEY", "RENAME TO"} {
				if !strings.Contains(generated.Up, want) {
					t.Errorf("up missing %q: %s", want, generated.Up)
				}
			}
			for _, want := range []string{"DROP COLUMN", "DROP INDEX", "RENAME COLUMN", "RENAME TO"} {
				if !strings.Contains(generated.Down, want) {
					t.Errorf("down missing %q: %s", want, generated.Down)
				}
			}
			if backend == "postgres" {
				if !strings.Contains(generated.Down, `DROP CONSTRAINT "fk_users_team_id"`) {
					t.Fatal(generated.Down)
				}
				if !strings.Contains(generated.Up, `SET DEFAULT 'O''Brien'`) {
					t.Fatal(generated.Up)
				}
			} else {
				if !strings.Contains(generated.Down, "DROP FOREIGN KEY `fk_users_team_id`") || !strings.Contains(generated.Down, "DROP INDEX `ix_users_team_id` ON `users`") {
					t.Fatal(generated.Down)
				}
				if !strings.Contains(generated.Up, `SET DEFAULT ('O''Brien')`) {
					t.Fatal(generated.Up)
				}
			}
			for _, want := range []string{"SET DEFAULT 2", "SET DEFAULT TRUE", "DROP DEFAULT"} {
				if !strings.Contains(generated.Up+generated.Down, want) {
					t.Errorf("missing %q", want)
				}
			}
			currentTimestamp := "SET DEFAULT CURRENT_TIMESTAMP"
			if backend == "mysql" {
				currentTimestamp = "SET DEFAULT (CURRENT_TIMESTAMP(6))"
			}
			if !strings.Contains(generated.Up, currentTimestamp) {
				t.Errorf("missing %q", currentTimestamp)
			}
			if strings.Index(generated.Up, "ADD COLUMN") > strings.Index(generated.Up, "CREATE INDEX") {
				t.Fatal("index precedes column")
			}
		})
	}
	for _, operation := range []string{
		"add_column|users|name:string:required:required", "add_column|users|avatar:bytes:index",
		"drop_column|users|bad-name", "rename_column|users|name|bad-name",
		"add_index|users|bad-name", "add_reference|users|Team|bad-table",
		"drop_reference|users|bad-name", "rename_table|users|bad-table",
		"unknown|users|name", "add_index|users", "drop_column|users|name|extra",
		"add_column|bad-table|name:string", "add_column|users|x:decimal",
		"set_default_string|users|bad-name|x", "set_default_string|users|name|bad%ZZ",
		"set_default_integer|users|age|oops", "set_default_boolean|users|active|maybe",
		"set_default_current_timestamp|users|seen|now", "drop_default|users|bad-name",
	} {
		if _, err := generateAlterTableMigration("postgres", operation, "drop_column|users|name"); err == nil {
			t.Errorf("invalid operation %q accepted", operation)
		}
	}
	if _, err := generateAlterTableMigration("sqlite", up, down); err == nil {
		t.Fatal("unsupported backend accepted")
	}
	if _, err := generateAlterTableMigration("postgres", "", down); err == nil {
		t.Fatal("empty up accepted")
	}
	if _, err := generateAlterMigrationBlueprintTemplate("bad-table"); err == nil {
		t.Fatal("unsafe template table accepted")
	}
	template, err := generateAlterMigrationBlueprintTemplate("users")
	if err != nil || !strings.Contains(template, `schema.alterTable("users")`) || !strings.Contains(template, `table.dropColumn("new_column")`) {
		t.Fatalf("template = %q, %v", template, err)
	}
}

func TestCompositeMigrationIndexes(t *testing.T) {
	up := "add_named_index|users|ix_users_state_date|active,created_at\nadd_named_unique|users|uq_users_team_email|team_id,email"
	down := "drop_named_index|users|uq_users_team_email\ndrop_named_index|users|ix_users_state_date"
	for _, backend := range []string{"postgres", "mariadb", "mysql"} {
		t.Run(backend, func(t *testing.T) {
			generated, err := generateAlterTableMigration(backend, up, down)
			if err != nil {
				t.Fatal(err)
			}
			quote := "`"
			if backend == "postgres" {
				quote = `"`
			}
			for _, want := range []string{
				"CREATE INDEX " + quote + "ix_users_state_date" + quote,
				"(" + quote + "active" + quote + ", " + quote + "created_at" + quote + ")",
				"CREATE UNIQUE INDEX " + quote + "uq_users_team_email" + quote,
			} {
				if !strings.Contains(generated.Up, want) {
					t.Errorf("up missing %q: %s", want, generated.Up)
				}
			}
			if backend == "postgres" {
				if !strings.Contains(generated.Down, `DROP INDEX "ix_users_state_date";`) {
					t.Fatal(generated.Down)
				}
			} else if !strings.Contains(generated.Down, "DROP INDEX `ix_users_state_date` ON `users`;") {
				t.Fatal(generated.Down)
			}
		})
	}
	for _, operation := range []string{
		"add_named_index|users|bad-name|active,created_at",
		"add_named_index|users|ix_users_active|active",
		"add_named_index|users|ix_users_active|active,active",
		"add_named_unique|users|uq_users_bad|active,bad-name",
		"add_named_index|users|ix_users_bad|active,",
		"add_named_index|users|" + strings.Repeat("x", 64) + "|active,created_at",
		"drop_named_index|users|bad-name",
	} {
		if _, err := generateAlterTableMigration("postgres", operation, down); err == nil {
			t.Errorf("invalid operation accepted: %q", operation)
		}
	}
}

func TestMigrationColumnDefaults(t *testing.T) {
	fields := "name:string:required:default_string=O%27Brien%2C+team%7Cnorth,active:bool:default_boolean=true,age:int:default_integer=0,seen_at:time.Time:default_current_timestamp="
	for _, backend := range []string{"postgres", "mariadb", "mysql"} {
		created, err := generateCreateTableMigration(backend, "users", fields, "")
		if err != nil {
			t.Fatal(err)
		}
		altered, err := generateAlterTableMigration(backend, "add_column|users|"+fields[:strings.Index(fields, ",")], "drop_column|users|name")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"VARCHAR(191) NOT NULL DEFAULT 'O''Brien, team|north'", "DEFAULT TRUE", "DEFAULT 0", "DEFAULT CURRENT_TIMESTAMP"} {
			if !strings.Contains(created.Up, want) {
				t.Errorf("%s create missing %q: %s", backend, want, created.Up)
			}
		}
		if !strings.Contains(altered.Up, "DEFAULT 'O''Brien, team|north'") {
			t.Errorf("%s alter default: %s", backend, altered.Up)
		}
		alteredTime, err := generateAlterTableMigration(backend, "add_column|users|seen_at:time.Time:default_current_timestamp=\nset_default_current_timestamp|users|seen_at|", "drop_column|users|seen_at")
		if err != nil {
			t.Fatal(err)
		}
		if backend == "mysql" {
			if !strings.Contains(created.Up, "DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6)") {
				t.Errorf("MySQL create timestamp precision: %s", created.Up)
			}
			if !strings.Contains(alteredTime.Up, "DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6)") || !strings.Contains(alteredTime.Up, "SET DEFAULT (CURRENT_TIMESTAMP(6))") {
				t.Errorf("MySQL alter timestamp precision: %s", alteredTime.Up)
			}
		} else if strings.Contains(alteredTime.Up, "CURRENT_TIMESTAMP(6)") {
			t.Errorf("%s timestamp syntax changed: %s", backend, alteredTime.Up)
		}
	}
	for _, field := range []string{
		"name:string:default_string=bad%ZZ", "name:string:default_string=back%5Cslash",
		"name:string:default_string=line%0Abreak", "name:string:default_string=", // empty is valid; checked below
		"age:int:default_string=text", "name:string:default_integer=5", "age:int:default_integer=2147483648",
		"quota:uint64:default_integer=-1", "active:bool:default_boolean=maybe",
		"name:string:default_current_timestamp=", "seen_at:time.Time:default_current_timestamp=now",
		"name:string:default_string=one:default_string=two", "name:string:default_unknown=x",
	} {
		if field == "name:string:default_string=" {
			continue
		}
		if _, err := generateCreateTableMigration("postgres", "users", field, ""); err == nil {
			t.Errorf("invalid default %q accepted", field)
		}
	}
	if _, err := generateCreateTableMigration("postgres", "users", "name:string:default_string=", ""); err != nil {
		t.Fatal("empty string default rejected:", err)
	}
}

func TestWriteArtifactSafetyAndOverwriteMatrix(t *testing.T) {
	root := t.TempDir()
	artifact := GeneratedFile{Path: filepath.Join("app", "services", "mail_service.km"), Contents: "first"}

	target, err := writeArtifact(root, artifact, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "first" {
		t.Fatalf("first write = (%q, %v)", got, err)
	}

	artifact.Contents = "second"
	if _, err := writeArtifact(root, artifact, false); err == nil {
		t.Fatal("non-forced overwrite unexpectedly succeeded")
	}
	if got, _ := os.ReadFile(target); string(got) != "first" {
		t.Fatalf("rejected overwrite changed file to %q", got)
	}
	if _, err := writeArtifact(root, artifact, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "second" {
		t.Fatalf("forced overwrite contents = %q", got)
	}

	unsafe := []string{"", ".", "..", filepath.Join("..", "escape.km"), filepath.Join(root, "absolute.km")}
	for _, path := range unsafe {
		if _, err := writeArtifact(root, GeneratedFile{Path: path, Contents: "bad"}, false); err == nil {
			t.Errorf("unsafe path %q unexpectedly succeeded", path)
		}
	}
	if _, err := writeArtifact(" ", artifact, false); err == nil {
		t.Fatal("blank root unexpectedly succeeded")
	}
}

func TestCreateProjectPresetMatrix(t *testing.T) {
	tests := []struct {
		preset       string
		wantFrontend bool
	}{
		{"api", false},
		{"html", false},
		{"react", true},
	}
	for _, test := range tests {
		t.Run(test.preset, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "example")
			if err := createProject(target, "example.com/acme/demo", test.preset); err != nil {
				t.Fatal(err)
			}
			required := []string{
				".gitignore", ".env.example", "kinmokusei.toml", filepath.Join("app", "providers.km"), filepath.Join("app", "main.km"), filepath.Join("app", "config.km"), filepath.Join("database", "migrations", ".gitkeep"), filepath.Join("database", "seeders", ".gitkeep"),
				filepath.Join("app", "logging.km"),
				filepath.Join("app", "worker.km"), filepath.Join("app", "scheduler.km"),
				filepath.Join("app", "routes.km"), filepath.Join("app", "controllers", "home_controller.km"),
				filepath.Join("tests", "smoke.km"),
			}
			for _, path := range required {
				if _, err := os.Stat(filepath.Join(target, path)); err != nil {
					t.Errorf("required file %s: %v", path, err)
				}
			}
			smoke, err := os.ReadFile(filepath.Join(target, "tests", "smoke.km"))
			if err != nil {
				t.Fatal(err)
			}
			for _, check := range []string{
				`client.get("/")`, `client.get("/health")`, `client.get("/__kranbelk_smoke_missing__")`,
				`client.request("POST", "/health", "", nil)`,
			} {
				if !strings.Contains(string(smoke), check) {
					t.Errorf("generated smoke test is missing %q", check)
				}
			}
			packagePath := filepath.Join(target, "frontend", "package.json")
			_, packageError := os.Stat(packagePath)
			_, frontendModuleError := os.Stat(filepath.Join(target, "app", "frontend.km"))
			if test.wantFrontend {
				if frontendModuleError != nil {
					t.Fatal(frontendModuleError)
				}
				if packageError != nil {
					t.Fatal(packageError)
				}
				contents, _ := os.ReadFile(packagePath)
				var document map[string]any
				if err := json.Unmarshal(contents, &document); err != nil {
					t.Fatalf("invalid frontend package JSON: %v", err)
				}
			} else if !os.IsNotExist(packageError) {
				t.Fatalf("API preset unexpectedly created frontend: %v", packageError)
			}
			if !test.wantFrontend && !os.IsNotExist(frontendModuleError) {
				t.Fatal("API preset unexpectedly created frontend module", frontendModuleError)
			}
			manifest, err := os.ReadFile(filepath.Join(target, "kinmokusei.toml"))
			if err != nil || !strings.Contains(string(manifest), `go-module = "example.com/acme/demo"`) {
				t.Fatalf("manifest = %q, err = %v", manifest, err)
			}
			if _, err := os.Stat(target + ".kranbelk-tmp"); !os.IsNotExist(err) {
				t.Fatalf("temporary directory remains: %v", err)
			}
		})
	}
}

func TestCreateProjectRejectsInvalidAndExistingTargets(t *testing.T) {
	base := t.TempDir()
	invalidModules := []string{"", "/absolute", "example.com//demo", "example.com/demo/", "example.com/a b", "例.jp/demo"}
	for index, module := range invalidModules {
		target := filepath.Join(base, "invalid-"+string(rune('a'+index)))
		if err := createProject(target, module, "api"); err == nil {
			t.Errorf("invalid module %q unexpectedly succeeded", module)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("invalid module %q left a target behind", module)
		}
	}
	if err := createProject(filepath.Join(base, "bad-preset"), "example.com/demo", "fullstack"); err == nil {
		t.Fatal("unknown preset unexpectedly succeeded")
	}
	if err := createProject(" ", "example.com/demo", "api"); err == nil {
		t.Fatal("blank target unexpectedly succeeded")
	}

	existing := filepath.Join(base, "existing")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createProject(existing, "example.com/demo", "api"); err == nil {
		t.Fatal("existing target unexpectedly succeeded")
	}

	blocked := filepath.Join(base, "blocked")
	if err := os.Mkdir(blocked+".kranbelk-tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createProject(blocked, "example.com/demo", "api"); err == nil {
		t.Fatal("existing temporary target unexpectedly succeeded")
	}
}

func TestGeneratedProviderNamesIncludeKindAndNamespace(t *testing.T) {
	for _, test := range []struct{ kind, name, binding string }{
		{"controller", "User", "controller/UserController"},
		{"controller", "Admin/User", "controller/admin/UserController"},
		{"controller", `Public\UserController`, "controller/public/UserController"},
		{"service", "Billing", "service/BillingService"},
		{"service", "Admin/Billing", "service/admin/BillingService"},
	} {
		artifact, err := generateArtifact(test.kind, test.name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(artifact.Contents, `name: "`+test.binding+`"`) != 2 {
			t.Fatalf("key/provider binding %q missing from %s", test.binding, artifact.Contents)
		}
	}
}

func TestDatabaseProjectPresets(t *testing.T) {
	for _, preset := range []string{"api", "html", "react"} {
		for _, backend := range []string{"none", "sqlite", "postgres", "mariadb", "mysql"} {
			t.Run(preset+"/"+backend, func(t *testing.T) {
				target := filepath.Join(t.TempDir(), "app")
				if err := createProjectWithDatabase(target, "example.com/database-app", preset, backend); err != nil {
					t.Fatal(err)
				}
				read := func(path string) string {
					t.Helper()
					data, err := os.ReadFile(filepath.Join(target, path))
					if err != nil {
						t.Fatal(err)
					}
					return string(data)
				}
				manifest := read("kinmokusei.toml")
				providers := read("app/providers.km")
				if backend == "none" {
					if _, err := os.Stat(filepath.Join(target, "app/database.km")); !os.IsNotExist(err) {
						t.Fatal("no-database project created database provider", err)
					}
					if strings.Contains(manifest, "gorm") || strings.Contains(providers, "configureDatabase") {
						t.Fatal("no-database project acquired ORM dependencies")
					}
					if _, err := os.Stat(filepath.Join(target, "app/batch.km")); !os.IsNotExist(err) {
						t.Fatal("no-database project acquired a batch entrypoint", err)
					}
					return
				}
				if !strings.Contains(manifest, `"github.com/puffball1567/kranbelk/adapters/gorm" = "v0.1.0"`) || !strings.Contains(manifest, `"gorm.io/gorm" = "v1.31.2"`) {
					t.Fatal("missing ORM dependencies")
				}
				if !strings.Contains(providers, "configureDatabase(kernel)?;") || !strings.Contains(read(".env.example"), "KRANBELK_DB_DSN=") {
					t.Fatal("missing database configuration hook")
				}
				database := read("app/database.km")
				if !strings.Contains(database, `adapter.OpenContext(context, pool, "`+backend+`")`) {
					t.Fatal("wrong ORM dialect")
				}
				batch := read("app/batch.km")
				if !strings.Contains(batch, "export const batchControlVersion = 3;") ||
					!strings.Contains(batch, "readSQLBatchProgress(context, database, backend,") ||
					!strings.Contains(batch, "readSQLBatchStatuses(context, database, backend, runKeys)") ||
					!strings.Contains(batch, "listSQLBatchProgress(context, database, backend,") ||
					!strings.Contains(batch, `sqlBatchSchema(os.Getenv("KRANBELK_BATCH_BACKEND"))`) {
					t.Fatal("database project is missing batch administration")
				}
				databaseScope := read("app/database_scope.km")
				if !strings.Contains(databaseScope, "public function batchStatuses(runKeys: bstring[]): Result<SQLBatchStatus[]>") ||
					!strings.Contains(databaseScope, "return readSQLBatchStatusesTransactions(this.context(), backend, runKeys,") {
					t.Fatal("generated database scope is missing selected batch statuses")
				}
				for _, api := range []string{"public function table(name:", "public function leftJoin(", "public function selectAs(", "adapter.ReadTableRows", "adapter.CountTableRows", "public function runSQLiteBatch(", "public function runSQLBatch(", "public function batchProgress(", "this.execution.SQLBatchReadTransaction", "public function runSQLBatchJobStep(", "runSQLBatchJobStepTransactions", "this.execution.SQLBatchTransaction"} {
					if !strings.Contains(databaseScope, api) {
						t.Errorf("generated database scope missing API %s", api)
					}
				}
				if (backend == "sqlite") != strings.Contains(manifest, "modernc.org/sqlite") {
					t.Fatal("incorrect SQLite dependency")
				}
				_, outboxError := os.Stat(filepath.Join(target, "app", "outbox.km"))
				if backend == "sqlite" {
					if outboxError != nil || !strings.Contains(read("app/outbox.km"), "configureDatabase(kernel)?;") || !strings.Contains(read("app/outbox.km"), "KRANBELK_OUTBOX_SCHEMA") || !strings.Contains(read("app/outbox.km"), "export const outboxControlVersion = 1;") || !strings.Contains(read("app/outbox.km"), "outbox.failed(context,") || !strings.Contains(read("app/outbox.km"), "outbox.requeueFailed(context,") {
						t.Fatal("SQLite project missing outbox worker/schema entrypoint", outboxError)
					}
				} else if !os.IsNotExist(outboxError) {
					t.Fatal("server SQL project acquired a SQLite outbox entrypoint")
				}
				if backend == "sqlite" && !strings.Contains(read(".gitignore"), "/database/*.db*") {
					t.Fatal("SQLite data is not ignored")
				}
			})
		}
	}
	target := filepath.Join(t.TempDir(), "invalid")
	if err := createProjectWithDatabase(target, "example.com/app", "api", "oracle"); err == nil {
		t.Fatal("unsupported backend accepted")
	}
	for _, path := range []string{target, target + ".kranbelk-tmp"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("invalid backend left artifacts", err)
		}
	}
}

func TestEntityGenerationAndWriting(t *testing.T) {
	for _, name := range []string{"Account", "Admin/Account", "Admin/Billing/Account"} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			if err := createProject(root, "example.com/entity", "api"); err != nil {
				t.Fatal(err)
			}
			paths, err := writeGORMEntity(root, name, "name:string:unique,active:bool,data:bytes,joined_at:time.Time,total:uint64", "entity_accounts", false)
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) != 7 {
				t.Fatalf("artifacts = %v", paths)
			}
			read := func(path string) string {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			row, entity, repository := read(paths[0]), read(paths[1]), read(paths[2])
			if !strings.Contains(row, `return "entity_accounts"`) {
				t.Fatal("custom table mapping missing")
			}
			if !strings.Contains(entity, "export class Account") || !strings.Contains(entity, "export struct AccountValues") || strings.Contains(entity, "gorm") {
				t.Fatal("Entity exposes ORM storage type")
			}
			if !strings.Contains(repository, "Result<Account>") || !strings.Contains(repository, "Result<Account[]>") || strings.Contains(repository, ".Save(") {
				t.Fatal("Entity repository mapping or strict update contract missing")
			}
			for _, api := range []string{"public function query(): AccountQuery", "public function with(association: bstring): AccountQuery", "save(entity: Account | null)", "execution.context()", "this.repository.readQueryFirst(this.plan, this.associations)"} {
				if !strings.Contains(repository, api) {
					t.Fatal("missing implicit-context query API", api)
				}
			}
			if strings.Contains(repository, "context: contextpkg.Context") || strings.Contains(repository, "withTeam") {
				t.Fatal("Entity API exposes operation Context or generated per-relation methods")
			}
			entityRelative, err := filepath.Rel(filepath.Dir(paths[2]), strings.TrimSuffix(paths[1], ".km"))
			if err != nil || !strings.Contains(repository, `from "`+filepath.ToSlash(entityRelative)+`"`) {
				t.Fatal("namespaced Entity import is incorrect", err)
			}
			manifestPath := filepath.Join(root, "kinmokusei.toml")
			manifest := read(manifestPath)
			if !strings.Contains(manifest, `"example.com/entity/orm-models" = "./orm-models"`) {
				t.Fatal("missing local model module replacement")
			}
			if _, err := writeGORMEntity(root, name, "name:string", "", false); err == nil {
				t.Fatal("Entity generation overwrote existing artifacts")
			}
			if _, err := writeGORMEntity(root, name, "name:string", "", true); err != nil {
				t.Fatal(err)
			}
			if read(manifestPath) != manifest {
				t.Fatal("rerun changed dependency declarations")
			}
		})
	}
}

func TestEntityRejectsInvalidDeclarationsBeforeWriting(t *testing.T) {
	for _, field := range []string{"constructor:string", "class:string", "id:uint64", "name:unknown", "name:string,name:bool"} {
		t.Run(field, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			if err := createProject(root, "example.com/entity", "api"); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(root, "kinmokusei.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writeGORMEntity(root, "Account", field, "", false); err == nil {
				t.Fatal("invalid Entity declaration accepted")
			}
			if _, err := os.Stat(filepath.Join(root, "orm-models")); !os.IsNotExist(err) {
				t.Fatal("invalid Entity left model module behind", err)
			}
			after, err := os.ReadFile(filepath.Join(root, "kinmokusei.toml"))
			if err != nil || string(after) != string(before) {
				t.Fatal("invalid Entity changed manifest", err)
			}
		})
	}
	if _, err := generateGORMEntity("../Account", ""); err == nil {
		t.Fatal("invalid Entity name accepted")
	}
	if _, err := generateEntityRepository("Account", "", ""); err == nil {
		t.Fatal("missing row module accepted")
	}
	if _, err := generateEntityRepository("Account", "class:string", "example.com/models"); err == nil {
		t.Fatal("invalid repository field accepted")
	}
	if _, err := generateGORMEntity("Empty", ""); err != nil {
		t.Fatal(err)
	}
}

func TestEntityPreflightsEveryArtifact(t *testing.T) {
	for _, conflict := range []string{"orm-models/account.go", "app/entities/account.km", "app/repositories/account_repository.km", "app/mappers/account_mapper.km"} {
		t.Run(conflict, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			if err := createProject(root, "example.com/entity", "api"); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, conflict)
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("keep me"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := writeGORMEntity(root, "Account", "", "", false); err == nil {
				t.Fatal("conflict accepted")
			}
			contents, err := os.ReadFile(target)
			if err != nil || string(contents) != "keep me" {
				t.Fatal("conflicting artifact was changed", err)
			}
			if _, err := os.Stat(filepath.Join(root, "orm-models", "go.mod")); !os.IsNotExist(err) {
				t.Fatal("preflight failure wrote module", err)
			}
		})
	}
	root := filepath.Join(t.TempDir(), "app")
	if err := createProject(root, "example.com/entity", "api"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "app", "entities", "account.km"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMEntity(root, "Account", "", "", true); err == nil {
		t.Fatal("force accepted non-regular artifact")
	}
}

func TestNullableEntityAndRelationArtifacts(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := createProjectWithDatabase(root, "example.com/entities", "api", "sqlite"); err != nil {
		t.Fatal(err)
	}
	paths, err := writeGORMEntityWithRelations(root, "Admin/Member", "nickname:string:nullable:unique,active:bool:nullable,data:bytes:nullable", "Team?", "", "members", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 6 {
		t.Fatal(paths)
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	model := read("orm-models/admin/member.go")
	for _, declaration := range []string{"Nickname *string", "Active *bool", "Data *[]byte", "TeamID *uint64", "Team *Team", `size:191;uniqueIndex`} {
		if !strings.Contains(model, declaration) {
			t.Fatalf("model missing %q:\n%s", declaration, model)
		}
	}
	entity := read("app/entities/admin/member.km")
	for _, declaration := range []string{"nickname: Nullable<bstring> | null", "active: Nullable<boolean> | null", "data: Nullable<byte[]> | null", "teamID: Nullable<uint64> | null"} {
		if !strings.Contains(entity, declaration) {
			t.Fatal("missing native nullable declaration", declaration)
		}
	}
	if strings.Contains(entity, "import { Team") {
		t.Fatal("base Entity imports relation classes, reintroducing cycles")
	}
	repository := read("app/repositories/admin/member_repository.km")
	for _, method := range []string{"MemberWithRelations extends MemberRelationView", "findByIDWith", "pageWith", "normalizeMemberRelations", "applyMemberRelations"} {
		if !strings.Contains(repository, method) {
			t.Fatal("missing relation API", method)
		}
	}
	if !strings.Contains(read("app/nullable.km"), "MarshalJSON") {
		t.Fatal("nullable JSON value projection missing")
	}
	before := read("app/nullable.km")
	if _, err := writeGORMEntityWithRelations(root, "Admin/Member", "nickname:string:nullable", "Team?", "", "members", true); err != nil {
		t.Fatal(err)
	}
	if read("app/nullable.km") != before {
		t.Fatal("force replaced shared helper")
	}
}

func TestEntityNullableAndRelationValidation(t *testing.T) {
	for _, test := range []struct{ name, fields, parent, children string }{
		{"Member", "nickname:string:nullable:required", "", ""},
		{"Member", "nickname:string:nullable:nullable", "", ""},
		{"Member", "team_id:uint64", "Team?", ""},
		{"Member", "", "Team??", ""},
		{"Member", "", "MemberWithRelations", ""},
		{"Node", "parent:string", "Node?", ""},
		{"Node", "", "", "Node:Child:NodeID"},
		{"Member", "relation_loaded:bool", "", ""},
		{"Nullable", "", "", ""},
	} {
		t.Run(test.name+"/"+test.fields+test.parent+test.children, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			if err := createProject(root, "example.com/entities", "api"); err != nil {
				t.Fatal(err)
			}
			if _, err := writeGORMEntityWithRelations(root, test.name, test.fields, test.parent, test.children, "", false); err == nil {
				t.Fatal("invalid Entity definition accepted")
			}
			if _, err := os.Stat(filepath.Join(root, "orm-models")); !os.IsNotExist(err) {
				t.Fatal("invalid definition wrote model artifacts", err)
			}
		})
	}
	if _, err := generateGORMModelWithFields("Raw", "name:string:nullable"); err == nil {
		t.Fatal("raw model generator accepted unimplemented nullable syntax")
	}
	if _, err := generateGORMEntityWithRelations("Member", "", "Team", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := generateGORMEntityWithRelations("Node", "", "Node?", "Children:Node:NodeID"); err != nil {
		t.Fatal(err)
	}
	if _, err := generateEntityRepositoryWithRelations("Node", "", "example.com/models", "Node?", "Children:Node:NodeID"); err != nil {
		t.Fatal(err)
	}
	if entityModelAlias("admin_billing") == entityModelAlias(filepath.Join("admin", "billing")) {
		t.Fatal("distinct namespaces share a Go alias")
	}
}

func TestEntityProjectionDeclarationValidation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := createProjectWithDatabase(root, "example.com/projections", "api", "sqlite"); err != nil {
		t.Fatal(err)
	}
	for _, declaration := range []string{"Summary:", "Summary:title,title", "Summary:folder.name", "Summary:version", "Summary:*", "Summary:title;Summary:id", "RepositoryKey:title", "Query:title", "Summary:title,title=folder.name/string", "Summary:alias=folder.name/unknown", "Summary:null=folder.name/string", "Summary:alias=folder.name/string,another=folder.name/string"} {
		options := EntityGenerationOptions{Projections: declaration}
		if _, err := writeGORMEntityConfigured(root, "Document", "title:string:nullable", "Folder?", "", "documents", options, false); err == nil {
			t.Errorf("accepted invalid projection %q", declaration)
		}
		if _, err := os.Stat(filepath.Join(root, "orm-models", "document.go")); !os.IsNotExist(err) {
			t.Fatalf("an invalid declaration wrote the model: %v", err)
		}
	}
	options := EntityGenerationOptions{OptimisticLock: true, Projections: "Summary:id,title,version;Link:folderID,folderTitle=folder.title/string"}
	if _, err := writeGORMEntityConfigured(root, "Document", "title:string:nullable", "Folder?", "", "documents", options, false); err != nil {
		t.Fatal(err)
	}
}

func TestOptimisticEntityGeneration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := createProjectWithDatabase(root, "example.com/locking", "api", "sqlite"); err != nil {
		t.Fatal(err)
	}
	paths, err := writeGORMEntityWithOptions(root, "Admin/Document", "title:string,body:string:nullable", "Folder?", "", "documents", EntityOptions{OptimisticLock: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 7 {
		t.Fatal(paths)
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	model := read("orm-models/admin/document.go")
	if !strings.Contains(model, "Version int64 `gorm:\"not null;default:1\"`") {
		t.Fatal("version column missing")
	}
	entity := read("app/entities/admin/document.km")
	beforeClass := strings.SplitN(entity, "export class", 2)[0]
	if strings.Contains(beforeClass, "version:") || !strings.Contains(entity, "public version: int64") {
		t.Fatal("version must be metadata, not Values input")
	}
	repository := read("app/repositories/admin/document_repository.km")
	for _, operation := range []string{`.Where("version = ?", expected)`, "row.Version = expected + 1", "adapter.OptimisticConflict(database)", "deleteByID(id: uint64, version: int64)", "public function remove"} {
		if !strings.Contains(repository, operation) {
			t.Fatal("missing versioned operation", operation)
		}
	}
	if strings.Contains(repository, "const found = database.First(&existing") {
		t.Fatal("optimistic update uses a racy existence check")
	}
	mapper := read("app/mappers/admin/document_mapper.km")
	if !strings.Contains(mapper, "Version: entity.version") || !strings.Contains(mapper, "entity.version = row.Version") {
		t.Fatal("version metadata is not mapped")
	}
	helper := read("app/persistence_errors.km")
	if !strings.Contains(helper, "isOptimisticConflict") {
		t.Fatal("native conflict classifier missing")
	}
	if _, err := writeGORMEntityWithOptions(root, "Admin/Document", "title:string", "Folder?", "", "documents", EntityOptions{OptimisticLock: true}, true); err != nil {
		t.Fatal(err)
	}
	if read("app/persistence_errors.km") != helper {
		t.Fatal("force changed shared error helper")
	}
}

func TestOptimisticEntityValidationAndDefaultCompatibility(t *testing.T) {
	for _, test := range []struct{ fields, parent, children string }{
		{"version:int64", "", ""}, {"VERSION:int64", "", ""}, {"version:string:nullable", "", ""},
		{"", "Version?", ""}, {"", "", "Version:Child:DocumentID"},
	} {
		root := filepath.Join(t.TempDir(), "app")
		if err := createProject(root, "example.com/locking", "api"); err != nil {
			t.Fatal(err)
		}
		if _, err := writeGORMEntityWithOptions(root, "Document", test.fields, test.parent, test.children, "", EntityOptions{OptimisticLock: true}, false); err == nil {
			t.Fatal("reserved version declaration accepted", test)
		}
		if _, err := os.Stat(filepath.Join(root, "orm-models")); !os.IsNotExist(err) {
			t.Fatal("validation failure wrote artifacts", err)
		}
	}
	root := filepath.Join(t.TempDir(), "app")
	if err := createProject(root, "example.com/plain", "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMEntity(root, "Plain", "version:int64", "", false); err != nil {
		t.Fatal("plain Entity lost its ordinary version field", err)
	}
	if _, err := os.Stat(filepath.Join(root, "app", "persistence_errors.km")); !os.IsNotExist(err) {
		t.Fatal("unversioned Entity acquired optimistic helper", err)
	}
	if err := os.Mkdir(filepath.Join(root, "app", "persistence_errors.km"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMEntityWithOptions(root, "Locked", "", "", "", "", EntityOptions{OptimisticLock: true}, true); err == nil {
		t.Fatal("non-regular helper path accepted")
	}
}

func TestEntityRelationGraphGeneration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := createProjectWithDatabase(root, "example.com/graph", "api", "sqlite"); err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if _, err := writeGORMEntityWithRelations(root, "Team", "name:string", "", "Members:Member:TeamID", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := writeGORMEntityWithRelations(root, "Member", "name:string", "Team?", "", "", false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("app", "relations", "entity_relations.km")
	graph := read(path)
	for _, expected := range []string{
		"TeamRelationView extends Team", "MemberRelationView extends Member",
		"members: MemberRelationView[]", "team: TeamRelationView | null",
		"normalizeTeamRelations([parts[1]])", "restoreMemberRelations(rowChild, children)",
		"at most 64 relation paths", "at most 8 associations",
	} {
		if !strings.Contains(graph, expected) {
			t.Fatal("missing typed graph behavior", expected)
		}
	}
	// A forced replacement changes only this Entity's managed section.
	memberSection := strings.SplitN(graph, "// kranbelk:entity Member\n", 2)[1]
	if _, err := writeGORMEntity(root, "Team", "name:string", "", true); err != nil {
		t.Fatal(err)
	}
	updated := read(path)
	if strings.Count(updated, "// kranbelk:entity Team\n") != 1 || strings.Contains(updated, "public members:") || !strings.Contains(updated, memberSection) {
		t.Fatal("regeneration duplicated the graph or lost another Entity")
	}
	if _, err := writeGORMEntityWithRelations(root, "Admin/Node", "label:string", "Node?", "Children:Node:NodeID", "", false); err != nil {
		t.Fatal(err)
	}
	namespaced := read("app/relations/admin/entity_relations.km")
	if !strings.Contains(namespaced, "parent: NodeRelationView | null") || !strings.Contains(namespaced, `from "../../entities/admin/node"`) || read(path) != updated {
		t.Fatal("namespaces or self-graph imports are not isolated")
	}
	// Normal file-collision failure must leave the shared graph untouched.
	if _, err := writeGORMEntityWithRelations(root, "Team", "", "", "Members:Member:TeamID", "", false); err == nil || read(path) != updated {
		t.Fatal("failed generation mutated the shared graph", err)
	}
}

func TestEntityRelationGraphRejectsUnmanagedOrMalformedFiles(t *testing.T) {
	for _, shape := range []string{"unmanaged", "directory", "empty-section", "invalid-name", "duplicate"} {
		t.Run(shape, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			if err := createProject(root, "example.com/graph", "api"); err != nil {
				t.Fatal(err)
			}
			if _, err := writeGORMEntity(root, "Existing", "", "", false); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "app", "relations", "entity_relations.km")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			contents := string(original)
			switch shape {
			case "unmanaged":
				contents = "// user code\n"
			case "directory":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0755); err != nil {
					t.Fatal(err)
				}
			case "empty-section":
				contents += "\n// kranbelk:entity "
			case "invalid-name":
				contents += "\n// kranbelk:entity ../Other\n"
			case "duplicate":
				contents += "\n// kranbelk:entity Existing\n"
			}
			if shape != "directory" {
				if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
					t.Fatal(err)
				}
			}
			manifest, _ := os.ReadFile(filepath.Join(root, "kinmokusei.toml"))
			if _, err := writeGORMEntity(root, "Other", "", "", true); err == nil {
				t.Fatal("invalid shared graph was overwritten")
			}
			if _, err := os.Stat(filepath.Join(root, "app", "entities", "other.km")); !os.IsNotExist(err) {
				t.Fatal("graph validation wrote Entity artifacts", err)
			}
			after, _ := os.ReadFile(filepath.Join(root, "kinmokusei.toml"))
			if string(after) != string(manifest) {
				t.Fatal("failed graph validation changed dependencies")
			}
			if shape != "directory" {
				afterGraph, _ := os.ReadFile(path)
				if string(afterGraph) != contents {
					t.Fatal("failed graph validation changed shared code")
				}
			}
		})
	}
	if _, err := generateGORMEntity("MemberRelationView", ""); err == nil {
		t.Fatal("Entity name can collide with a shared read class")
	}
}

func TestAccountNoticeEntrypointBackendAndControlContract(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres", "mysql", "mariadb"} {
		file, err := generateAccountNoticeEntrypoint(backend)
		if err != nil {
			t.Fatal(backend, err)
		}
		if file.Path != "app/account_notices.km" || !strings.Contains(file.Contents, `const accountNoticeBackend = "`+backend+`";`) || !strings.Contains(file.Contents, "export const accountNoticeControlVersion = 1;") {
			t.Fatal("entrypoint did not bind the selected dialect/control protocol", backend)
		}
	}
	for _, backend := range []string{"", "none", "postgres;unexpected", "sqlite\nunknown"} {
		if _, err := generateAccountNoticeEntrypoint(backend); err == nil {
			t.Fatal("invalid backend accepted", backend)
		}
	}
}

func TestPortableOutboxEntrypointValidatesBackend(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres", "mysql", "mariadb"} {
		file, err := generateOutboxEntrypoint(backend)
		if err != nil || file.Path != "app/outbox.km" {
			t.Fatalf("%s: %v, path %q", backend, err, file.Path)
		}
		if !strings.Contains(file.Contents, `const outboxBackend = "`+backend+`";`) || !strings.Contains(file.Contents, "outbox.configure(context)?;") {
			t.Fatalf("%s does not select and configure its portable backend", backend)
		}
	}
	for _, backend := range []string{"", "unknown", "SQLite", `sqlite"; panic("injected")`} {
		if _, err := generateOutboxEntrypoint(backend); err == nil {
			t.Fatalf("invalid backend accepted: %q", backend)
		}
	}
}

func TestGenerateSchedulerEntrypoint(t *testing.T) {
	interval, err := generateSchedulerEntrypoint("interval", "")
	if err != nil || interval.Path != "app/scheduler.km" || !strings.Contains(interval.Contents, "createTaskScheduler()") {
		t.Fatal("interval generation", interval, err)
	}
	for _, zone := range []string{"UTC", "Asia/Tokyo", "America/New_York"} {
		cron, err := generateSchedulerEntrypoint("cron", zone)
		if err != nil || cron.Path != "app/scheduler.km" || !strings.Contains(cron.Contents, `createCronTaskScheduler("`+zone+`")`) {
			t.Fatal("cron generation", zone, err)
		}
		if !strings.Contains(cron.Contents, "export function configureScheduler") || !strings.Contains(cron.Contents, "expression: task.expression") || !strings.Contains(cron.Contents, "schedulerControlVersion = 1") {
			t.Fatal("cron entrypoint incomplete", zone)
		}
	}
	for _, test := range [][2]string{{"", ""}, {"Cron", "UTC"}, {"unknown", "UTC"}, {"interval", "UTC"}, {"cron", ""}, {"cron", "Local"}, {"cron", "../UTC"}, {"cron", "No/Such_Zone"}, {"cron", `UTC"); panic("injected")`}, {"cron", strings.Repeat("x", 129)}} {
		if _, err := generateSchedulerEntrypoint(test[0], test[1]); err == nil {
			t.Fatal("invalid scheduler configuration accepted", test)
		}
	}
}

func TestGenerateSchedulerEntrypointWithLease(t *testing.T) {
	for _, backend := range []string{"interval", "cron"} {
		zone := ""
		if backend == "cron" {
			zone = "UTC"
		}
		original, err := generateSchedulerEntrypoint(backend, zone)
		if err != nil {
			t.Fatal(err)
		}
		unchanged, err := generateSchedulerEntrypointWithLease(backend, zone, "")
		if err != nil || unchanged != original {
			t.Fatal("default scheduler changed", err)
		}
		leased, err := generateSchedulerEntrypointWithLease(backend, zone, "redis")
		if err != nil {
			t.Fatal(err)
		}
		if leased.Path != original.Path || !strings.Contains(leased.Contents, "adapters/redis-lease") || !strings.Contains(leased.Contents, "configureScheduler(scheduler)?;") {
			t.Fatal("lease generation incomplete", backend)
		}
	}
	if _, err := generateSchedulerEntrypointWithLease("interval", "", "unknown"); err == nil {
		t.Fatal("invalid lease backend accepted")
	}
	if _, err := generateSchedulerEntrypointWithLease("cron", "Local", "redis"); err == nil {
		t.Fatal("invalid cron zone accepted with lease")
	}
}

func TestGeneratedEntityQueryFilters(t *testing.T) {
	repository, err := generateEntityRepositoryWithRelations("User", "display_name:string,active:bool", "example.com/demo/orm-models", "Team?", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{"function where<T>", "function whereCompare<T>", "function whereIn<T>", "function whereNull(", "function whereNotNull(", "function orderBy(", "function first()", "function get()", "function count()", "function exists()", "jsonSnapshot(value)", "ReadWhereSnapshot", `Name: "displayName", Field: "DisplayName"`, `Name: "teamID", Field: "TeamID"`, `Name: "createdAt", Field: "CreatedAt"`, "this.scoped()?"} {
		if !strings.Contains(repository.Contents, api) {
			t.Errorf("generated query missing %s", api)
		}
	}
}

func TestGeneratedEntityConditionGroups(t *testing.T) {
	generated, err := generateEntityRepository("User", "name:string,active:bool", "example.com/demo/orm-models")
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{"export class UserConditions", "export alias UserConditionGroup", "function orWhere<T>", "function orWhereCompare<T>", "function orWhereIn<T>", "function orWhereNull(", "function orWhereNotNull(", "function whereGroup(callback: UserConditionGroup | null)", "function orWhereGroup(callback: UserConditionGroup | null)", "callback(new UserConditions())", "adapter.ReadRequireID(this.plan, id)"} {
		if !strings.Contains(generated.Contents, api) {
			t.Errorf("group API missing %q", api)
		}
	}
	start := strings.Index(generated.Contents, "export class UserConditions")
	end := strings.Index(generated.Contents, "export class UserQuery")
	if start < 0 || end <= start {
		t.Fatal("condition builder boundaries missing")
	}
	for _, terminal := range []string{"function first(", "function count(", "function get(", "function page(", "function with(", "function orderBy(", "function join(", "function leftJoin(", "function cursorPage(", "function countDistinct(", "function countNotNull(", "function countBy(", "function havingCount(", "function orHavingCount(", "function orderByCount(", "function sum(", "function min(", "function max(", "function sumBy(", "function minBy(", "function maxBy("} {
		if strings.Contains(generated.Contents[start:end], terminal) {
			t.Errorf("condition callback exposes %s", terminal)
		}
	}
}

func TestGeneratedEntityRelatedPredicates(t *testing.T) {
	generated, err := generateEntityRepositoryWithRelations("Team", "name:string", "example.com/demo/orm-models", "", "Members:Member:TeamID")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"function has(", "function doesntHave(", "function orHas(", "function orDoesntHave(", "function whereHas(", "function orWhereHas(", "function whereDoesntHave(", "function orWhereDoesntHave("} {
		if strings.Count(generated.Contents, method) != 2 {
			t.Errorf("related predicate missing from Query/Conditions: %s", method)
		}
	}
	if !strings.Contains(generated.Contents, "adapter.ReadWhereHas(this.plan, association, selected.conditionPlan()") || !strings.Contains(generated.Contents, "callback(new TeamConditions())") {
		t.Fatal("related callback does not use condition snapshots")
	}
}

func TestGeneratedEntityJoins(t *testing.T) {
	generated, err := generateEntityRepositoryWithRelations("Member", "name:string", "example.com/demo/orm-models", "Team?", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"function join(", "function leftJoin("} {
		if strings.Count(generated.Contents, method) != 1 {
			t.Errorf("join API missing or exposed in Conditions: %s", method)
		}
	}
	for _, call := range []string{"adapter.ReadJoin(this.plan, association, false)", "adapter.ReadJoin(this.plan, association, true)"} {
		if !strings.Contains(generated.Contents, call) {
			t.Errorf("missing join bridge %s", call)
		}
	}
}

func TestGeneratedEntityCursorPages(t *testing.T) {
	generated, err := generateEntityRepositoryWithRelations("Member", "name:string", "example.com/demo/orm-models", "Team?", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{"export struct MemberCursorPage", "public items: MemberWithRelations[]", "public nextCursor: bstring", "public hasMore: boolean", "function cursorPage(limit: int, cursor: bstring): Result<MemberCursorPage>", "adapter.ApplyReadJoinedCursor<entityRows.Member>", "window.Find(database, &rows)", "window.NextCursorFrom(rows[len(rows) - 1])?", "rows = rows[:limit]", "this.restoreWith(row, paths)"} {
		if !strings.Contains(generated.Contents, api) {
			t.Errorf("cursor API missing %q", api)
		}
	}
	if strings.Count(generated.Contents, "function cursorPage(") != 1 {
		t.Fatal("cursor terminal exposed in Conditions")
	}
}

func TestGeneratedEntityColumnCounts(t *testing.T) {
	generated, err := generateEntityRepositoryWithRelations("Member", "name:string", "example.com/demo/orm-models", "Team?", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"function countDistinct(", "function countNotNull("} {
		if strings.Count(generated.Contents, method) != 1 {
			t.Errorf("missing/condition-exposed aggregate: %s", method)
		}
	}
	for _, call := range []string{"readQueryCountValues(this.plan, this.associations, field, true)", "readQueryCountValues(this.plan, this.associations, field, false)", "adapter.ReadCountValues<entityRows.Member>", "normalizeMemberRelations(associations)?"} {
		if !strings.Contains(generated.Contents, call) {
			t.Errorf("aggregate generation missing %q", call)
		}
	}
}

func TestGeneratedEntityCountGroups(t *testing.T) {
	for _, name := range []string{"Member", "Admin/Node"} {
		generated, err := generateEntityRepository(name, "name:string", "example.com/demo/orm-models")
		if err != nil {
			t.Fatal(err)
		}
		for _, api := range []string{"CountGroup { public value: Nullable<bstring> | null; public count: int64; }", "function countBy(field: bstring, limit: int, offset: int)", "adapter.ReadTextCountGroups<", "value = nullable<bstring>(*key)", "import { Nullable, nullable }"} {
			if !strings.Contains(generated.Contents, api) {
				t.Errorf("group generation missing %q", api)
			}
		}
		for _, method := range []string{"function countBy(", "function countByInt(", "function countByUint("} {
			if strings.Count(generated.Contents, method) != 1 {
				t.Errorf("missing or condition-exposed group terminal %s", method)
			}
		}
		for _, api := range []string{
			"IntCountGroup { public value: Nullable<int64> | null; public count: int64; }",
			"UintCountGroup { public value: Nullable<uint64> | null; public count: int64; }",
			"adapter.ReadIntCountGroups<", "adapter.ReadUintCountGroups<",
		} {
			if !strings.Contains(generated.Contents, api) {
				t.Errorf("integer group generation missing %q", api)
			}
		}
	}
}

func TestGeneratedEntityHavingCounts(t *testing.T) {
	generated, err := generateEntityRepository("Member", "name:string", "example.com/demo/orm-models")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"function havingCount(", "function orHavingCount(", "function orderByCount("} {
		if strings.Count(generated.Contents, method) != 1 {
			t.Errorf("missing or condition-exposed group option %s", method)
		}
	}
	for _, call := range []string{"adapter.ReadHavingCount(this.plan, operator, value)", "adapter.ReadOrHavingCount(this.plan, operator, value)", "adapter.ReadOrderByCount(this.plan, direction)"} {
		if !strings.Contains(generated.Contents, call) {
			t.Errorf("missing group option bridge %s", call)
		}
	}
}

func TestGeneratedEntitySignedIntegerAggregates(t *testing.T) {
	generated, err := generateEntityRepository("Ledger", "balance:int64", "example.com/demo/orm-models")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"function sum(", "function min(", "function max(", "function sumBy(", "function minBy(", "function maxBy(", "function orderByAggregate("} {
		if strings.Count(generated.Contents, method) != 1 {
			t.Errorf("missing or condition-exposed integer aggregate %s", method)
		}
	}
	for _, api := range []string{"function sum(field: bstring): Result<int64>", "function min(field: bstring): Result<Nullable<int64> | null>", "function max(field: bstring): Result<Nullable<int64> | null>", "adapter.ReadIntegerAggregate<entityRows.Ledger>", "return ok(nullable<int64>(*value))", "adapter.ReadTextIntegerGroups<entityRows.Ledger>", "LedgerSumGroup { public key: Nullable<bstring> | null; public total: int64; }", "LedgerIntegerGroup { public key: Nullable<bstring> | null; public value: Nullable<int64> | null; }"} {
		if !strings.Contains(generated.Contents, api) {
			t.Errorf("integer aggregate generation missing %s", api)
		}
	}
	if !strings.Contains(generated.Contents, "adapter.ReadOrderByAggregate(this.plan, direction)") {
		t.Fatal("integer aggregate order is not wired to the query plan")
	}
}

func TestGeneratedEntityAverages(t *testing.T) {
	generated, err := generateEntityRepository("Ledger", "balance:int64", "example.com/demo/orm-models")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"function avg(", "function avgBy("} {
		if strings.Count(generated.Contents, method) != 1 {
			t.Errorf("missing or condition-exposed terminal %s", method)
		}
	}
	for _, api := range []string{
		"function avg(field: bstring): Result<Nullable<float64> | null>",
		"LedgerAverageGroup { public key: Nullable<bstring> | null; public value: Nullable<float64> | null; }",
		"adapter.ReadAverage<entityRows.Ledger>",
		"adapter.ReadTextAverageGroups<entityRows.Ledger>",
	} {
		if !strings.Contains(generated.Contents, api) {
			t.Errorf("average generation missing %s", api)
		}
	}
}

func TestGeneratedEntityIntegerKeyAggregates(t *testing.T) {
	generated, err := generateEntityRepository("Ledger", "balance:int64", "example.com/demo/orm-models")
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"Int", "Uint"} {
		for _, operation := range []string{"sum", "min", "max", "avg"} {
			method := "function " + operation + "By" + suffix + "("
			if strings.Count(generated.Contents, method) != 1 {
				t.Errorf("missing or condition-exposed terminal %s", method)
			}
		}
		for _, aggregate := range []string{"Integer", "Average"} {
			call := "adapter.Read" + suffix + aggregate + "Groups<entityRows.Ledger>"
			if !strings.Contains(generated.Contents, call) {
				t.Errorf("missing adapter bridge %s", call)
			}
		}
	}
}
