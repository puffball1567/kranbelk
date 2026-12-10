package kranbelkgorm

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
)

func executionFixture(t *testing.T) (*Execution, *gorm.DB, *sql.DB) {
	t.Helper()
	pool := sqlitePool(t, sqliteDSN(t))
	orm, err := Open(pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err = orm.AutoMigrate(&sqliteAccount{}); err != nil {
		t.Fatal(err)
	}
	execution, err := NewExecution(orm, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return execution, orm, pool
}
func executionCount(t *testing.T, pool *sql.DB) int {
	t.Helper()
	var count int
	if err := pool.QueryRow("SELECT COUNT(*) FROM gorm_test_accounts").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
func TestExecutionManagedMixedSQLAndORM(t *testing.T) {
	execution, orm, pool := executionFixture(t)
	connection := execution.Connection() // Captured before a transaction starts.
	deliveries := 0
	err := execution.Transaction(func() error {
		if _, err := connection.ExecContext(context.Background(), "INSERT INTO gorm_test_accounts(name) VALUES (?)", "SQL"); err != nil {
			return err
		}
		session, err := execution.ORM(orm, context.Background())
		if err != nil {
			return err
		}
		if err = session.Create(&sqliteAccount{Name: "ORM"}).Error; err != nil {
			return err
		}
		var count int
		if err = connection.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM gorm_test_accounts").Scan(&count); err != nil {
			return err
		}
		if count != 2 {
			t.Fatal("SQL did not share ORM transaction", count)
		}
		return execution.AfterCommit(func() error {
			deliveries++
			if executionCount(t, pool) != 2 {
				t.Fatal("delivery ran before commit")
			}
			return nil
		})
	})
	if err != nil || deliveries != 1 || executionCount(t, pool) != 2 {
		t.Fatal(err, deliveries)
	}
	cause := errors.New("reject")
	err = execution.Transaction(func() error {
		if _, err := connection.ExecContext(context.Background(), "INSERT INTO gorm_test_accounts(name) VALUES (?)", "rollback"); err != nil {
			return err
		}
		execution.AfterCommit(func() error { deliveries++; return nil })
		return cause
	})
	if !errors.Is(err, cause) || executionCount(t, pool) != 2 || deliveries != 1 {
		t.Fatal("rollback failed", err, deliveries)
	}
	// An ignored driver failure still poisons the unit of work.
	err = execution.Transaction(func() error {
		session, _ := execution.ORM(orm, context.Background())
		session.Create(&sqliteAccount{Name: "SQL"})
		return nil
	})
	if !errors.Is(err, ErrRollbackOnly) {
		t.Fatal("ignored GORM failure committed", err)
	}
	err = execution.Transaction(func() error { _, _ = connection.ExecContext(context.Background(), "INVALID SQL"); return nil })
	if !errors.Is(err, ErrRollbackOnly) {
		t.Fatal("ignored SQL failure committed", err)
	}
}

type nonSQLiteExecutionDialect struct{ gorm.Dialector }

func (nonSQLiteExecutionDialect) Name() string { return "postgres" }

func TestSQLiteExecutionTransactionsRejectInvalidScopes(t *testing.T) {
	var missing *Execution
	work := func(*sql.Tx) error { t.Fatal("invalid SQLite scope reached the callback"); return nil }
	if err := missing.SQLiteTransaction(work); !errors.Is(err, gorm.ErrInvalidDB) {
		t.Fatalf("nil execution returned %v", err)
	}
	other := &Execution{orm: &gorm.DB{Config: &gorm.Config{Dialector: nonSQLiteExecutionDialect{}}}}
	if err := other.SQLiteTransaction(work); err == nil || err.Error() != "resumable SQLite batches require a SQLite execution" {
		t.Fatalf("non-SQLite execution returned %v", err)
	}
	execution, _, _ := executionFixture(t)
	if err := execution.SQLiteTransaction(nil); err == nil {
		t.Fatal("accepted a missing SQLite work callback")
	}
}

func TestExecutionManualCompletionAndDelivery(t *testing.T) {
	execution, _, pool := executionFixture(t)
	write := func(name string) error {
		_, err := execution.Connection().ExecContext(context.Background(), "INSERT INTO gorm_test_accounts(name) VALUES (?)", name)
		return err
	}
	var retained *Transaction
	err := execution.Manual(func(transaction *Transaction) error {
		retained = transaction
		if err := write("committed"); err != nil {
			return err
		}
		if err := transaction.Commit(); err != nil {
			return err
		}
		if executionCount(t, pool) != 1 {
			t.Fatal("manual commit was deferred")
		}
		if _, err := execution.ORM(nil, context.Background()); !errors.Is(err, ErrTransactionDone) {
			t.Fatal("completed transaction allowed ORM", err)
		}
		if err := transaction.Commit(); !errors.Is(err, ErrTransactionDone) {
			t.Fatal("repeated commit accepted", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = retained.Rollback(); !errors.Is(err, ErrTransactionDone) {
		t.Fatal(err)
	}
	err = execution.Manual(func(transaction *Transaction) error {
		if err := write("rolled back"); err != nil {
			return err
		}
		return transaction.Rollback()
	})
	if err != nil || executionCount(t, pool) != 1 {
		t.Fatal(err)
	}
	err = execution.Manual(func(transaction *Transaction) error { return write("unfinished") })
	if !errors.Is(err, ErrUnfinishedTransaction) || executionCount(t, pool) != 1 {
		t.Fatal("unfinished transaction escaped", err)
	}
	after := errors.New("after commit")
	err = execution.Manual(func(transaction *Transaction) error {
		if err := transaction.Commit(); err != nil {
			return err
		}
		return after
	})
	if !errors.Is(err, after) || !errors.Is(err, ErrCommitted) {
		t.Fatal("committed outcome lost", err)
	}
	err = execution.Manual(func(transaction *Transaction) error {
		execution.AfterCommit(func() error { return after })
		_ = transaction.Commit() // Even ignoring completion failure cannot turn it into success.
		return nil
	})
	if !errors.Is(err, ErrAfterCommit) || !errors.Is(err, ErrCommitted) {
		t.Fatal("delivery failure lost", err)
	}
}
func TestExecutionCancellationPanicAndIsolation(t *testing.T) {
	execution, orm, pool := executionFixture(t)
	recovered := new(int)
	func() {
		defer func() {
			if recover() != recovered {
				t.Fatal("original panic changed")
			}
		}()
		_ = execution.Transaction(func() error {
			_, err := execution.Connection().ExecContext(context.Background(), "INSERT INTO gorm_test_accounts(name) VALUES (?)", "panic")
			if err != nil {
				t.Fatal(err)
			}
			panic(recovered)
		})
	}()
	if executionCount(t, pool) != 0 {
		t.Fatal("panic committed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	canceled, _ := NewExecution(orm, ctx)
	err := canceled.Transaction(func() error { cancel(); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation committed", err)
	}
	if _, err = canceled.ORM(orm, context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatal("closed scope reused", err)
	}
	other, _ := NewExecution(orm, context.Background())
	err = execution.Transaction(func() error {
		_, err := execution.Connection().ExecContext(context.Background(), "INSERT INTO gorm_test_accounts(name) VALUES (?)", "private")
		if err != nil {
			return err
		}
		var count int
		if err = other.Connection().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM gorm_test_accounts").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatal("independent scope joined transaction")
		}
		return errors.New("rollback private")
	})
	if err == nil || executionCount(t, pool) != 0 {
		t.Fatal(err)
	}
}
func TestExecutionOverlapNestingAndRetainedSession(t *testing.T) {
	execution, orm, _ := executionFixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- execution.Transaction(func() error { close(entered); <-release; return nil }) }()
	<-entered
	if err := execution.Transaction(func() error { t.Fatal("overlapping callback ran"); return nil }); !errors.Is(err, ErrTransactionActive) {
		t.Fatal(err)
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if err := execution.Transaction(func() error { return execution.Transaction(func() error { return nil }) }); !errors.Is(err, ErrTransactionActive) {
		t.Fatal(err)
	}
	var retained *gorm.DB
	if err := execution.Transaction(func() error { var err error; retained, err = execution.ORM(orm, context.Background()); return err }); err != nil {
		t.Fatal(err)
	}
	if err := retained.Create(&sqliteAccount{Name: "late"}).Error; err == nil {
		t.Fatal("retained session escaped to pool")
	}
	if _, err := execution.ORM(orm, nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := execution.Transaction(nil); err == nil {
		t.Fatal("nil callback accepted")
	}
	if err := execution.Manual(nil); err == nil {
		t.Fatal("nil callback accepted")
	}
	if err := execution.AfterCommit(nil); err == nil {
		t.Fatal("nil delivery accepted")
	}
	if err := execution.AfterCommit(func() error { return nil }); err == nil {
		t.Fatal("delivery outside transaction accepted")
	}
}

// Failures at completion require a driver probe; real servers cannot produce
// deterministic commit/rollback errors on demand.
type executionProbe struct {
	blockExec                     func(context.Context) error
	commit, rollback, begin, exec error
	rollbacks                     int
	afterBegin                    func()
}
type executionConnector struct{ probe *executionProbe }

func (c executionConnector) Connect(context.Context) (driver.Conn, error) {
	return executionProbeConn{c.probe}, nil
}
func (c executionConnector) Driver() driver.Driver { return executionDriver{c.probe} }

type executionDriver struct{ probe *executionProbe }

func (d executionDriver) Open(string) (driver.Conn, error) { return executionProbeConn{d.probe}, nil }

type executionProbeConn struct{ probe *executionProbe }

func (c executionProbeConn) Close() error { return nil }
func (c executionProbeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unsupported")
}
func (c executionProbeConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c executionProbeConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	if c.probe.afterBegin != nil {
		c.probe.afterBegin()
	}
	if c.probe.begin != nil {
		return nil, c.probe.begin
	}
	return executionProbeTx{c.probe}, nil
}
func (c executionProbeConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &probeRows{version: "3.47.0"}, nil
}
func (c executionProbeConn) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	if c.probe.blockExec != nil {
		return nil, c.probe.blockExec(ctx)
	}
	return driver.RowsAffected(1), c.probe.exec
}

type executionProbeTx struct{ probe *executionProbe }

func (t executionProbeTx) Commit() error   { return t.probe.commit }
func (t executionProbeTx) Rollback() error { t.probe.rollbacks++; return t.probe.rollback }
func probeExecution(t *testing.T, p *executionProbe) *Execution {
	pool := sql.OpenDB(executionConnector{p})
	t.Cleanup(func() { pool.Close() })
	orm, err := Open(pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewExecution(orm, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func TestExecutionCompletionFailures(t *testing.T) {
	cause, cleanup := errors.New("commit failure"), errors.New("rollback failure")
	e := probeExecution(t, &executionProbe{commit: cause})
	if err := e.Manual(func(tx *Transaction) error { _ = tx.Commit(); return nil }); !errors.Is(err, cause) {
		t.Fatal("ignored failed commit became success", err)
	}
	p := &executionProbe{rollback: cleanup}
	e = probeExecution(t, p)
	if err := e.Transaction(func() error { return cause }); !errors.Is(err, cause) || !errors.Is(err, cleanup) {
		t.Fatal("rollback masked cause", err)
	}
	e = probeExecution(t, &executionProbe{rollback: cleanup})
	func() {
		defer func() {
			if recover() != cause {
				t.Fatal("panic was replaced")
			}
		}()
		_ = e.Transaction(func() error { panic(cause) })
	}()
	if !errors.Is(e.CleanupError(), cleanup) {
		t.Fatal("panic cleanup failure lost")
	}
	e = probeExecution(t, &executionProbe{begin: cause})
	if err := e.Transaction(func() error { t.Fatal("begin failed but callback ran"); return nil }); !errors.Is(err, cause) {
		t.Fatal(err)
	}
}
func TestExecutionParallelScopes(t *testing.T) {
	log := &transactionLog{}
	pool := sql.OpenDB(transactionConnector{log})
	defer pool.Close()
	orm, err := Open(pool, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for _, id := range []int{1, 2, 3, 4} {
		group.Add(1)
		go func(id int) {
			defer group.Done()
			ctx := context.WithValue(context.Background(), transactionContextKey{}, id)
			execution, err := NewExecution(orm, ctx)
			if err != nil {
				t.Error(err)
				return
			}
			err = execution.Transaction(func() error {
				session, err := execution.ORM(orm, ctx)
				if err != nil {
					return err
				}
				return session.Exec("UPDATE parallel SET value=1").Error
			})
			if err != nil {
				t.Error(err)
			}
		}(id)
	}
	group.Wait()
	for _, event := range log.snapshot() {
		if event.kind == "exec" && (!event.transaction || event.request == 0) {
			t.Fatal("query lost transaction/request", event)
		}
	}
}

func TestExecutionLifetimeCancelsBackgroundOperations(t *testing.T) {
	for _, useORM := range []bool{false, true} {
		started := make(chan struct{})
		probe := &executionProbe{blockExec: func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() }}
		execution := probeExecution(t, probe)
		lifetime, cancel := context.WithCancel(context.Background())
		execution.context = lifetime
		result := make(chan error, 1)
		go func() {
			if useORM {
				session, err := execution.ORM(nil, context.Background())
				if err != nil {
					result <- err
					return
				}
				result <- session.Exec("UPDATE blocked SET value=1").Error
			} else {
				_, err := execution.Connection().ExecContext(context.Background(), "UPDATE blocked SET value=1")
				result <- err
			}
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatal("query did not start")
		}
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("scope closure did not stop background operation")
		}
	}
}

func TestExecutionPreparedSessionsAndPoolOwnership(t *testing.T) {
	execution, orm, pool := executionFixture(t)
	otherPool := sqlitePool(t, sqliteDSN(t))
	other, err := Open(otherPool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = execution.ORM(other, context.Background()); err == nil {
		t.Fatal("cross-pool execution accepted")
	}
	prepared := orm.Session(&gorm.Session{PrepareStmt: true})
	err = execution.Transaction(func() error {
		session, err := execution.ORM(prepared, context.Background())
		if err != nil {
			return err
		}
		native, err := session.DB()
		if err != nil || native != pool {
			t.Fatal("session lost original pool", err)
		}
		return session.Create(&sqliteAccount{Name: "prepared"}).Error
	})
	if err != nil || executionCount(t, pool) != 1 {
		t.Fatal(err)
	}
	if _, transactional := orm.Statement.ConnPool.(*transactionPool); transactional {
		t.Fatal("base ORM mutated")
	}
}

func TestExecutionRejectsForeignTransactionSessions(t *testing.T) {
	owner, orm, _ := executionFixture(t)
	other, err := NewExecution(orm, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = owner.Transaction(func() error {
		bound, err := owner.ORM(orm, context.Background())
		if err != nil {
			return err
		}
		prepared := bound.Session(&gorm.Session{PrepareStmt: true})
		for _, foreign := range []*gorm.DB{bound, prepared} {
			if _, err := NewExecution(foreign, context.Background()); !errors.Is(err, gorm.ErrInvalidTransaction) {
				t.Fatal("new execution captured a transaction", err)
			}
			if _, err := other.ORM(foreign, context.Background()); !errors.Is(err, gorm.ErrInvalidTransaction) {
				t.Fatal("idle scope joined a foreign transaction", err)
			}
			err := other.Transaction(func() error { _, err := other.ORM(foreign, context.Background()); return err })
			if !errors.Is(err, gorm.ErrInvalidTransaction) {
				t.Fatal("active scope replaced a foreign transaction", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOptimisticConflictPoisonsOnlyItsExecution(t *testing.T) {
	execution, orm, pool := executionFixture(t)
	if !errors.Is(OptimisticConflict(nil), ErrOptimisticConflict) {
		t.Fatal("nil session lost conflict identity")
	}
	if !errors.Is(OptimisticConflict(orm), ErrOptimisticConflict) {
		t.Fatal("plain session lost conflict identity")
	}
	delivered := false
	err := execution.Transaction(func() error {
		session, err := execution.ORM(orm, context.Background())
		if err != nil {
			return err
		}
		if err = session.Create(&sqliteAccount{Name: "must rollback"}).Error; err != nil {
			return err
		}
		execution.AfterCommit(func() error { delivered = true; return nil })
		_ = OptimisticConflict(session)
		return nil
	})
	if !errors.Is(err, ErrOptimisticConflict) || !errors.Is(err, ErrRollbackOnly) || executionCount(t, pool) != 0 || delivered {
		t.Fatal("caught conflict committed", err)
	}
	if err := orm.Create(&sqliteAccount{Name: "plain still usable"}).Error; err != nil {
		t.Fatal(err)
	}
}
