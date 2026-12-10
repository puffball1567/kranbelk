package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func probeTestMigration(name, query string) SQLTestMigration {
	return SQLTestMigration{Name: name, Up: func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}}
}

func TestSQLiteTestDatabaseCreatesAppliesAndCleansUp(t *testing.T) {
	name, state := registerSQLProbe()
	ctx := context.WithValue(context.Background(), "migration", "seen")
	migrations := []SQLTestMigration{
		probeTestMigration("create_notes", "CREATE notes"),
		{Name: "create_index", Up: func(seen context.Context, tx *sql.Tx) error {
			if seen.Value("migration") != "seen" {
				t.Fatal("migration context lost")
			}
			_, err := tx.ExecContext(seen, "CREATE index")
			return err
		}},
	}
	fixture, err := createSQLiteTestDatabase(ctx, name, migrations)
	if err != nil {
		t.Fatal(err)
	}
	path := fixture.Source()
	if state.source != path || filepath.Base(path) != "test.db" || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), "kranbelk-sql-test-") {
		t.Fatal("unexpected test source", path, state.source)
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Fatal("test directory absent", err)
	}
	if state.begin != 1 || state.commit != 1 || state.rollback != 0 || !reflect.DeepEqual(state.queries, []string{"CREATE notes", "CREATE index"}) {
		t.Fatal("test migrations not committed in order", state)
	}
	if _, err := fixture.Database(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Close(); err != nil {
		t.Fatal("close not idempotent", err)
	}
	if state.close != 1 {
		t.Fatal("pool not closed", state.close)
	}
	if _, err := fixture.Database(); err == nil {
		t.Fatal("closed test pool accessible")
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("test directory retained", err)
	}
}

func TestSQLiteTestDatabaseRejectsBadMigrationsBeforeOpening(t *testing.T) {
	name, state := registerSQLProbe()
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	valid := probeTestMigration("create_notes", "CREATE notes")
	cases := []struct {
		ctx        context.Context
		migrations []SQLTestMigration
	}{
		{nil, []SQLTestMigration{valid}},
		{canceled, []SQLTestMigration{valid}},
		{ctx, nil},
		{ctx, []SQLTestMigration{{Name: "invalid name", Up: valid.Up}}},
		{ctx, []SQLTestMigration{{Name: "create_notes"}}},
		{ctx, []SQLTestMigration{valid, valid}},
	}
	for _, test := range cases {
		if fixture, err := createSQLiteTestDatabase(test.ctx, name, test.migrations); err == nil {
			fixture.Close()
			t.Fatal("invalid test migration accepted", test.migrations)
		}
	}
	if state.ping != 0 {
		t.Fatal("invalid setup opened a connection", state.ping)
	}
}

func TestSQLiteTestDatabaseFailureClosesPoolAndRemovesDirectory(t *testing.T) {
	name, state := registerSQLProbe()
	applyFailure := errors.New("migration failed")
	_, err := createSQLiteTestDatabase(context.Background(), name, []SQLTestMigration{
		probeTestMigration("first", "CREATE notes"),
		{Name: "second", Up: func(context.Context, *sql.Tx) error { return applyFailure }},
	})
	if !errors.Is(err, applyFailure) || !strings.Contains(err.Error(), "second") {
		t.Fatal("migration failure lost", err)
	}
	if state.begin != 1 || state.commit != 0 || state.rollback != 1 || state.close != 1 {
		t.Fatal("failed migration leaked transaction or pool", state)
	}
	if _, err := os.Stat(filepath.Dir(state.source)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed migration retained temp directory", err)
	}

	missing := "missing-kranbelk-sql-test-driver"
	if _, err := createSQLiteTestDatabase(context.Background(), missing, []SQLTestMigration{probeTestMigration("first", "CREATE notes")}); err == nil {
		t.Fatal("missing driver accepted")
	}
	state.pingError = errors.New("ping failed")
	_, err = createSQLiteTestDatabase(context.Background(), name, []SQLTestMigration{probeTestMigration("first", "CREATE notes")})
	if !errors.Is(err, state.pingError) {
		t.Fatal("ping failure lost", err)
	}
	if _, err := os.Stat(filepath.Dir(state.source)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed startup retained temp directory", err)
	}
}

func TestSQLiteTestDatabaseMigrationPanicCleansUp(t *testing.T) {
	name, state := registerSQLProbe()
	sentinel := errors.New("migration panicked")
	func() {
		defer func() {
			if recovered := recover(); recovered != sentinel {
				t.Fatalf("migration panic was not propagated: %v", recovered)
			}
		}()
		_, _ = createSQLiteTestDatabase(context.Background(), name, []SQLTestMigration{{
			Name: "panic", Up: func(context.Context, *sql.Tx) error { panic(sentinel) },
		}})
	}()
	if state.rollback != 1 || state.close != 1 {
		t.Fatal("panic left transaction or pool open", state)
	}
	if _, err := os.Stat(filepath.Dir(state.source)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("panic retained test directory", err)
	}
}

func TestSQLiteTestDatabaseValidatesLaterMigrationBeforeOpening(t *testing.T) {
	name, state := registerSQLProbe()
	calls := 0
	migrations := []SQLTestMigration{
		{Name: "first", Up: func(context.Context, *sql.Tx) error { calls++; return nil }},
		{Name: "last"},
	}
	fixture, err := createSQLiteTestDatabase(context.Background(), name, migrations)
	if err == nil || fixture != nil || err.Error() != "SQL test migration last has no callback" {
		t.Fatal("later missing migration callback accepted", err)
	}
	if state.ping != 0 || state.begin != 0 || calls != 0 {
		t.Fatal("invalid migrations opened or partly applied", state, calls)
	}
}
