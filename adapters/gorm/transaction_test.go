package kranbelkgorm

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
)

type transactionContextKey struct{}

type transactionEvent struct {
	kind        string
	connection  int
	transaction bool
	request     int
	query       string
}

type transactionLog struct {
	mutex  sync.Mutex
	next   int
	events []transactionEvent
}

func (l *transactionLog) snapshot() []transactionEvent {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return append([]transactionEvent(nil), l.events...)
}

type transactionConnector struct{ log *transactionLog }

func (c transactionConnector) Connect(context.Context) (driver.Conn, error) {
	c.log.mutex.Lock()
	defer c.log.mutex.Unlock()
	c.log.next++
	return &transactionConn{log: c.log, id: c.log.next}, nil
}
func (c transactionConnector) Driver() driver.Driver { return transactionDriver{c} }

type transactionDriver struct{ connector transactionConnector }

func (d transactionDriver) Open(string) (driver.Conn, error) {
	return d.connector.Connect(context.Background())
}

type transactionConn struct {
	log    *transactionLog
	id     int
	active bool
}

func (c *transactionConn) record(kind, query string, ctx context.Context) {
	request, _ := ctx.Value(transactionContextKey{}).(int)
	c.log.events = append(c.log.events, transactionEvent{
		kind: kind, connection: c.id, transaction: c.active, request: request, query: query,
	})
}

func (c *transactionConn) Close() error { return nil }
func (c *transactionConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c *transactionConn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	c.log.mutex.Lock()
	defer c.log.mutex.Unlock()
	if c.active {
		return nil, errors.New("nested driver transaction")
	}
	c.active = true
	c.record("begin", "", ctx)
	return &trackedSQLTransaction{connection: c}, nil
}
func (c *transactionConn) ExecContext(ctx context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.log.mutex.Lock()
	defer c.log.mutex.Unlock()
	c.record("exec", query, ctx)
	return driver.RowsAffected(1), nil
}
func (c *transactionConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if query != "SELECT VERSION()" && query != "select sqlite_version()" {
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
	version := "8.0.36"
	if query == "select sqlite_version()" {
		version = "3.47.0"
	}
	return &probeRows{version: version}, nil
}
func (c *transactionConn) Prepare(query string) (driver.Stmt, error) {
	return &transactionStatement{connection: c, query: query}, nil
}

type transactionStatement struct {
	connection *transactionConn
	query      string
}

func (*transactionStatement) Close() error  { return nil }
func (*transactionStatement) NumInput() int { return -1 }
func (s *transactionStatement) Exec([]driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), nil)
}
func (s *transactionStatement) Query([]driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), nil)
}
func (s *transactionStatement) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.connection.ExecContext(ctx, s.query, args)
}
func (s *transactionStatement) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.connection.QueryContext(ctx, s.query, args)
}

type trackedSQLTransaction struct{ connection *transactionConn }

func (tx *trackedSQLTransaction) finish(kind string) error {
	c := tx.connection
	c.log.mutex.Lock()
	defer c.log.mutex.Unlock()
	c.record(kind, "", context.Background())
	c.active = false
	return nil
}
func (tx *trackedSQLTransaction) Commit() error   { return tx.finish("commit") }
func (tx *trackedSQLTransaction) Rollback() error { return tx.finish("rollback") }

func transactionDatabase(t *testing.T, backend string) (*sql.DB, *gorm.DB, *transactionLog) {
	t.Helper()
	log := &transactionLog{}
	pool := sql.OpenDB(transactionConnector{log: log})
	t.Cleanup(func() { pool.Close() })
	orm, err := Open(pool, backend)
	if err != nil {
		t.Fatal(err)
	}
	return pool, orm, log
}

func TestWithSQLTransactionRoutesWritesAndPreservesOwner(t *testing.T) {
	for _, backend := range []string{"postgres", "mariadb", "mysql", "sqlite"} {
		for _, prepared := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/prepared=%t", backend, prepared), func(t *testing.T) {
				pool, orm, log := transactionDatabase(t, backend)
				ctx := context.WithValue(context.Background(), transactionContextKey{}, 17)
				base := orm.WithContext(ctx).Model(&probeModel{ID: 7}).Where("name = ?", "before")
				if prepared {
					base = base.Session(&gorm.Session{PrepareStmt: true})
				}
				originalPool, originalConfigPool := base.Statement.ConnPool, base.Config.ConnPool
				tx, err := pool.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				bound, err := WithSQLTransaction(base, tx)
				if err != nil {
					t.Fatal(err)
				}
				if bound.Statement == base.Statement || bound.Config == base.Config || !bound.SkipDefaultTransaction || base.SkipDefaultTransaction {
					t.Fatal("binding mutated or reused the base session")
				}
				if base.Statement.ConnPool != originalPool || base.Config.ConnPool != originalConfigPool {
					t.Fatal("binding replaced the original pool")
				}
				if bound.Statement.Context != ctx || bound.Dialector != base.Dialector || bound.PrepareStmt != prepared {
					t.Fatal("binding lost context or GORM configuration")
				}
				if err := bound.Update("name", "after").Error; err != nil {
					t.Fatal(err)
				}
				if _, err := tx.ExecContext(ctx, "UPDATE direct_sql SET value = 1"); err != nil {
					t.Fatal("GORM completed the caller's transaction:", err)
				}
				if err := orm.Exec("UPDATE outside_transaction SET value = 1").Error; err != nil {
					t.Fatal(err)
				}
				events := log.snapshot()
				if len(events) != 4 || events[0].kind != "begin" || events[1].connection != events[0].connection ||
					events[2].connection != events[0].connection || !events[1].transaction || !events[2].transaction ||
					events[3].transaction || events[3].connection == events[0].connection || events[1].request != 17 {
					t.Fatalf("unexpected routing or ownership: %+v", events)
				}
				if !strings.Contains(events[1].query, "WHERE name = ") || !strings.Contains(events[1].query, "id") {
					t.Fatal("binding lost query clauses:", events[1].query)
				}
				if _, err := WithSQLTransaction(bound, tx); err != nil {
					t.Fatal("same transaction cannot be rebound:", err)
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
				if err := bound.Exec("UPDATE after_commit SET value = 1").Error; !errors.Is(err, sql.ErrTxDone) {
					t.Fatalf("completed transaction was reused: %v", err)
				}
				if len(log.snapshot()) != 5 {
					t.Fatal("a completed transaction fell back to the pool")
				}
				if err := pool.PingContext(ctx); err != nil {
					t.Fatal("binding closed the caller's pool:", err)
				}
			})
		}
	}
}

func TestWithSQLTransactionRejectsInvalidRebindingAndCancellation(t *testing.T) {
	pool, orm, log := transactionDatabase(t, "postgres")
	tx, err := pool.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, db := range []*gorm.DB{nil, {}} {
		if _, err := WithSQLTransaction(db, tx); !errors.Is(err, gorm.ErrInvalidDB) {
			t.Fatalf("invalid database accepted: %v", err)
		}
	}
	if _, err := WithSQLTransaction(orm, nil); !errors.Is(err, gorm.ErrInvalidTransaction) {
		t.Fatal("nil transaction accepted:", err)
	}
	broken := orm.Session(&gorm.Session{})
	want := errors.New("previous database error")
	broken.AddError(want)
	if _, err := WithSQLTransaction(broken, tx); !errors.Is(err, want) {
		t.Fatal("previous error was lost:", err)
	}
	bound, err := WithSQLTransaction(orm, tx)
	if err != nil {
		t.Fatal(err)
	}
	other, err := pool.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback()
	for _, db := range []*gorm.DB{bound, bound.Session(&gorm.Session{PrepareStmt: true})} {
		if _, err := WithSQLTransaction(db, other); !errors.Is(err, gorm.ErrInvalidTransaction) {
			t.Fatal("another transaction replaced the owner:", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := WithSQLTransaction(orm.WithContext(ctx), tx); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled context accepted:", err)
	}
	before := len(log.snapshot())
	if err := bound.WithContext(ctx).Exec("UPDATE canceled SET value = 1").Error; !errors.Is(err, context.Canceled) {
		t.Fatal("canceled query did not fail:", err)
	}
	if len(log.snapshot()) != before {
		t.Fatal("canceled query reached the driver")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := bound.Exec("UPDATE after_rollback SET value = 1").Error; !errors.Is(err, sql.ErrTxDone) {
		t.Fatal("rolled-back transaction fell back to the pool:", err)
	}
}

func TestWithSQLTransactionConcurrentUnitsRemainSeparate(t *testing.T) {
	pool, orm, log := transactionDatabase(t, "postgres")
	const count = 24
	var group sync.WaitGroup
	errorsFound := make(chan error, count)
	for index := 1; index <= count; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			ctx := context.WithValue(context.Background(), transactionContextKey{}, index)
			tx, err := pool.BeginTx(ctx, nil)
			if err != nil {
				errorsFound <- err
				return
			}
			defer tx.Rollback()
			bound, err := WithSQLTransaction(orm.WithContext(ctx), tx)
			if err == nil {
				err = bound.Model(&probeModel{ID: uint64(index)}).Update("name", "updated").Error
			}
			if err == nil {
				_, err = tx.ExecContext(ctx, "UPDATE direct_sql SET value = 1")
			}
			if err == nil {
				if index%2 == 0 {
					err = tx.Commit()
				} else {
					err = tx.Rollback()
				}
			}
			if err != nil {
				errorsFound <- err
			}
		}(index)
	}
	group.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	owners := map[int]int{}
	var begins, commits, rollbacks, writes int
	for _, event := range log.snapshot() {
		switch event.kind {
		case "begin":
			begins++
			owners[event.connection] = event.request
		case "exec":
			writes++
			if !event.transaction || owners[event.connection] != event.request {
				t.Fatalf("operation crossed execution scopes: %+v", event)
			}
		case "commit":
			commits++
		case "rollback":
			rollbacks++
		}
	}
	if begins != count || writes != count*2 || commits != count/2 || rollbacks != count/2 {
		t.Fatalf("unexpected lifecycle: begin=%d write=%d commit=%d rollback=%d", begins, writes, commits, rollbacks)
	}
}
