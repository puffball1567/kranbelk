package kranbelk

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationBlueprintBuildsMethodBasedSpecification(t *testing.T) {
	blueprint := NewMigrationBlueprint()
	if _, err := blueprint.Specification(); err == nil { t.Fatal("missing create table accepted") }
	table, err := blueprint.CreateTable("users")
	if err != nil { t.Fatal(err) }
	if _, err := blueprint.CreateTable("other"); err == nil { t.Fatal("second create table accepted") }
	if err := blueprint.DropTable("users"); err == nil { t.Fatal("drop table accepted in up") }
	blueprint.BeginDown()
	if _, err := blueprint.CreateTable("other"); err == nil { t.Fatal("create table accepted in down") }
	if err := blueprint.DropTable("users"); err != nil { t.Fatal(err) }
	if _, err := blueprint.Specification(); err == nil { t.Fatal("missing primary key accepted") }
	if table.Id() != table || table.Timestamps() != table { t.Fatal("id/timestamps did not return the table") }
	table.String("name").Required().Unique().DefaultString("O'Brien, team|north")
	table.Boolean("active").Index().DefaultBoolean(true)
	table.Integer("age").DefaultInteger(0)
	table.BigInteger("counter")
	table.UnsignedBigInteger("quota")
	table.Float("score")
	table.DateTime("joined_at").DefaultCurrentTimestamp()
	table.Binary("avatar")
	table.BelongsTo("Team", "teams")
	if table.IndexColumns("ix_users_active_joined", []string{"active", "joined_at"}) != table || table.UniqueColumns("uq_users_name_team", []string{"name", "team_id"}) != table { t.Fatal("named indexes did not return the table") }
	if err := blueprint.DropTable("users"); err == nil { t.Fatal("second down table accepted") }
	spec, err := blueprint.Specification()
	if err != nil { t.Fatal(err) }
	if spec.Table != "users" || spec.References != "Team:teams" { t.Fatalf("unexpected schema: %+v", spec) }
	if spec.IncludeID != "true" || spec.IncludeTimestamps != "true" || spec.PrimaryColumns != "" { t.Fatalf("unexpected standard columns: %+v", spec) }
	if spec.Indexes != "add_named_index|users|ix_users_active_joined|active,joined_at\nadd_named_unique|users|uq_users_name_team|name,team_id" { t.Fatalf("unexpected indexes: %q", spec.Indexes) }
	for _, field := range []string{"name:string:required:unique:default_string=O%27Brien%2C+team%7Cnorth", "active:bool:index:default_boolean=true", "age:int:default_integer=0", "counter:int64", "quota:uint64", "score:float64", "joined_at:time.Time:default_current_timestamp=", "avatar:bytes"} {
		if !strings.Contains(spec.Fields, field) { t.Errorf("missing %s in %q", field, spec.Fields) }
	}
}

func TestMigrationBlueprintCompositePrimaryKey(t *testing.T) {
	blueprint := NewMigrationBlueprint()
	table, err := blueprint.CreateTable("memberships")
	if err != nil { t.Fatal(err) }
	table.BelongsTo("Team", "teams")
	table.BelongsTo("User", "users")
	if table.CompositePrimaryKey([]string{"team_id", "user_id"}) != table { t.Fatal("composite key did not return the table") }
	blueprint.BeginDown()
	if err := blueprint.DropTable("memberships"); err != nil { t.Fatal(err) }
	spec, err := blueprint.Specification()
	if err != nil { t.Fatal(err) }
	if spec.IncludeID != "false" || spec.IncludeTimestamps != "false" || spec.PrimaryColumns != "team_id,user_id" || spec.References != "Team:teams,User:users" { t.Fatalf("unexpected pivot specification: %+v", spec) }

	conflict := NewMigrationBlueprint()
	conflictTable, err := conflict.CreateTable("memberships")
	if err != nil { t.Fatal(err) }
	conflictTable.Id().CompositePrimaryKey([]string{"team_id", "user_id"})
	conflict.BeginDown()
	if err := conflict.DropTable("memberships"); err != nil { t.Fatal(err) }
	if _, err := conflict.Specification(); err == nil { t.Fatal("id and composite key accepted together") }
	conflictTable.CompositePrimaryKey([]string{"team_id"})
	if _, err := conflict.Specification(); err == nil { t.Fatal("id and single key accepted together") }
	missing := NewMigrationBlueprint()
	missingTable, err := missing.CreateTable("memberships")
	if err != nil { t.Fatal(err) }
	missingTable.CompositePrimaryKey([]string{"team_id"})
	missing.BeginDown()
	if err := missing.DropTable("memberships"); err != nil { t.Fatal(err) }
	if _, err := missing.Specification(); err == nil { t.Fatal("single-column composite key accepted") }
}

func TestMigrationBlueprintWritesJSONAndRejectsInvalidDirections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.json")
	up := func(blueprint *MigrationBlueprint) error {
		table, err := blueprint.CreateTable("users")
		if err != nil { return err }
		table.Id()
		table.String("email").Required().Unique()
		table.Timestamps()
		return nil
	}
	down := func(blueprint *MigrationBlueprint) error { return blueprint.DropTable("users") }
	if err := writeMigrationBlueprint(path, up, down); err != nil { t.Fatal(err) }
	contents, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	var spec MigrationBlueprintSpec
	if err := json.Unmarshal(contents, &spec); err != nil { t.Fatal(err) }
	if spec.Table != "users" || spec.Fields != "email:string:required:unique" { t.Fatalf("unexpected JSON: %+v", spec) }
	if err := writeMigrationBlueprint("", up, down); err == nil { t.Fatal("blank path accepted") }
	if err := writeMigrationBlueprint(path, nil, down); err == nil { t.Fatal("nil up accepted") }
	if err := writeMigrationBlueprint(path, up, nil); err == nil { t.Fatal("nil down accepted") }
	if err := writeMigrationBlueprint(path, up, func(b *MigrationBlueprint) error { return b.DropTable("other") }); err == nil { t.Fatal("mismatched down table accepted") }
	stop := errors.New("stop")
	if err := writeMigrationBlueprint(path, func(*MigrationBlueprint) error { return stop }, down); !errors.Is(err, stop) { t.Fatal("up error was not propagated") }
	if err := writeMigrationBlueprint(path, up, func(*MigrationBlueprint) error { return stop }); !errors.Is(err, stop) { t.Fatal("down error was not propagated") }
	if err := writeMigrationBlueprint(filepath.Join(path, "unwritable"), up, down); err == nil { t.Fatal("unwritable destination accepted") }
}

func TestMigrationBlueprintRecordsOrderedAlterMethods(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alter.json")
	up := func(schema *MigrationBlueprint) error {
		table, err := schema.AlterTable("users")
		if err != nil { return err }
		table.String("nickname").Required().Index().DefaultString("guest")
		table.Boolean("active").DefaultBoolean(false)
		table.Integer("age")
		table.BigInteger("count").DefaultInteger(-1)
		table.UnsignedBigInteger("quota")
		table.Float("score")
		table.DateTime("visited_at").DefaultCurrentTimestamp()
		table.Binary("avatar")
		table.RenameColumn("name", "display_name").Index("active").Unique("quota")
		table.IndexColumns("ix_users_status_created", []string{"active", "visited_at"})
		table.UniqueColumns("uq_users_name_age", []string{"display_name", "age"})
		table.DefaultString("nickname", "").DefaultInteger("count", 2).DefaultBoolean("active", true)
		table.DefaultCurrentTimestamp("visited_at").DropDefault("score")
		table.BelongsTo("Team", "teams")
		other, err := schema.AlterTable("old_users")
		if err != nil { return err }
		other.RenameTo("archived_users").Boolean("archived")
		return nil
	}
	down := func(schema *MigrationBlueprint) error {
		table, err := schema.AlterTable("archived_users")
		if err != nil { return err }
		table.DropColumn("archived").RenameTo("old_users")
		users, err := schema.AlterTable("users")
		if err != nil { return err }
		users.DropBelongsTo("Team").DropNamedIndex("uq_users_name_age").DropNamedIndex("ix_users_status_created").DropUnique("quota").DropIndex("active")
		users.DropDefault("visited_at").DropDefault("active").DropDefault("count").DropDefault("nickname")
		users.RenameColumn("display_name", "name")
		users.DropIndex("nickname").DropColumn("nickname")
		return nil
	}
	if err := writeMigrationBlueprint(path, up, down); err != nil { t.Fatal(err) }
	contents, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	var spec MigrationBlueprintSpec
	if err := json.Unmarshal(contents, &spec); err != nil { t.Fatal(err) }
	if spec.Table != "" || !strings.HasPrefix(spec.UpSteps, "add_column|users|nickname:string:required:index:default_string=guest") || !strings.HasPrefix(spec.DownSteps, "drop_column|archived_users|archived") {
		t.Fatalf("unexpected alter specification: %+v", spec)
	}
	for _, want := range []string{"add_reference|users|Team|teams", "rename_table|old_users|archived_users", "add_column|archived_users|archived:bool", "add_column|users|avatar:bytes", "add_named_index|users|ix_users_status_created|active,visited_at", "add_named_unique|users|uq_users_name_age|display_name,age", "set_default_string|users|nickname|", "set_default_integer|users|count|2", "set_default_boolean|users|active|true", "set_default_current_timestamp|users|visited_at|"} {
		if !strings.Contains(spec.UpSteps, want) { t.Errorf("missing %q in up steps", want) }
	}
	for _, want := range []string{"drop_named_index|users|uq_users_name_age", "drop_named_index|users|ix_users_status_created"} {
		if !strings.Contains(spec.DownSteps, want) { t.Errorf("missing %q in down steps", want) }
	}
	if _, err := NewMigrationBlueprint().AlterTable(""); err == nil { t.Fatal("empty table accepted") }
	if err := writeMigrationBlueprint(path, up, func(*MigrationBlueprint) error { return nil }); err == nil { t.Fatal("missing down operations accepted") }
	if err := writeMigrationBlueprint(path, func(schema *MigrationBlueprint) error {
		table, err := schema.CreateTable("users")
		if err != nil { return err }
		table.Id().Timestamps()
		alter, err := schema.AlterTable("users")
		if err != nil { return err }
		alter.String("nickname")
		return nil
	}, func(schema *MigrationBlueprint) error { return schema.DropTable("users") }); err == nil { t.Fatal("mixed create and alter accepted") }
}

func TestMissingMigrationCallbackDoesNotRunOrReplaceExistingOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.json")
	original := []byte("existing-reviewed-artifact")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	callback := func(*MigrationBlueprint) error { calls++; return nil }
	for _, missingUp := range []bool{true, false} {
		up, down := callback, callback
		if missingUp {
			up = nil
		} else {
			down = nil
		}
		if err := writeMigrationBlueprint(path, up, down); err == nil {
			t.Fatal("missing migration callback accepted")
		}
		contents, err := os.ReadFile(path)
		if err != nil || string(contents) != string(original) || calls != 0 {
			t.Fatal("invalid migration changed artifact or ran callback", err, calls)
		}
	}
	fresh := filepath.Join(t.TempDir(), "absent.json")
	if err := writeMigrationBlueprint(fresh, callback, nil); err == nil {
		t.Fatal("missing down callback accepted")
	}
	if _, err := os.Stat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid migration created output", err)
	}
}
