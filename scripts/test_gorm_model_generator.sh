#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}

cli_binary=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli_binary" "$project_dir/cmd/kranbelk/main.km"
fi
mkdir -p "$test_dir/library"
cp "$project_dir/LICENSE" "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$test_dir/library/"
"$cli_binary" new "$test_dir/app" --module example.com/gorm-model-check --preset api
mkdir -p "$test_dir/app/adapter" "$test_dir/app/orm-models"
# These fixture modules contain this project's generated test code.
cp "$project_dir/LICENSE" "$test_dir/app/adapter/"
cp "$project_dir/LICENSE" "$test_dir/app/orm-models/"
cp "$project_dir/adapters/gorm/adapter.go" "$project_dir/adapters/gorm/execution.go" "$project_dir/adapters/gorm/connection.go" "$project_dir/adapters/gorm/go.mod" "$project_dir/adapters/gorm/go.sum" "$test_dir/app/adapter/"
cat >> "$test_dir/app/kinmokusei.toml" <<'EOF'

[replace]
"github.com/puffball1567/kranbelk" = "../library"

[go.dependencies]
"github.com/puffball1567/kranbelk/adapters/gorm" = "v0.1.0"
"gorm.io/gorm" = "v1.31.2"
"github.com/jackc/pgx/v5" = "v5.11.0"
"github.com/go-sql-driver/mysql" = "v1.10.1"

[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
EOF
cd "$test_dir/app"
if "$cli_binary" make model Plain --fields 'name:string'; then
  printf 'plain model unexpectedly accepted GORM fields\n' >&2
  exit 1
fi
"$cli_binary" make model Team --orm gorm --fields 'Name:string:required' --has-many 'Users:User:TeamID'
"$cli_binary" make model User --orm gorm --fields 'Name:string:required,Email:string:unique,Active:bool' --belongs-to Team
"$cli_binary" make model Admin/Department --orm gorm --has-many 'Accounts:Account:DepartmentID'
"$cli_binary" make model Admin/Account --orm gorm --fields 'Title:string:index' --belongs-to Department
if [ -n "${KRANBELK_SQL_BACKEND:-}" ]; then
  : "${KRANBELK_SQL_DSN:?set KRANBELK_SQL_DSN to a disposable test database}"
  cat >> orm-models/user.go <<'EOF'

func (User) TableName() string { return "kranbelk_generated_users" }
EOF
  cat >> orm-models/team.go <<'EOF'

func (Team) TableName() string { return "kranbelk_generated_teams" }
EOF
fi
cat > tests/generated_model.km <<'EOF'
import go models from "example.com/gorm-model-check/orm-models";
import go adapter from "github.com/puffball1567/kranbelk/adapters/gorm";
import go gorm from "gorm.io/gorm";
import go contextpkg from "context";
import { UserRepository, UserRepositoryKey, provideUserRepository } from "../app/repositories/user_repository";
import { TeamRepository } from "../app/repositories/team_repository";
import { AccountRepository } from "../app/repositories/admin/account_repository";
import { ServiceKey } from "kranbelk";

function persist(db: *gorm.DB): Result<void> {
  let user = models.User {};
  adapter.CreateModel<models.User>(db, &user)?;
  return ok();
}

function repositorySmoke(db: *gorm.DB, context: contextpkg.Context): Result<void> {
  const ormKey = ServiceKey<*gorm.DB> { name: "database.orm" };
  const provider = provideUserRepository(ormKey);
  const users = new UserRepository(db);
  const teams = new TeamRepository(db);
  const accounts = new AccountRepository(db);
  const created = users.create(context, models.User {})?;
  const loaded = users.findByID(context, created.ID)?;
  const loadedWithTeam = users.findByIDWith(context, created.ID, ["Team"])?;
  const saved = users.save(context, loaded)?;
  const page = users.page(context, 10, 0)?;
  const pageWithTeam = users.pageWith(context, 10, 0, ["Team"])?;
  users.deleteByID(context, created.ID)?;
  const adminPage = accounts.page(context, 10, 0)?;
  const teamPage = teams.pageWith(context, 10, 0, ["Users"])?;
  return ok();
}

function main(): void {
  let user = models.User {};
  user.ID = 1;
}
EOF
"$keika_command" deps lock
"$keika_command" check tests/generated_model.km
"$keika_command" build -o "$test_dir/generated-model" tests/generated_model.km
"$test_dir/generated-model"
if [ -n "${KRANBELK_SQL_BACKEND:-}" ]; then
  cat > tests/generated_repository_integration.km <<'EOF'
import { Container, ServiceKey, ServiceProvider, ServiceResolver, createApplication, createKernel, openSQLDatabase } from "kranbelk";
import { UserRepository, UserRepositoryKey, provideUserRepository } from "../app/repositories/user_repository";
import { TeamRepository } from "../app/repositories/team_repository";
import go adapter from "github.com/puffball1567/kranbelk/adapters/gorm";
import go contextpkg from "context";
import go sql from "database/sql";
import go errors from "errors";
import go fmt from "fmt";
import go mysqldriver from "github.com/go-sql-driver/mysql";
import go pgxstdlib from "github.com/jackc/pgx/v5/stdlib";
import go models from "example.com/gorm-model-check/orm-models";
import go gorm from "gorm.io/gorm";
import go os from "os";
import go time from "time";

function main(): void {
  const [runError] = run();
  if (runError != nil) { fmt.Fprintln(os.Stderr, runError.Error()); os.Exit(1); }
}

function createTransactional(database: *gorm.DB, context: contextpkg.Context, teamID: uint64): Result<void> {
  const repository = new UserRepository(database);
  const created = repository.create(context, models.User { Name: "Rolled back", Email: "rollback@example.test", TeamID: teamID })?;
  return ok();
}

function run(): Result<void> {
  const backend = os.Getenv("KRANBELK_SQL_BACKEND");
  let driver = "kranbelk-generated-postgres";
  if (backend == "postgres") {
    sql.Register(driver, pgxstdlib.GetDefaultDriver());
  } else if (backend == "mariadb" || backend == "mysql") {
    driver = "kranbelk-generated-mysql";
    sql.Register(driver, mysqldriver.MySQLDriver {});
  } else { return fail(errors.New("unsupported repository test backend")); }
  const context = contextpkg.Background();
  const database = openSQLDatabase(context, driver, os.Getenv("KRANBELK_SQL_DSN"))?;
  const pool = database.native()?;
  const [orm, openError] = adapter.Open(pool, backend);
  if (openError != nil) { return fail(openError); }
  let model = models.User {};
  let teamModel = models.Team {};
  adapter.AutoMigrateModel<models.Team>(orm.WithContext(context), &teamModel)?;
  adapter.AutoMigrateModel<models.User>(orm.WithContext(context), &model)?;
  const ormKey = ServiceKey<*gorm.DB> { name: "database.orm" };
  const kernel = createKernel(createApplication());
  kernel.add(ServiceProvider {
    name: "orm",
    register: (container: Container): Result<void> => {
      return container.singleton<*gorm.DB>(ormKey, nil, (services: ServiceResolver): Result<*gorm.DB> => { return ok(orm); });
    },
    boot: null,
    shutdown: null,
  })?;
  kernel.add(provideUserRepository(ormKey))?;
  const started = kernel.start(context, 5 * time.Second)?;
  const resolver = kernel.services().resolver()?;
  const repository = resolver.get(UserRepositoryKey)?;
  const teams = new TeamRepository(orm);
  let team = models.Team { Name: "Core" };
  const teamCreate = orm.WithContext(context).Create(&team);
  if (teamCreate.Error != nil) { return fail(teamCreate.Error); }
  const created = repository.create(context, models.User { Name: "Alice", Email: "alice@example.test", Active: true, TeamID: team.ID })?;
  if (created.ID == 0) { return fail(errors.New("generated repository did not assign a key")); }
  let loaded = repository.findByID(context, created.ID)?;
  if (loaded.ID != created.ID || loaded.Name != "Alice" || loaded.Email != "alice@example.test" || !loaded.Active || loaded.TeamID != team.ID) { return fail(errors.New("generated repository loaded a different model")); }
  const associated = repository.findByIDWith(context, created.ID, ["Team"])?;
  if (associated.Team.ID != team.ID || associated.Team.Name != "Core") { return fail(errors.New("generated repository did not preload belongs-to relation")); }
  const associatedPage = repository.pageWith(context, 10, 0, ["Team"])?;
  if (len(associatedPage) != 1 || associatedPage[0].Team.ID != team.ID) { return fail(errors.New("generated repository did not preload a page")); }
  const teamPage = teams.pageWith(context, 10, 0, ["Users"])?;
  if (len(teamPage) != 1 || len(teamPage[0].Users) != 1 || teamPage[0].Users[0].ID != created.ID) { return fail(errors.New("generated repository did not preload has-many relation")); }
  const [_, invalidAssociation] = repository.findByIDWith(context, created.ID, ["Users"]);
  if (invalidAssociation == nil) { return fail(errors.New("repository accepted an undeclared association")); }
  let loadedWithTeam = models.User {};
  const preloadTeam = orm.WithContext(context).Preload("Team").First(&loadedWithTeam, created.ID);
  if (preloadTeam.Error != nil || loadedWithTeam.Team.ID != team.ID) { return fail(errors.New("generated belongs-to relation did not load")); }
  let loadedWithUsers = models.Team {};
  const preloadUsers = orm.WithContext(context).Preload("Users").First(&loadedWithUsers, team.ID);
  if (preloadUsers.Error != nil || len(loadedWithUsers.Users) != 1 || loadedWithUsers.Users[0].ID != created.ID) { return fail(errors.New("generated has-many relation did not load")); }
  loaded.Name = "Updated";
  loaded.Active = false;
  const saved = repository.save(context, loaded)?;
  const afterSave = repository.findByID(context, created.ID)?;
  if (saved.ID != created.ID || afterSave.Name != "Updated" || afterSave.Active) { return fail(errors.New("generated repository save did not persist fields")); }
  const [_, duplicateError] = repository.create(context, models.User { Name: "Duplicate", Email: "alice@example.test", TeamID: team.ID });
  if (duplicateError == nil) { return fail(errors.New("generated unique field accepted a duplicate")); }
  const rollbackError = errors.New("rollback requested");
  const failed = orm.WithContext(context).Transaction((transaction: *gorm.DB): error => {
    const [createError] = createTransactional(transaction, context, team.ID);
    if (createError != nil) { return createError; }
    return rollbackError;
  });
  if (!errors.Is(failed, rollbackError)) { return fail(errors.New("generated repository transaction did not roll back")); }
  const page = repository.page(context, 10, 0)?;
  if (len(page) != 1 || page[0].ID != created.ID) { return fail(errors.New("generated repository page was incorrect")); }
  repository.deleteByID(context, created.ID)?;
  const [_, missingError] = repository.findByID(context, created.ID);
  if (!errors.Is(missingError, gorm.ErrRecordNotFound)) { return fail(errors.New("deleted model remained readable")); }
  const [deleteError] = repository.deleteByID(context, created.ID);
  if (!errors.Is(deleteError, gorm.ErrRecordNotFound)) { return fail(errors.New("missing delete did not report not found")); }
  adapter.DropModelTable<models.User>(orm.WithContext(context), &model)?;
  adapter.DropModelTable<models.Team>(orm.WithContext(context), &teamModel)?;
  kernel.shutdown(context)?;
  database.close()?;
  fmt.Println("generated repository " + backend + " integration ok");
  return ok();
}
EOF
  "$keika_command" deps lock
  "$keika_command" check tests/generated_repository_integration.km
  "$keika_command" run tests/generated_repository_integration.km
fi
cat > orm-models/user_test.go <<'EOF'
package models

import (
  "sync"
  "testing"
  "gorm.io/gorm/schema"
)

func TestGeneratedModelMapsThroughGORM(t *testing.T) {
  mapped, err := schema.Parse(&User{}, &sync.Map{}, schema.NamingStrategy{})
  if err != nil { t.Fatal(err) }
  if mapped.PrioritizedPrimaryField == nil || mapped.PrioritizedPrimaryField.DBName != "id" {
    t.Fatalf("primary key = %#v", mapped.PrioritizedPrimaryField)
  }
  if mapped.FieldsByName["CreatedAt"] == nil || mapped.FieldsByName["UpdatedAt"] == nil {
    t.Fatal("timestamp fields were not mapped")
  }
  if mapped.FieldsByName["Name"] == nil || mapped.FieldsByName["Email"] == nil || mapped.FieldsByName["Active"] == nil {
    t.Fatal("declared model fields were not mapped")
  }
  if mapped.Relationships.Relations["Team"] == nil { t.Fatal("belongs-to relation was not mapped") }
  teamMapped, err := schema.Parse(&Team{}, &sync.Map{}, schema.NamingStrategy{})
  if err != nil { t.Fatal(err) }
  if teamMapped.Relationships.Relations["Users"] == nil { t.Fatal("has-many relation was not mapped") }
}
EOF
cat > orm-models/admin/relation_test.go <<'EOF'
package admin

import (
  "sync"
  "testing"
  "gorm.io/gorm/schema"
)

func TestNamespacedGeneratedRelations(t *testing.T) {
  account, err := schema.Parse(&Account{}, &sync.Map{}, schema.NamingStrategy{})
  if err != nil { t.Fatal(err) }
  if account.Relationships.Relations["Department"] == nil { t.Fatal("namespaced belongs-to relation was not mapped") }
  department, err := schema.Parse(&Department{}, &sync.Map{}, schema.NamingStrategy{})
  if err != nil { t.Fatal(err) }
  if department.Relationships.Relations["Accounts"] == nil { t.Fatal("namespaced has-many relation was not mapped") }
}
EOF
cd orm-models
go mod edit -require=gorm.io/gorm@v1.31.2
go mod edit -require=golang.org/x/text@v0.29.0
go test -mod=mod ./...
printf 'GORM model generation integration ok\n'
