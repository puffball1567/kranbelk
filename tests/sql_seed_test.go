package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestSQLSeedsValidationAndTransaction(t *testing.T) {
	name, state := registerSQLProbe()
	database, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	pass := func(context.Context, *sql.Tx) error { return nil }
	valid := []SQLSeed{{Name: "first", Run: pass}}
	if err := runSQLSeeds(nil, context.Background(), valid); err == nil {
		t.Fatal("nil database accepted")
	}
	if err := runSQLSeeds(database, context.Background(), nil); err == nil {
		t.Fatal("empty seed list accepted")
	}
	for _, seeds := range [][]SQLSeed{
		{{Name: "../escape", Run: pass}},
		{{Name: "first"}},
		{{Name: "first", Run: pass}, {Name: "first", Run: pass}},
	} {
		if err := runSQLSeeds(database, context.Background(), seeds); err == nil {
			t.Fatalf("invalid seeds accepted: %+v", seeds)
		}
	}
	if state.begin != 0 {
		t.Fatal("invalid seeds began a transaction")
	}
	if err := runSQLSeeds(database, nil, valid); err == nil {
		t.Fatal("nil context accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runSQLSeeds(database, ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled context accepted", err)
	}
	if state.begin != 0 {
		t.Fatal("invalid context began a transaction")
	}

	var order []string
	seeds := []SQLSeed{
		{Name: "first", Run: func(ctx context.Context, tx *sql.Tx) error {
			order = append(order, "first")
			_, err := tx.ExecContext(ctx, "SEED FIRST")
			return err
		}},
		{Name: "second", Run: func(ctx context.Context, tx *sql.Tx) error {
			order = append(order, "second")
			_, err := tx.ExecContext(ctx, "SEED SECOND")
			return err
		}},
	}
	if err := runSQLSeeds(database, context.Background(), seeds); err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "first,second" || state.commit != 1 || state.rollback != 0 ||
		strings.Join(state.queries, ",") != "SEED FIRST,SEED SECOND" {
		t.Fatal("seeds were not executed in order and committed once", order, state)
	}

	failure := errors.New("fixture rejected")
	seeds = append(seeds, SQLSeed{Name: "broken", Run: func(context.Context, *sql.Tx) error { return failure }})
	if err := runSQLSeeds(database, context.Background(), seeds); !errors.Is(err, failure) || !strings.Contains(err.Error(), "broken") {
		t.Fatal("seed failure was not identified", err)
	}
	if state.commit != 1 || state.rollback != 1 {
		t.Fatal("failed seed did not roll back", state)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := runSQLSeeds(database, context.Background(), valid); err == nil {
		t.Fatal("closed database accepted")
	}
}

func TestSQLSeedsForEnvironmentSelectsOnlyExplicitMatches(t *testing.T) {
	name, state := registerSQLProbe()
	database, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	seed := func(query string) func(context.Context, *sql.Tx) error {
		return func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		}
	}
	seeds := []SQLSeed{
		{Name: "common", Run: seed("COMMON"), Environments: []string{"test", "production"}},
		{Name: "example", Run: seed("EXAMPLE"), Environments: []string{"test"}},
	}
	if err := runSQLSeedsForEnvironment(nil, context.Background(), "test", seeds); err == nil {
		t.Fatal("nil database accepted")
	}
	if err := runSQLSeedsForEnvironment(database, context.Background(), "production", seeds); err != nil {
		t.Fatal(err)
	}
	if strings.Join(state.queries, ",") != "COMMON" || state.commit != 1 {
		t.Fatal("development-only seed reached production", state)
	}
	if err := runSQLSeedsForEnvironment(database, context.Background(), "test", seeds); err != nil {
		t.Fatal(err)
	}
	if strings.Join(state.queries, ",") != "COMMON,COMMON,EXAMPLE" || state.commit != 2 {
		t.Fatal("test seeds did not run in order as one batch", state)
	}

	invalid := []struct {
		name        string
		environment string
		seeds       []SQLSeed
	}{
		{"empty environment", "", seeds},
		{"invalid environment", "../production", seeds},
		{"no match", "staging", seeds},
		{"untagged seed", "test", []SQLSeed{{Name: "untagged", Run: seed("BAD")}}},
		{"invalid tag", "test", []SQLSeed{{Name: "bad", Run: seed("BAD"), Environments: []string{"test", "../production"}}}},
		{"duplicate tag", "test", []SQLSeed{{Name: "bad", Run: seed("BAD"), Environments: []string{"test", "test"}}}},
		{"invalid inactive seed", "production", append(seeds, SQLSeed{Name: "broken", Environments: []string{"test"}})},
	}
	for _, test := range invalid {
		t.Run(test.name, func(t *testing.T) {
			if err := runSQLSeedsForEnvironment(database, context.Background(), test.environment, test.seeds); err == nil {
				t.Fatal("invalid seed configuration accepted")
			}
		})
	}
	if state.begin != 2 {
		t.Fatal("invalid seed configuration began a transaction", state)
	}
}

func TestSQLSeedsValidateLaterAndInactiveCallbacksBeforeStartingBatch(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls := 0
	first := SQLSeed{Name: "first", Environments: []string{"production"}, Run: func(context.Context, *sql.Tx) error { calls++; return nil }}
	seeds := []SQLSeed{first, {Name: "last", Environments: []string{"test"}}}
	if err := runSQLSeeds(db, context.Background(), seeds); err == nil || err.Error() != "SQL seed last has no callback" {
		t.Fatal("later missing callback accepted", err)
	}
	if err := runSQLSeedsForEnvironment(db, context.Background(), "production", seeds); err == nil || err.Error() != "SQL seed last has no callback" {
		t.Fatal("inactive missing callback bypassed validation", err)
	}
	if state.begin != 0 || calls != 0 {
		t.Fatal("invalid batch partially ran", state, calls)
	}
}
