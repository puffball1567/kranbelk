package kranbelkgorm

import (
	"context"
	"database/sql"
	"errors"
	"sync"

	"gorm.io/gorm"
)

var (
	ErrTransactionActive     = errors.New("a transaction is already active in this execution scope")
	ErrTransactionDone       = errors.New("transaction is already completed")
	ErrUnfinishedTransaction = errors.New("manual transaction completed without commit or rollback")
	ErrRollbackOnly          = errors.New("transaction is rollback-only after a database failure")
	ErrCommitted             = errors.New("database transaction has already committed")
	ErrAfterCommit           = errors.New("after-commit delivery failed")
)

type executionTransactionContextKey struct{}

// Installed once, before Open publishes an ORM. Query callbacks also observe
// errors from prepared statements and errors found while consuming result rows.
func installTransactionCallbacks(db *gorm.DB) error {
	observe := func(query *gorm.DB) {
		if transaction, ok := query.Statement.Context.Value(executionTransactionContextKey{}).(*Transaction); ok {
			transaction.record(query.Error)
		}
	}
	registrations := []func() error{
		func() error { return db.Callback().Create().After("*").Register("kranbelk:transaction", observe) },
		func() error { return db.Callback().Update().After("*").Register("kranbelk:transaction", observe) },
		func() error { return db.Callback().Delete().After("*").Register("kranbelk:transaction", observe) },
		func() error { return db.Callback().Query().After("*").Register("kranbelk:transaction", observe) },
		func() error { return db.Callback().Row().After("*").Register("kranbelk:transaction", observe) },
		func() error { return db.Callback().Raw().After("*").Register("kranbelk:transaction", observe) },
	}
	for _, register := range registrations {
		if err := register(); err != nil {
			return err
		}
	}
	return nil
}

// Execution belongs to one request/job, never to a singleton repository. It has
// no goroutine-local or global transaction state. Await all work before leaving
// a callback; operations started after it returns belong to the next unit of work.
type Execution struct {
	orm     *gorm.DB
	pool    *sql.DB
	context context.Context
	mutex   sync.Mutex
	active  *Transaction
	cleanup error
}

func NewExecution(orm *gorm.DB, ctx context.Context) (*Execution, error) {
	if orm == nil || orm.Config == nil || orm.Statement == nil || ctx == nil {
		return nil, gorm.ErrInvalidDB
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if orm.Callback().Query().Get("kranbelk:transaction") == nil {
		return nil, errors.New("execution requires an ORM opened through the Kranbelk adapter")
	}
	if _, transactional := boundSQLTransaction(orm.Statement.ConnPool); transactional {
		return nil, gorm.ErrInvalidTransaction
	}
	pool, err := orm.DB()
	if err != nil {
		return nil, err
	}
	return &Execution{orm: orm, pool: pool, context: ctx}, nil
}

func (e *Execution) current() (*Transaction, error) {
	if e == nil {
		return nil, gorm.ErrInvalidDB
	}
	if err := e.context.Err(); err != nil {
		return nil, err
	}
	e.mutex.Lock()
	defer e.mutex.Unlock()
	if e.active != nil {
		if err := e.active.check(); err != nil {
			return nil, err
		}
	}
	return e.active, nil
}

func (e *Execution) operationContext(ctx context.Context) (context.Context, error) {
	if e == nil {
		return nil, gorm.ErrInvalidDB
	}
	if ctx == nil {
		return nil, errors.New("query context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := e.context.Err(); err != nil {
		return nil, err
	}
	if e.context.Done() == nil || ctx.Done() == e.context.Done() {
		return ctx, nil
	}
	merged, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(e.context, func() { cancel(context.Cause(e.context)) })
	context.AfterFunc(merged, func() { stop() })
	return merged, nil
}

func (e *Execution) ORM(base *gorm.DB, ctx context.Context) (*gorm.DB, error) {
	ctx, err := e.operationContext(ctx)
	if err != nil {
		return nil, err
	}
	transaction, err := e.current()
	if err != nil {
		return nil, err
	}
	if base == nil {
		base = e.orm
	}
	pool, err := base.DB()
	if err != nil {
		return nil, err
	}
	if pool != e.pool {
		return nil, errors.New("repository and execution must use the same SQL pool")
	}
	if bound, exists := boundSQLTransaction(base.Statement.ConnPool); exists && (transaction == nil || bound != transaction.native) {
		return nil, gorm.ErrInvalidTransaction
	}
	session := base.WithContext(ctx)
	if transaction == nil {
		return session, nil
	}
	session, err = WithSQLTransaction(session, transaction.native)
	if err != nil {
		return nil, err
	}
	session = session.WithContext(context.WithValue(ctx, executionTransactionContextKey{}, transaction))
	guarded := &transactionPool{ConnPool: session.Statement.ConnPool, transaction: transaction}
	session.Config.ConnPool, session.Statement.ConnPool = guarded, guarded
	return session, nil
}

func (e *Execution) begin(manual bool, options *sql.TxOptions) (*Transaction, error) {
	if e == nil {
		return nil, gorm.ErrInvalidDB
	}
	if err := e.context.Err(); err != nil {
		return nil, err
	}
	e.mutex.Lock()
	if e.active != nil {
		e.mutex.Unlock()
		return nil, ErrTransactionActive
	}
	transaction := &Transaction{owner: e, manual: manual, pending: true}
	e.active, e.cleanup = transaction, nil
	e.mutex.Unlock()
	native, err := e.pool.BeginTx(e.context, options)
	transaction.mutex.Lock()
	transaction.native, transaction.pending = native, false
	transaction.mutex.Unlock()
	if err != nil {
		e.clear(transaction)
		return nil, err
	}
	if err := e.context.Err(); err != nil {
		rollback := transaction.rollback()
		e.clear(transaction)
		return nil, errors.Join(err, rollback)
	}
	return transaction, nil
}

func (e *Execution) clear(transaction *Transaction) {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	if e.active == transaction {
		e.active = nil
	}
}

// Transaction commits only after success. Cleanup runs for language exceptions
// and runtime panics too, preserving the original panic value unchanged.
func (e *Execution) Transaction(work func() error) error {
	return e.transaction(nil, work)
}

func (e *Execution) transaction(options *sql.TxOptions, work func() error) (err error) {
	if work == nil {
		return errors.New("transaction callback must not be nil")
	}
	transaction, err := e.begin(false, options)
	if err != nil {
		return err
	}
	defer e.clear(transaction)
	defer transaction.cleanup()
	if err = work(); err != nil {
		return errors.Join(err, e.context.Err(), transaction.rollback())
	}
	return transaction.commit()
}

func (e *Execution) SQLiteTransaction(work func(*sql.Tx) error) error {
	return e.SQLBatchTransaction("sqlite", work)
}

func (e *Execution) Dialect() string {
	if e == nil || e.orm == nil || e.orm.Dialector == nil {
		return ""
	}
	return e.orm.Dialector.Name()
}

// SQLBatchTransaction lets the generated checkpoint runner borrow the
// transaction used by scoped repositories. Execution owns its completion.
func (e *Execution) SQLBatchTransaction(backend string, work func(*sql.Tx) error) error {
	return e.sqlBatchTransaction(backend, false, work)
}

// SQLBatchReadTransaction keeps progress reads separate from any active write scope.
func (e *Execution) SQLBatchReadTransaction(backend string, work func(*sql.Tx) error) error {
	return e.sqlBatchTransaction(backend, true, work)
}

func (e *Execution) sqlBatchTransaction(backend string, readOnly bool, work func(*sql.Tx) error) error {
	dialect := e.Dialect()
	if dialect == "" {
		return gorm.ErrInvalidDB
	}
	// GORM uses the MySQL dialect for both MySQL and MariaDB connections.
	if backend == "mariadb" {
		backend = "mysql"
	}
	var options *sql.TxOptions
	switch backend {
	case "sqlite":
		if readOnly {
			options = &sql.TxOptions{ReadOnly: true}
		}
	case "postgres", "mysql":
		options = &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: readOnly}
	default:
		return errors.New("SQL batch requires sqlite, postgres, mysql, or mariadb")
	}
	if backend == "sqlite" && dialect != backend {
		return errors.New("resumable SQLite batches require a SQLite execution")
	}
	if backend == "postgres" && dialect != backend {
		return errors.New("resumable PostgreSQL batches require a PostgreSQL execution")
	}
	if dialect != backend {
		return errors.New("resumable MySQL-family batches require a MySQL or MariaDB execution")
	}
	if work == nil {
		return errors.New("SQL batch transaction callback must not be nil")
	}
	return e.transaction(options, func() error {
		transaction, err := e.current()
		if err != nil {
			return err
		}
		return work(transaction.native)
	})
}

// Manual is the owning scope for a manually completed transaction. Commit is
// immediate; an uncompleted successful callback becomes an error and rolls back.
func (e *Execution) Manual(work func(*Transaction) error) (err error) {
	if work == nil {
		return errors.New("manual transaction callback must not be nil")
	}
	transaction, err := e.begin(true, nil)
	if err != nil {
		return err
	}
	defer e.clear(transaction)
	defer transaction.cleanup()
	err = work(transaction)
	transaction.mutex.Lock()
	done, committed, completion := transaction.done, transaction.committed, transaction.completion
	transaction.mutex.Unlock()
	if !done {
		if err == nil {
			err = ErrUnfinishedTransaction
		}
		return errors.Join(err, e.context.Err(), transaction.rollback())
	}
	err = errors.Join(err, completion)
	if err != nil && committed {
		return errors.Join(ErrCommitted, err)
	}
	return err
}

func (e *Execution) AfterCommit(work func() error) error {
	if work == nil {
		return errors.New("after-commit callback must not be nil")
	}
	transaction, err := e.current()
	if err != nil {
		return err
	}
	if transaction == nil {
		return errors.New("after-commit callback requires an active transaction")
	}
	transaction.mutex.Lock()
	defer transaction.mutex.Unlock()
	if transaction.done {
		return ErrTransactionDone
	}
	transaction.events = append(transaction.events, work)
	return nil
}

// CleanupError reports a rollback error observed during panic cleanup without
// changing the original panic. Normal failure paths join rollback errors.
func (e *Execution) CleanupError() error { e.mutex.Lock(); defer e.mutex.Unlock(); return e.cleanup }

// Transaction is given only to a Manual callback. The managed path keeps its
// completion methods private to Execution.
type Transaction struct {
	owner          *Execution
	native         *sql.Tx
	manual         bool
	mutex          sync.Mutex
	operations     sync.RWMutex
	relationWrites sync.Mutex
	pending        bool
	done           bool
	committed      bool
	failure        error
	completion     error
	events         []func() error
}

func (t *Transaction) check() error {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	if t.done {
		return ErrTransactionDone
	}
	if t.pending {
		return errors.New("transaction initialization is in progress")
	}
	if t.failure != nil {
		return errors.Join(ErrRollbackOnly, t.failure)
	}
	return nil
}
func (t *Transaction) record(err error) {
	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, sql.ErrNoRows) {
		return
	}
	t.mutex.Lock()
	defer t.mutex.Unlock()
	if !t.done && t.failure == nil {
		t.failure = err
	}
}
func (t *Transaction) Commit() error {
	if !t.manual {
		return errors.New("managed transaction cannot be committed explicitly")
	}
	return t.commit()
}
func (t *Transaction) Rollback() error {
	if !t.manual {
		return errors.New("managed transaction cannot be rolled back explicitly")
	}
	return t.rollbackMode(true)
}

func (t *Transaction) commit() (err error) {
	defer func() {
		if err != nil && !errors.Is(err, ErrTransactionDone) {
			t.mutex.Lock()
			t.completion = err
			t.mutex.Unlock()
		}
	}()
	t.operations.Lock()
	t.mutex.Lock()
	if t.done {
		t.mutex.Unlock()
		t.operations.Unlock()
		return ErrTransactionDone
	}
	failure := t.failure
	t.mutex.Unlock()
	if err := t.owner.context.Err(); err != nil {
		failure = errors.Join(failure, err)
	}
	if failure != nil {
		t.operations.Unlock()
		return errors.Join(ErrRollbackOnly, failure, t.rollback())
	}
	err = t.native.Commit()
	t.mutex.Lock()
	t.done, t.committed = true, err == nil
	pending := t.events
	t.events = nil
	t.mutex.Unlock()
	t.operations.Unlock()
	if err != nil {
		return errors.Join(err, t.rollbackNative())
	}
	for _, deliver := range pending {
		if err := deliver(); err != nil {
			return errors.Join(ErrCommitted, ErrAfterCommit, err)
		}
	}
	return nil
}
func (t *Transaction) rollbackNative() error {
	err := t.native.Rollback()
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}
func (t *Transaction) rollback() error { return t.rollbackMode(false) }
func (t *Transaction) rollbackMode(strict bool) error {
	t.operations.Lock()
	defer t.operations.Unlock()
	t.mutex.Lock()
	if t.done {
		t.mutex.Unlock()
		if strict {
			return ErrTransactionDone
		}
		return nil
	}
	t.done, t.events = true, nil
	t.mutex.Unlock()
	err := t.rollbackNative()
	if err != nil {
		t.mutex.Lock()
		t.completion = err
		t.mutex.Unlock()
	}
	return err
}
func (t *Transaction) cleanup() {
	if err := t.rollback(); err != nil {
		t.owner.mutex.Lock()
		t.owner.cleanup = err
		t.owner.mutex.Unlock()
	}
}

// Query methods cannot commit or roll back the transaction. Retained ORM
// handles remain tied to the completed SQL transaction rather than the pool.
type transactionPool struct {
	gorm.ConnPool
	transaction *Transaction
}

func (p *transactionPool) enter() error {
	p.transaction.operations.RLock()
	if err := p.transaction.check(); err != nil {
		p.transaction.operations.RUnlock()
		return err
	}
	return nil
}
func (p *transactionPool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.transaction.operations.RUnlock()
	result, err := p.ConnPool.ExecContext(ctx, query, args...)
	p.transaction.record(err)
	return result, err
}
func (p *transactionPool) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.transaction.operations.RUnlock()
	rows, err := p.ConnPool.QueryContext(ctx, query, args...)
	p.transaction.record(err)
	return rows, err
}
func (p *transactionPool) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.transaction.operations.RUnlock()
	stmt, err := p.ConnPool.PrepareContext(ctx, query)
	p.transaction.record(err)
	return stmt, err
}

func (p *transactionPool) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if err := p.enter(); err != nil {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		return p.ConnPool.QueryRowContext(canceled, query, args...)
	}
	defer p.transaction.operations.RUnlock()
	row := p.ConnPool.QueryRowContext(ctx, query, args...)
	p.transaction.record(row.Err())
	return row
}

func (e *Execution) Context() context.Context { return e.context }

func (p *transactionPool) GetDBConn() (*sql.DB, error) {
	if p.transaction != nil {
		return p.transaction.owner.pool, nil
	}
	if pool, ok := p.ConnPool.(*sql.DB); ok {
		return pool, nil
	}
	return nil, gorm.ErrInvalidDB
}

// Follow prepared-statement wrappers too: a scoped or explicit transaction
// must never be treated as a plain pool when creating/binding another scope.
func boundSQLTransaction(pool gorm.ConnPool) (*sql.Tx, bool) {
	switch current := pool.(type) {
	case *sql.Tx:
		return current, true
	case *transactionPool:
		return current.transaction.native, true
	case *gorm.PreparedStmtDB:
		return boundSQLTransaction(current.ConnPool)
	case *gorm.PreparedStmtTX:
		return boundSQLTransaction(current.Tx)
	case gorm.TxCommitter:
		return nil, true
	default:
		return nil, false
	}
}

// ErrOptimisticConflict denotes an atomic version predicate that did not match.
// This includes deleted rows; callers never need a second, racy existence query.
var ErrOptimisticConflict = errors.New("optimistic concurrency conflict")

// OptimisticConflict also poisons a managed execution, so catching the error
// cannot commit earlier writes from a failed optimistic unit of work.
func OptimisticConflict(db *gorm.DB) error {
	if db != nil && db.Statement != nil && db.Statement.Context != nil {
		if transaction, ok := db.Statement.Context.Value(executionTransactionContextKey{}).(*Transaction); ok {
			transaction.record(ErrOptimisticConflict)
		}
	}
	return ErrOptimisticConflict
}
