package kranbelk

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func openBatchDatabase(t *testing.T, source string) *SQLDatabase {
	t.Helper()
	db, err := openSQLDatabase(context.Background(), "sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	pool, _ := db.Native()
	pool.SetMaxOpenConns(1)
	return db
}

func execBatchSQL(t *testing.T, db *SQLDatabase, statement string, args ...any) {
	t.Helper()
	pool, err := db.Native()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}

func batchDatabase(t *testing.T) (*SQLDatabase, string) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "batch.db") + "?_pragma=busy_timeout(5000)"
	db := openBatchDatabase(t, source)
	for _, statement := range sqliteBatchSchema() {
		execBatchSQL(t, db, statement)
	}
	execBatchSQL(t, db, "CREATE TABLE batch_items (id INTEGER NOT NULL PRIMARY KEY, processed INTEGER NOT NULL DEFAULT 0)")
	execBatchSQL(t, db, "INSERT INTO batch_items(id) VALUES (1),(3),(4),(9),(12),(15)")
	return db, source
}

func applySQLiteBatchChunk(ctx context.Context, tx *sql.Tx, after int64, limit int) (SQLiteBatchChunk, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM batch_items WHERE id > ? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return SQLiteBatchChunk{}, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return SQLiteBatchChunk{}, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return SQLiteBatchChunk{}, err
	}
	var chunk SQLiteBatchChunk
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE batch_items SET processed = processed + 1 WHERE id=?", id); err != nil {
			return SQLiteBatchChunk{}, err
		}
		chunk.LastID = id
		chunk.Processed++
	}
	return chunk, nil
}

func assertBatchItems(t *testing.T, db *SQLDatabase, want int) {
	t.Helper()
	pool, err := db.Native()
	if err != nil {
		t.Fatal(err)
	}
	var updated, repeated int
	if err := pool.QueryRow("SELECT COUNT(*) FILTER (WHERE processed=1), COUNT(*) FILTER (WHERE processed>1) FROM batch_items").Scan(&updated, &repeated); err != nil {
		t.Fatal(err)
	}
	if updated != want || repeated != 0 {
		t.Fatalf("updated %d, updated more than once %d, want %d single updates", updated, repeated, want)
	}
}

func TestSQLiteBatchResumesAfterProcessExit(t *testing.T) {
	const childDB = "KRANBELK_BATCH_CRASH_TEST_DB"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	options := SQLiteBatchOptions{RunKey: "report.run", ChunkSize: 2, MaxChunks: 1}
	if source := os.Getenv(childDB); source != "" {
		db := openBatchDatabase(t, source)
		_, err := runSQLiteBatch(ctx, db, options, func(ctx context.Context, tx *sql.Tx, after int64, limit int) (SQLiteBatchChunk, error) {
			chunk, err := applySQLiteBatchChunk(ctx, tx, after, limit)
			if err != nil || after != 3 || chunk.LastID != 9 {
				return SQLiteBatchChunk{}, fmt.Errorf("wrong child step after %d: %+v %v", after, chunk, err)
			}
			fmt.Println("uncommitted")
			<-ctx.Done()
			return SQLiteBatchChunk{}, ctx.Err()
		})
		t.Fatalf("worker exited without interruption: %v", err)
	}
	db, source := batchDatabase(t)
	progress, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk)
	if err != nil || progress != (SQLiteBatchProgress{LastID: 3, CompletedItems: 2}) {
		t.Fatalf("initial progress = %+v %v", progress, err)
	}
	assertBatchItems(t, db, 2)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, executable, "-test.run=^TestSQLiteBatchResumesAfterProcessExit$")
	child.Env = append(os.Environ(), childDB+"="+source)
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || line != "uncommitted\n" {
		t.Fatalf("worker did not reach uncommitted writes: %q %v", line, err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("interrupted worker exited successfully")
	}
	resumed := openBatchDatabase(t, source)
	assertBatchItems(t, resumed, 2)
	options.MaxChunks = 10
	progress, err = runSQLiteBatch(ctx, resumed, options, applySQLiteBatchChunk)
	if err != nil || progress != (SQLiteBatchProgress{LastID: 15, CompletedItems: 6, Done: true}) {
		t.Fatalf("resumed progress = %+v %v", progress, err)
	}
	assertBatchItems(t, resumed, 6)
	saved, err := runSQLiteBatch(ctx, resumed, options, func(context.Context, *sql.Tx, int64, int) (SQLiteBatchChunk, error) {
		return SQLiteBatchChunk{}, errors.New("completed run repeated the callback")
	})
	if err != nil || saved != progress {
		t.Fatalf("completed run returned %+v %v", saved, err)
	}
}

func TestSQLiteBatchSerializesCompetingWorkers(t *testing.T) {
	db, source := batchDatabase(t)
	peer := openBatchDatabase(t, source)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	options := SQLiteBatchOptions{RunKey: "contended", ChunkSize: 2, MaxChunks: 1}
	type outcome struct {
		progress SQLiteBatchProgress
		err      error
	}
	results := make(chan outcome, 2)
	for _, connection := range []*SQLDatabase{db, peer} {
		go func(db *SQLDatabase) {
			progress, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk)
			results <- outcome{progress, err}
		}(connection)
	}
	seen := map[int64]int{}
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		seen[result.progress.CompletedItems]++
	}
	if seen[2] != 1 || seen[4] != 1 {
		t.Fatalf("workers used the same checkpoint: %v", seen)
	}
	assertBatchItems(t, db, 4)
}

func TestSQLiteBatchValidatesAndRollsBack(t *testing.T) {
	db, _ := batchDatabase(t)
	ctx := context.Background()
	options := SQLiteBatchOptions{RunKey: "failed", ChunkSize: 2, MaxChunks: 1}
	if _, err := runSQLiteBatch(ctx, nil, options, applySQLiteBatchChunk); err == nil {
		t.Fatal("accepted nil database")
	}
	for _, bad := range []SQLiteBatchOptions{
		{RunKey: "bad\nkey", ChunkSize: 2, MaxChunks: 1}, {RunKey: "run", ChunkSize: 0, MaxChunks: 1},
		{RunKey: "run", ChunkSize: 10001, MaxChunks: 1}, {RunKey: "run", ChunkSize: 2, MaxChunks: 0},
		{RunKey: "run", ChunkSize: 2, MaxChunks: 1000001},
	} {
		if _, err := runSQLiteBatch(ctx, db, bad, applySQLiteBatchChunk); err == nil {
			t.Fatalf("accepted invalid options %+v", bad)
		}
	}
	cause := errors.New("processing error")
	if _, err := runSQLiteBatch(ctx, db, options, func(ctx context.Context, tx *sql.Tx, after int64, limit int) (SQLiteBatchChunk, error) {
		chunk, err := applySQLiteBatchChunk(ctx, tx, after, limit)
		return chunk, errors.Join(err, cause)
	}); !errors.Is(err, cause) {
		t.Fatalf("processing failure = %v", err)
	}
	for _, chunk := range []SQLiteBatchChunk{{LastID: 3}, {LastID: 0, Processed: 1}, {LastID: 3, Processed: 3}} {
		if _, err := runSQLiteBatch(ctx, db, options, func(ctx context.Context, tx *sql.Tx, after int64, limit int) (SQLiteBatchChunk, error) {
			_, err := applySQLiteBatchChunk(ctx, tx, after, limit)
			return chunk, err
		}); err == nil {
			t.Fatalf("accepted invalid processor result %+v", chunk)
		}
	}
	assertBatchItems(t, db, 0)
	if _, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk); err != nil {
		t.Fatal(err)
	}
	assertBatchItems(t, db, 2)
	execBatchSQL(t, db, "DELETE FROM kranbelk_batch_checkpoints")
	execBatchSQL(t, db, "UPDATE batch_items SET processed=0")
	execBatchSQL(t, db, "CREATE TRIGGER skip_checkpoint BEFORE INSERT ON kranbelk_batch_checkpoints BEGIN SELECT RAISE(IGNORE); END;")
	if _, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing checkpoint row = %v", err)
	}
	execBatchSQL(t, db, "DROP TRIGGER skip_checkpoint")

	for _, action := range []string{"IGNORE", "ABORT, 'checkpoint failure'"} {
		execBatchSQL(t, db, "CREATE TRIGGER fail_checkpoint BEFORE UPDATE ON kranbelk_batch_checkpoints BEGIN SELECT RAISE("+action+"); END;")
		if _, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk); err == nil {
			t.Fatalf("accepted a failed checkpoint update %s", action)
		}
		assertBatchItems(t, db, 0)
		execBatchSQL(t, db, "DROP TRIGGER fail_checkpoint")
	}
	execBatchSQL(t, db, "INSERT INTO kranbelk_batch_checkpoints VALUES (?,1,?,0)", options.RunKey, int64(math.MaxInt64))
	if _, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk); err == nil {
		t.Fatal("checkpoint counter overflowed")
	}
	assertBatchItems(t, db, 0)
	execBatchSQL(t, db, "PRAGMA ignore_check_constraints = ON")
	execBatchSQL(t, db, "UPDATE kranbelk_batch_checkpoints SET last_id=-1 WHERE run_key=?", options.RunKey)
	if _, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk); err == nil {
		t.Fatal("accepted corrupt cursor")
	}
	execBatchSQL(t, db, "DROP TABLE kranbelk_batch_checkpoints")
	if _, err := runSQLiteBatch(ctx, db, options, applySQLiteBatchChunk); err == nil {
		t.Fatal("accepted missing SQLite schema")
	}
}

func TestSQLBatchBackendLockAndIsolation(t *testing.T) {
	if schema, err := sqlBatchSchema("sqlite"); err != nil || len(schema) != 1 || schema[0] != sqliteBatchSchema()[0] {
		t.Fatalf("SQLite migration moved: %v %v", schema, err)
	}
	if schema, err := sqlBatchSchema("postgres"); err != nil || len(schema) != 1 || !strings.Contains(schema[0], `COLLATE "C"`) {
		t.Fatalf("PostgreSQL migration = %v %v", schema, err)
	}
	if _, err := sqlBatchSchema("unknown"); err == nil {
		t.Fatal("generated a checkpoint schema for an unsupported backend")
	}

	ctx := context.Background()
	options := SQLiteBatchOptions{RunKey: "batch", ChunkSize: 1, MaxChunks: 1}
	driverName, state := registerSQLProbe()
	db, err := openSQLDatabase(ctx, driverName, "probe")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := runSQLBatch(ctx, nil, "postgres", options, applySQLiteBatchChunk); err == nil {
		t.Fatal("accepted nil PostgreSQL database")
	}
	if _, err := runSQLBatch(ctx, db, "unknown", options, applySQLiteBatchChunk); err == nil || state.begin != 0 {
		t.Fatalf("unsupported backend began a transaction: %v", err)
	}
	for _, backend := range []string{"postgres", "mysql", "mariadb"} {
		t.Run(backend, func(t *testing.T) {
			schema, err := sqlBatchSchema(backend)
			if err != nil || len(schema) != 1 {
				t.Fatalf("checkpoint schema = %v %v", schema, err)
			}
			plan, err := sqlBatchStatements(backend)
			if err != nil || strings.Contains(plan.Read, "FOR UPDATE") || plan.LockRead != plan.Read+" FOR UPDATE" {
				t.Fatalf("checkpoint is missing a locking read: %+v %v", plan, err)
			}
			if backend != "postgres" && (!strings.Contains(schema[0], "VARBINARY(128)") ||
				!strings.HasSuffix(schema[0], "ENGINE=InnoDB") || !strings.HasSuffix(plan.Reserve, "ON DUPLICATE KEY UPDATE run_key=run_key")) {
				t.Fatalf("unexpected MySQL or MariaDB reservation: %v %s", schema, plan.Reserve)
			}
			driverName, state := registerSQLProbe()
			db, err := openSQLDatabase(ctx, driverName, "probe")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			stop := errors.New("checkpoint row unavailable")
			state.queryError = stop
			if _, err := runSQLBatch(ctx, db, backend, options, applySQLiteBatchChunk); !errors.Is(err, stop) {
				t.Fatalf("checkpoint error = %v", err)
			}
			if state.isolation != driver.IsolationLevel(sql.LevelReadCommitted) || state.rollback != 1 ||
				len(state.queries) != 1 || state.queries[0] != plan.Reserve {
				t.Fatalf("isolation %v, rollbacks %d, statements %v", state.isolation, state.rollback, state.queries)
			}
		})
	}
	sqliteDB, _ := batchDatabase(t)
	progress, err := runSQLBatch(ctx, sqliteDB, "sqlite", options, applySQLiteBatchChunk)
	if err != nil || progress.LastID != 1 || progress.CompletedItems != 1 {
		t.Fatalf("portable SQLite runner returned %+v %v", progress, err)
	}
}

func TestReadSQLBatchProgress(t *testing.T) {
	ctx := context.Background()
	db, source := batchDatabase(t)
	inspect := func(db *SQLDatabase, backend, key string) (SQLBatchRead, error) {
		t.Helper()
		return readSQLBatchProgress(ctx, db, backend, key)
	}
	options := SQLBatchOptions{RunKey: "reports.status", ChunkSize: 2, MaxChunks: 1}
	if _, err := inspect(nil, "sqlite", options.RunKey); err == nil {
		t.Fatal("accepted a missing database")
	}
	for _, test := range []struct{ backend, key string }{{"unknown", options.RunKey}, {"sqlite", "invalid key"}} {
		if _, err := inspect(db, test.backend, test.key); err == nil {
			t.Fatalf("accepted backend %q and key %q", test.backend, test.key)
		}
	}
	if missing, err := inspect(db, "sqlite", options.RunKey); err != nil || missing.Found {
		t.Fatalf("missing run = %+v %v", missing, err)
	}
	pool, _ := db.Native()
	var rows int
	if err := pool.QueryRow("SELECT COUNT(*) FROM kranbelk_batch_checkpoints").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("reading a missing run created a checkpoint: %d %v", rows, err)
	}
	step, err := runSQLBatch(ctx, db, "sqlite", options, applySQLiteBatchChunk)
	if err != nil {
		t.Fatal(err)
	}
	// A progress observer uses a deferred read even when the DSN makes write
	// transactions immediate. It sees the previously committed checkpoint.
	observer := openBatchDatabase(t, source+"&mode=ro&_txlock=immediate")
	transaction, err := pool.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback()
	if _, err := transaction.Exec("UPDATE kranbelk_batch_checkpoints SET last_id=4, completed_items=3 WHERE run_key=?", options.RunKey); err != nil {
		t.Fatal(err)
	}
	bounded, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if got, err := readSQLBatchProgress(bounded, observer, "sqlite", options.RunKey); err != nil || !got.Found || got.Progress != step {
		t.Fatalf("concurrent reader = %+v %v, want %+v", got, err, step)
	}
	if err := transaction.Rollback(); err != nil {
		t.Fatal(err)
	}
	options.MaxChunks = 5
	complete, err := runSQLBatch(ctx, db, "sqlite", options, applySQLiteBatchChunk)
	if err != nil || !complete.Done {
		t.Fatalf("run completion = %+v %v", complete, err)
	}
	if got, err := inspect(observer, "sqlite", options.RunKey); err != nil || !got.Found || got.Progress != complete {
		t.Fatalf("completed progress = %+v %v, want %+v", got, err, complete)
	}
	execBatchSQL(t, observer, "PRAGMA read_uncommitted=1")
	if _, err := inspect(observer, "sqlite", options.RunKey); err == nil || !strings.Contains(err.Error(), "read_uncommitted") {
		t.Fatalf("read-uncommitted SQLite observer returned %v", err)
	}
	execBatchSQL(t, db, "PRAGMA ignore_check_constraints=ON")
	execBatchSQL(t, db, "UPDATE kranbelk_batch_checkpoints SET completed_items=0 WHERE run_key=?", options.RunKey)
	if _, err := inspect(db, "sqlite", options.RunKey); err == nil || err.Error() != "invalid SQL batch checkpoint" {
		t.Fatalf("invalid checkpoint returned %v", err)
	}
	execBatchSQL(t, db, "DROP TABLE kranbelk_batch_checkpoints")
	if _, err := inspect(db, "sqlite", options.RunKey); err == nil {
		t.Fatal("missing schema was reported as an unstarted run")
	}
	// A trigger that suppresses the reservation still causes the writer to fail.
	for _, statement := range sqliteBatchSchema() {
		execBatchSQL(t, db, statement)
	}
	execBatchSQL(t, db, "CREATE TRIGGER suppress_checkpoint BEFORE INSERT ON kranbelk_batch_checkpoints BEGIN SELECT RAISE(IGNORE); END")
	if _, err := runSQLBatch(ctx, db, "sqlite", options, applySQLiteBatchChunk); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("writer with no checkpoint returned %v", err)
	}
}

func TestListSQLBatchProgress(t *testing.T) {
	ctx := context.Background()
	db, _ := batchDatabase(t)
	read := func(after, state string, limit int) (SQLBatchPage, error) {
		return listSQLBatchProgress(ctx, db, "sqlite", SQLBatchPageOptions{Limit: limit, After: after, State: state})
	}
	if empty, err := read("", "all", 20); err != nil || len(empty.Items) != 0 || empty.NextAfter != "" {
		t.Fatalf("empty page = %+v %v", empty, err)
	}
	for _, invalid := range []SQLBatchPageOptions{{Limit: 0, State: "all"}, {Limit: 101, State: "all"},
		{Limit: 1, State: "invalid"}, {Limit: 1, After: "bad key", State: "all"}} {
		if _, err := listSQLBatchProgress(ctx, db, "sqlite", invalid); err == nil {
			t.Fatalf("accepted invalid options: %+v", invalid)
		}
	}
	if _, err := listSQLBatchProgress(ctx, nil, "sqlite", SQLBatchPageOptions{Limit: 1, State: "all"}); err == nil {
		t.Fatal("accepted a missing database")
	}
	execBatchSQL(t, db, `INSERT INTO kranbelk_batch_checkpoints VALUES ('alpha',2,1,0),('Alpha',9007199254740993,4,0),('bravo',0,0,1)`)
	first, err := read("", "unfinished", 1)
	if err != nil || len(first.Items) != 1 || first.NextAfter != "Alpha" || first.Items[0].RunKey != "Alpha" ||
		first.Items[0].Progress.LastID != 9007199254740993 {
		t.Fatalf("first page = %+v %v", first, err)
	}
	second, err := read(first.NextAfter, "unfinished", 1)
	if err != nil || len(second.Items) != 1 || second.Items[0].RunKey != "alpha" || second.NextAfter != "" {
		t.Fatalf("second page = %+v %v", second, err)
	}
	complete, err := read("", "completed", 2)
	if err != nil || len(complete.Items) != 1 || complete.Items[0].RunKey != "bravo" || !complete.Items[0].Progress.Done {
		t.Fatalf("completed page = %+v %v", complete, err)
	}
	// A cursor remains a boundary even when the original row is absent.
	if page, err := read("aab", "all", 100); err != nil || len(page.Items) != 2 || page.Items[0].RunKey != "alpha" || page.NextAfter != "" {
		t.Fatalf("page after an absent key = %+v %v", page, err)
	}
	execBatchSQL(t, db, "INSERT INTO kranbelk_batch_checkpoints VALUES ('bad key',0,0,0)")
	if _, err := read("", "all", 20); err == nil || !strings.Contains(err.Error(), "run key") {
		t.Fatalf("invalid checkpoint key returned %v", err)
	}
	execBatchSQL(t, db, "DELETE FROM kranbelk_batch_checkpoints WHERE run_key='bad key'")
	execBatchSQL(t, db, "PRAGMA ignore_check_constraints=ON")
	execBatchSQL(t, db, "UPDATE kranbelk_batch_checkpoints SET complete=2 WHERE run_key='bravo'")
	if _, err := read("", "all", 20); err == nil {
		t.Fatal("invalid checkpoint flag was accepted")
	}
}

func TestReadSQLBatchStatuses(t *testing.T) {
	ctx := context.Background()
	writer, source := batchDatabase(t)
	observer := openBatchDatabase(t, source+"&mode=ro")
	read := func(keys ...string) ([]SQLBatchStatus, error) {
		return readSQLBatchStatuses(ctx, observer, "sqlite", keys)
	}
	if _, err := readSQLBatchStatuses(ctx, nil, "sqlite", []string{"running"}); err == nil {
		t.Fatal("accepted a missing database")
	}
	if _, err := readSQLBatchStatuses(ctx, observer, "unknown", []string{"running"}); err == nil {
		t.Fatal("accepted an unknown backend")
	}
	for _, keys := range [][]string{nil, make([]string, 101), {"running", "bad key"}, {"running", "running"}} {
		if rows, err := read(keys...); err == nil || rows != nil {
			t.Fatalf("invalid keys %v yielded %+v, %v", keys, rows, err)
		}
	}
	execBatchSQL(t, writer, `INSERT INTO kranbelk_batch_checkpoints VALUES ('alpha',4,2,0),('Alpha',0,0,1),('unrelated',8,3,0)`)
	keys := []string{"alpha", "missing", "Alpha"}
	want := []SQLBatchStatus{
		{RunKey: "alpha", Found: true, Progress: SQLBatchProgress{LastID: 4, CompletedItems: 2}},
		{RunKey: "missing"},
		{RunKey: "Alpha", Found: true, Progress: SQLBatchProgress{Done: true}},
	}
	assertStatuses := func() {
		t.Helper()
		if got, err := read(keys...); err != nil || !slices.Equal(got, want) {
			t.Fatalf("batch statuses = %+v, %v, want %+v", got, err, want)
		}
	}
	assertStatuses()
	if err := writer.WithTransaction(ctx, nil, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE kranbelk_batch_checkpoints SET complete=1 WHERE run_key='alpha'`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO kranbelk_batch_checkpoints VALUES ('missing',7,3,0)`); err != nil {
			return err
		}
		assertStatuses()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want[0].Progress.Done = true
	want[1] = SQLBatchStatus{RunKey: "missing", Found: true, Progress: SQLBatchProgress{LastID: 7, CompletedItems: 3}}
	assertStatuses()
	for i := 0; len(keys) < 100; i++ {
		keys = append(keys, "unstarted-"+strconv.Itoa(i))
	}
	if got, err := read(keys...); err != nil || len(got) != 100 || got[99] != (SQLBatchStatus{RunKey: keys[99]}) {
		t.Fatalf("lookup at limit = %d statuses, %v", len(got), err)
	}
	// Observers require case-sensitive checkpoint identity, including on custom schemas.
	execBatchSQL(t, writer, "DROP TABLE kranbelk_batch_checkpoints")
	if _, err := read("missing"); err == nil {
		t.Fatal("missing schema was reported as absent progress")
	}
	execBatchSQL(t, writer, "CREATE TABLE kranbelk_batch_checkpoints (run_key TEXT COLLATE NOCASE, last_id INTEGER, completed_items INTEGER, complete INTEGER)")
	execBatchSQL(t, writer, "INSERT INTO kranbelk_batch_checkpoints VALUES ('alpha',1,1,0),('alpha',2,2,0)")
	for _, key := range []string{"Alpha", "alpha"} {
		if rows, err := read(key); err == nil || rows != nil || !strings.Contains(err.Error(), "unexpected SQL batch checkpoint run key") {
			t.Fatalf("inconsistent checkpoint identity for %q yielded %+v, %v", key, rows, err)
		}
	}
	if _, err := read("missing"); err != nil {
		t.Fatalf("unrelated inconsistent rows changed lookup: %v", err)
	}
}

type interruptedBatchRows struct {
	failure error
	read    bool
}

func (*interruptedBatchRows) Columns() []string {
	return []string{"run_key", "last_id", "completed_items", "complete"}
}

func (*interruptedBatchRows) Close() error { return nil }

func (r *interruptedBatchRows) Next(values []driver.Value) error {
	if r.read {
		return r.failure
	}
	copy(values, []driver.Value{"First", int64(9), int64(2), true})
	r.read = true
	return nil
}

func TestReadSQLBatchStatusesUsesOneBoundQuery(t *testing.T) {
	for _, dialect := range []struct{ name, markers string }{
		{"postgres", "$1,$2"}, {"mysql", "?,?"}, {"mariadb", "?,?"},
	} {
		t.Run(dialect.name, func(t *testing.T) {
			ctx := context.Background()
			name, state := registerSQLProbe()
			interrupted := errors.New("interrupted checkpoint scan")
			queries := 0
			state.query = func(statement string, args []driver.NamedValue) (driver.Rows, error) {
				queries++
				if !strings.HasSuffix(statement, " WHERE run_key IN ("+dialect.markers+")") ||
					len(args) != 2 || args[0].Value != "First" || args[1].Value != "second" {
					t.Errorf("unexpected statement or arguments: %q %v", statement, args)
				}
				return &interruptedBatchRows{failure: interrupted}, nil
			}
			db, err := openSQLDatabase(ctx, name, "")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			statuses, err := readSQLBatchStatuses(ctx, db, dialect.name, []string{"First", "second"})
			if !errors.Is(err, interrupted) || statuses != nil {
				t.Fatalf("partial lookup returned %+v, %v", statuses, err)
			}
			if queries != 1 || state.begin != 1 || state.rollback != 1 || state.commit != 0 || !state.readOnly || state.isolation != driver.IsolationLevel(sql.LevelReadCommitted) {
				t.Fatalf("queries=%d begin=%d rollback=%d commit=%d readOnly=%v isolation=%v", queries, state.begin, state.rollback, state.commit, state.readOnly, state.isolation)
			}
		})
	}
}

func TestSQLBatchJobStepOutboxHandoff(t *testing.T) {
	ctx := context.Background()
	db, _ := batchDatabase(t)
	for _, statement := range sqliteOutboxSchema() {
		execBatchSQL(t, db, statement)
	}
	clock := time.Unix(1_700_000_000, 0)
	settings := defaultOutboxOptions()
	settings.Capacity = 2
	box, err := createSQLiteJobOutboxWithClock(db, settings, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	nextJob := func(id int64) (*Job, error) { return NewJob("batch.rebuild", strconv.FormatInt(id, 10)), nil }
	stage := func(id int64) {
		t.Helper()
		job, _ := nextJob(id)
		if err := db.WithTransaction(ctx, nil, func(tx *sql.Tx) error {
			_, err := box.Stage(ctx, tx, job)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() *OutboxLease {
		t.Helper()
		read, err := box.Claim(ctx)
		if err != nil || !read.Found || read.Lease == nil {
			t.Fatalf("claim successor: %+v %v", read, err)
		}
		return read.Lease
	}
	options := SQLBatchJobOptions{RunKey: "worker-batch", ChunkSize: 2}
	step := func(expected int64, makeJob func(int64) (*Job, error)) (SQLiteBatchProgress, error) {
		input := options
		input.ExpectedLastID = expected
		return runSQLBatchJobStep(ctx, db, "sqlite", input, applySQLiteBatchChunk, makeJob, box.Stage)
	}
	if _, err := runSQLBatchJobStep(ctx, nil, "sqlite", options, applySQLiteBatchChunk, nextJob, box.Stage); err == nil {
		t.Fatal("accepted a missing database")
	}
	for _, expected := range []int64{-1, 1} {
		if _, err := step(expected, nextJob); err == nil {
			t.Fatalf("accepted invalid or future cursor %d", expected)
		}
	}
	problem := errors.New("could not encode successor")
	if _, err := step(0, func(int64) (*Job, error) { return nil, problem }); !errors.Is(err, problem) {
		t.Fatalf("job encoding error = %v", err)
	}
	stage(0)
	first := claim()
	clock = clock.Add(time.Millisecond)
	stage(99)
	filler := claim()
	if _, err := step(0, nextJob); !errors.Is(err, outboxFull()) {
		t.Fatalf("could not detect full outbox: %v", err)
	}
	assertBatchItems(t, db, 0)
	if err := box.Acknowledge(ctx, filler); err != nil {
		t.Fatal(err)
	}
	progress, err := step(0, nextJob)
	if err != nil || progress.LastID != 3 || progress.CompletedItems != 2 || progress.Done {
		t.Fatalf("first progress = %+v %v", progress, err)
	}
	assertBatchItems(t, db, 2)

	// Lose the first delivery's acknowledgement after committing its successor.
	clock = clock.Add(settings.Lease)
	replayed := claim()
	if replayed.Id() != first.Id() || replayed.Attempt() != 2 {
		t.Fatal("original delivery was not replayed")
	}
	unexpectedJob := func(int64) (*Job, error) { t.Fatal("replay tried to stage another job"); return nil, nil }
	if got, err := step(0, unexpectedJob); err != nil || got != progress {
		t.Fatalf("replay changed progress: %+v %v", got, err)
	}
	if err := box.Acknowledge(ctx, replayed); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []int64{3, 9, 15} {
		delivery := claim()
		if delivery.Job().Payload != strconv.FormatInt(expected, 10) {
			t.Fatalf("successor payload = %q, want %d", delivery.Job().Payload, expected)
		}
		progress, err = step(expected, nextJob)
		if err != nil {
			t.Fatal(err)
		}
		if err := box.Acknowledge(ctx, delivery); err != nil {
			t.Fatal(err)
		}
	}
	if !progress.Done || progress.LastID != 15 || progress.CompletedItems != 6 {
		t.Fatalf("completed progress = %+v", progress)
	}
	if got, err := step(15, unexpectedJob); err != nil || got != progress {
		t.Fatalf("completed replay = %+v %v", got, err)
	}
	read, err := box.Claim(ctx)
	if err != nil || read.Found {
		t.Fatalf("completed batch left another delivery: %+v %v", read, err)
	}
	assertBatchItems(t, db, 6)
}
