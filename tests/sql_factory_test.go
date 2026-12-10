package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

type factoryRecord struct {
	ID    int
	Title string
}

func recordFactory() SQLFactory[factoryRecord] {
	return SQLFactory[factoryRecord]{
		Make: func(index int) (factoryRecord, error) {
			return factoryRecord{ID: index + 1, Title: fmt.Sprintf("note-%d", index+1)}, nil
		},
		Persist: func(ctx context.Context, tx *sql.Tx, value factoryRecord) error {
			_, err := tx.ExecContext(ctx, "INSERT fixture", value.ID, value.Title)
			return err
		},
	}
}

func TestSQLFactoryGeneratesRowsInsideRollbackOnlyTransaction(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.WithValue(context.Background(), "fixture", "request")
	want := []factoryRecord{{ID: 1, Title: "note-1"}, {ID: 2, Title: "note-2"}, {ID: 3, Title: "note-3"}}
	err = withSQLTestFactory(db, ctx, nil, 3, recordFactory(), func(seen context.Context, tx *sql.Tx, values []factoryRecord) error {
		if seen.Value("fixture") != "request" || !reflect.DeepEqual(values, want) {
			t.Fatal("generated rows or context changed", values)
		}
		if state.commit != 0 || state.exec != 3 {
			t.Fatal("fixture escaped transaction", state)
		}
		_, err := tx.ExecContext(seen, "SELECT fixture")
		return err
	})
	if err != nil || state.commit != 0 || state.rollback != 1 || state.exec != 4 {
		t.Fatal("rollback-only fixture failed", err, state)
	}
	if !reflect.DeepEqual(state.queries[:3], []string{"INSERT fixture", "INSERT fixture", "INSERT fixture"}) {
		t.Fatal("fixture insert order changed", state.queries)
	}
	if err := withSQLTestFactory(db, ctx, nil, 0, recordFactory(), func(_ context.Context, _ *sql.Tx, values []factoryRecord) error {
		if len(values) != 0 {
			t.Fatal("zero-count factory created rows")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if state.rollback != 2 || state.commit != 0 {
		t.Fatal("zero-count scope committed", state)
	}
}

func TestSQLFactoryFailureAndValidation(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	valid := recordFactory()
	inspect := func(context.Context, *sql.Tx, []factoryRecord) error { return nil }
	if err := withSQLTestFactory[factoryRecord](nil, ctx, nil, 1, valid, inspect); err == nil {
		t.Fatal("nil database accepted")
	}
	if err := withSQLTestFactory[factoryRecord](db, ctx, nil, 1, valid, nil); err == nil {
		t.Fatal("nil inspect callback accepted")
	}
	for _, count := range []int{-1, 10001} {
		if err := withSQLTestFactory(db, ctx, nil, count, valid, inspect); err == nil {
			t.Fatal("invalid count accepted", count)
		}
	}
	if err := withSQLTestFactory(db, ctx, nil, 1, SQLFactory[factoryRecord]{}, inspect); err == nil {
		t.Fatal("missing callbacks accepted")
	}
	if state.begin != 0 {
		t.Fatal("invalid configuration began transaction")
	}
	if err := withSQLTestFactory(db, nil, nil, 1, valid, inspect); err == nil {
		t.Fatal("nil context accepted")
	}
	if state.begin != 0 {
		t.Fatal("nil context began transaction")
	}
	makeError := errors.New("make failed")
	factory := valid
	factory.Make = func(index int) (factoryRecord, error) {
		if index == 1 {
			return factoryRecord{}, makeError
		}
		return valid.Make(index)
	}
	err = withSQLTestFactory(db, ctx, nil, 3, factory, func(context.Context, *sql.Tx, []factoryRecord) error {
		t.Fatal("inspect after make failure")
		return nil
	})
	if !errors.Is(err, makeError) || state.commit != 0 || state.rollback != 1 || state.exec != 1 {
		t.Fatal("make failure did not roll back", err, state)
	}
	persistError := errors.New("persist failed")
	factory = valid
	factory.Persist = func(ctx context.Context, tx *sql.Tx, value factoryRecord) error {
		if value.ID == 2 {
			return persistError
		}
		return valid.Persist(ctx, tx, value)
	}
	err = withSQLTestFactory(db, ctx, nil, 3, factory, inspect)
	if !errors.Is(err, persistError) || state.commit != 0 || state.rollback != 2 || state.exec != 2 {
		t.Fatal("persist failure did not roll back", err, state)
	}
	inspectError := errors.New("assertion failed")
	err = withSQLTestFactory(db, ctx, nil, 1, valid, func(context.Context, *sql.Tx, []factoryRecord) error { return inspectError })
	if !errors.Is(err, inspectError) || state.commit != 0 || state.rollback != 3 {
		t.Fatal("inspect failure did not roll back", err, state)
	}
}

func TestSQLFactoryNilValuesCancellationAndCallerOwnedCommit(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := insertSQLFactory[factoryRecord](ctx, nil, 1, recordFactory()); err == nil {
		t.Fatal("nil transaction accepted")
	}
	if _, err := insertSQLFactory[factoryRecord](nil, nil, 1, recordFactory()); err == nil {
		t.Fatal("nil context accepted")
	}
	pointerFactory := SQLFactory[*factoryRecord]{
		Make:    func(int) (*factoryRecord, error) { return nil, nil },
		Persist: func(context.Context, *sql.Tx, *factoryRecord) error { t.Fatal("nil value persisted"); return nil },
	}
	if err := withSQLTestFactory(db, ctx, nil, 1, pointerFactory, func(context.Context, *sql.Tx, []*factoryRecord) error { t.Fatal("nil value inspected"); return nil }); err == nil {
		t.Fatal("nil factory value accepted")
	}
	if state.commit != 0 || state.rollback != 1 {
		t.Fatal("nil value committed", state)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := withSQLTestFactory(db, canceled, nil, 1, recordFactory(), func(context.Context, *sql.Tx, []factoryRecord) error { t.Fatal("canceled scope inspected"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	if state.begin != 1 {
		t.Fatal("pre-canceled scope began transaction")
	}
	active, stop := context.WithCancel(ctx)
	factory := recordFactory()
	factory.Make = func(index int) (factoryRecord, error) {
		if index == 0 {
			stop()
		}
		return factoryRecord{ID: index + 1}, nil
	}
	factory.Persist = func(context.Context, *sql.Tx, factoryRecord) error {
		t.Fatal("persist ran after cancellation")
		return nil
	}
	if err := withSQLTestFactory(db, active, nil, 2, factory, func(context.Context, *sql.Tx, []factoryRecord) error { t.Fatal("canceled scope inspected"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal("mid-batch cancellation lost", err)
	}
	if state.commit != 0 {
		t.Fatal("canceled factory committed")
	}
	between, cancelBetween := context.WithCancel(ctx)
	factory = recordFactory()
	factory.Persist = func(_ context.Context, _ *sql.Tx, value factoryRecord) error {
		if value.ID == 1 {
			cancelBetween()
		}
		return nil
	}
	if err := withSQLTestFactory(db, between, nil, 2, factory, func(context.Context, *sql.Tx, []factoryRecord) error {
		t.Fatal("canceled batch inspected")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatal("between-row cancellation lost", err)
	}
	last, cancelLast := context.WithCancel(ctx)
	factory = recordFactory()
	factory.Persist = func(context.Context, *sql.Tx, factoryRecord) error { cancelLast(); return nil }
	if err := withSQLTestFactory(db, last, nil, 1, factory, func(context.Context, *sql.Tx, []factoryRecord) error {
		t.Fatal("canceled final row inspected")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatal("post-batch cancellation lost", err)
	}
	if err := db.WithTransaction(ctx, nil, func(tx *sql.Tx) error {
		rows, err := insertSQLFactory(ctx, tx, 2, recordFactory())
		if err != nil || len(rows) != 2 {
			t.Fatal("caller-owned factory failed", rows, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if state.commit != 1 {
		t.Fatal("caller-owned transaction did not commit")
	}
}

func TestSQLFactoryMissingCallbacksDoNotGenerateOrBeginEvenForZeroRows(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls := 0
	for _, missing := range []string{"make", "persist"} {
		factory := SQLFactory[factoryRecord]{
			Make:    func(int) (factoryRecord, error) { calls++; return factoryRecord{}, nil },
			Persist: func(context.Context, *sql.Tx, factoryRecord) error { calls++; return nil },
		}
		if missing == "make" {
			factory.Make = nil
		} else {
			factory.Persist = nil
		}
		for _, count := range []int{0, 1} {
			if _, err := insertSQLFactory(context.Background(), nil, count, factory); err == nil || err.Error() != "SQL factory requires make and persist callbacks" {
				t.Fatal("direct insert did not reject configuration first", missing, count, err)
			}
			if err := withSQLTestFactory(db, context.Background(), nil, count, factory, func(context.Context, *sql.Tx, []factoryRecord) error { calls++; return nil }); err == nil || err.Error() != "SQL factory requires make and persist callbacks" {
				t.Fatal("test scope did not reject missing callback", missing, count, err)
			}
		}
	}
	if state.begin != 0 || state.exec != 0 || calls != 0 {
		t.Fatal("invalid factory began work", state, calls)
	}
}
