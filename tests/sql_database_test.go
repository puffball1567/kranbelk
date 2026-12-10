package kranbelk

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sqlProbeState struct {
	mutex                                             sync.Mutex
	ping, begin, exec, commit, rollback, close        int
	pingError, beginError, commitError, rollbackError error
	execError                                         error
	queryError                                        error
	query                                             func(string, []driver.NamedValue) (driver.Rows, error)
	failQueryPrefix                                   string
	observedContext                                   context.Context
	isolation                                         driver.IsolationLevel
	readOnly                                          bool
	queries                                           []string
	source                                            string
	afterBegin                                        func()
}
type sqlProbeDriver struct{ state *sqlProbeState }
type sqlProbeConn struct {
	state  *sqlProbeState
	source string
}
type sqlProbeTx struct{ state *sqlProbeState }
type sqlProbeRows struct {
	value string
	read  bool
}

var sqlProbeNumber atomic.Int64

func registerSQLProbe() (string, *sqlProbeState) {
	name := fmt.Sprintf("kranbelk-probe-%d", sqlProbeNumber.Add(1))
	state := &sqlProbeState{}
	sql.Register(name, &sqlProbeDriver{state: state})
	return name, state
}
func (d *sqlProbeDriver) Open(source string) (driver.Conn, error) {
	d.state.mutex.Lock()
	d.state.source = source
	d.state.mutex.Unlock()
	return &sqlProbeConn{state: d.state, source: source}, nil
}
func (r *sqlProbeRows) Columns() []string { return []string{"database"} }
func (r *sqlProbeRows) Close() error      { return nil }
func (r *sqlProbeRows) Next(dest []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read = true
	dest[0] = r.value
	return nil
}
func (c *sqlProbeConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.state.query != nil {
		return c.state.query(query, args)
	}
	if c.state.queryError != nil {
		return nil, c.state.queryError
	}
	if query != "SELECT current_database()" && query != "SELECT DATABASE()" {
		return nil, errors.New("probe query unsupported")
	}
	return &sqlProbeRows{value: strings.TrimPrefix(c.source, "test-source-")}, nil
}
func (c *sqlProbeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("probe does not prepare")
}
func (c *sqlProbeConn) Close() error {
	c.state.mutex.Lock()
	defer c.state.mutex.Unlock()
	c.state.close++
	return nil
}
func (c *sqlProbeConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c *sqlProbeConn) Ping(ctx context.Context) error {
	c.state.mutex.Lock()
	defer c.state.mutex.Unlock()
	c.state.ping++
	c.state.observedContext = ctx
	return c.state.pingError
}
func (c *sqlProbeConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	c.state.mutex.Lock()
	c.state.begin++
	c.state.observedContext = ctx
	c.state.isolation = options.Isolation
	c.state.readOnly = options.ReadOnly
	failure, hook := c.state.beginError, c.state.afterBegin
	c.state.mutex.Unlock()
	if failure != nil {
		return nil, failure
	}
	if hook != nil {
		hook()
	}
	return &sqlProbeTx{state: c.state}, nil
}
func (c *sqlProbeConn) ExecContext(ctx context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.state.mutex.Lock()
	defer c.state.mutex.Unlock()
	c.state.exec++
	c.state.queries = append(c.state.queries, query)
	c.state.observedContext = ctx
	if query == "FAIL" {
		return nil, errors.New("driver execution failed")
	}
	if c.state.execError != nil && strings.HasPrefix(query, c.state.failQueryPrefix) {
		return nil, c.state.execError
	}
	return driver.RowsAffected(1), nil
}
func (x *sqlProbeTx) Commit() error {
	x.state.mutex.Lock()
	defer x.state.mutex.Unlock()
	x.state.commit++
	return x.state.commitError
}
func (x *sqlProbeTx) Rollback() error {
	x.state.mutex.Lock()
	defer x.state.mutex.Unlock()
	x.state.rollback++
	return x.state.rollbackError
}

func TestSQLDatabaseOpenOwnershipAndValidation(t *testing.T) {
	name, state := registerSQLProbe()
	if _, e := openSQLDatabase(nil, name, ""); e == nil {
		t.Fatal("nil context")
	}
	for _, driverName := range []string{"", " ", " leading", "trailing "} {
		if _, e := openSQLDatabase(context.Background(), driverName, ""); e == nil {
			t.Fatal(driverName)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := openSQLDatabase(ctx, name, ""); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e := openSQLDatabase(context.Background(), "missing-kranbelk-driver", ""); e == nil {
		t.Fatal("unregistered driver accepted")
	}
	state.pingError = errors.New("startup ping failed")
	if _, e := openSQLDatabase(context.Background(), name, ""); !errors.Is(e, state.pingError) {
		t.Fatal(e)
	}
	if state.ping != 1 || state.close != 1 {
		t.Fatal("failed startup did not close pool", state)
	}
	state.pingError = nil
	value := context.WithValue(context.Background(), "probe", "startup")
	db, e := openSQLDatabase(value, name, "")
	if e != nil {
		t.Fatal(e)
	}
	if state.ping != 2 || state.observedContext.Value("probe") != "startup" {
		t.Fatal("startup context not forwarded")
	}
	pool, e := db.Native()
	if e != nil || pool == nil {
		t.Fatal(pool, e)
	}
	if e := db.Close(); e != nil {
		t.Fatal(e)
	}
	if e := db.Close(); e != nil {
		t.Fatal(e)
	}
	if state.close != 2 {
		t.Fatal("pool not closed exactly once", state.close)
	}
	if _, e := db.Native(); e == nil {
		t.Fatal("closed native access")
	}
	if e := db.WithTransaction(context.Background(), nil, func(*sql.Tx) error { t.Fatal("callback after close"); return nil }); e == nil {
		t.Fatal("transaction after close")
	}
	bad := NewSQLDatabase(nil)
	if _, e := bad.Native(); e == nil {
		t.Fatal("nil native pool")
	}
	if e := bad.Close(); e == nil {
		t.Fatal("nil pool close")
	}
}

func TestSQLPoolOptionsValidationAndLimits(t *testing.T) {
	name, state := registerSQLProbe()
	defaults := defaultSQLPoolOptions()
	if defaults.MaxOpenConns != 10 || defaults.MaxIdleConns != 5 || defaults.ConnMaxLifetime != 30*time.Minute || defaults.ConnMaxIdleTime != 5*time.Minute {
		t.Fatal("unexpected SQL pool defaults", defaults)
	}
	invalid := []SQLPoolOptions{
		{MaxOpenConns: 0},
		{MaxOpenConns: 2, MaxIdleConns: -1},
		{MaxOpenConns: 2, MaxIdleConns: 3},
		{MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: -time.Second},
		{MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxIdleTime: -time.Second},
	}
	for _, options := range invalid {
		if _, e := openSQLDatabaseWithOptions(context.Background(), name, "", options); e == nil {
			t.Fatal("invalid pool options accepted", options)
		}
	}
	if state.ping != 0 {
		t.Fatal("invalid pool options opened a connection")
	}
	options := SQLPoolOptions{MaxOpenConns: 1, MaxIdleConns: 0, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Second}
	db, e := openSQLDatabaseWithOptions(context.Background(), name, "", options)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	pool, e := db.Native()
	if e != nil || pool.Stats().MaxOpenConnections != 1 || pool.Stats().Idle != 0 {
		t.Fatal("pool options were not applied before ping", pool.Stats(), e)
	}
	conn, e := pool.Conn(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	blocked, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if another, e := pool.Conn(blocked); !errors.Is(e, context.DeadlineExceeded) {
		if another != nil {
			another.Close()
		}
		t.Fatal("second connection bypassed limit", e)
	}
	if e := conn.Close(); e != nil {
		t.Fatal(e)
	}
}

func TestSQLDatabaseProviderPoolOptions(t *testing.T) {
	name, state := registerSQLProbe()
	kernel := createKernel(createApplication())
	key := ServiceKey[*SQLDatabase]{Name: "db"}
	invalid := SQLPoolOptions{MaxOpenConns: 1, MaxIdleConns: 2}
	if e := installSQLDatabaseWithOptions(kernel, "database", key, name, "", invalid); e == nil {
		t.Fatal("invalid provider options accepted")
	}
	valid := SQLPoolOptions{MaxOpenConns: 2, MaxIdleConns: 1}
	if e := installSQLDatabaseWithOptions(kernel, "database", key, name, "", valid); e != nil {
		t.Fatal("invalid options registered the provider", e)
	}
	if _, e := kernel.Start(context.Background(), time.Second); e != nil {
		t.Fatal(e)
	}
	resolver, e := kernel.Services().Resolver()
	if e != nil {
		t.Fatal(e)
	}
	db, e := testServiceResolverGet(resolver, key)
	if e != nil {
		t.Fatal(e)
	}
	pool, e := db.Native()
	if e != nil || pool.Stats().MaxOpenConnections != 2 || state.ping != 1 {
		t.Fatal("provider did not apply pool options", pool.Stats(), state, e)
	}
	if e := kernel.Shutdown(context.Background()); e != nil {
		t.Fatal(e)
	}
}

func TestSQLDatabaseTransactionOutcomes(t *testing.T) {
	name, state := registerSQLProbe()
	db, e := openSQLDatabase(context.Background(), name, "")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e := db.WithTransaction(nil, nil, func(*sql.Tx) error { return nil }); e == nil {
		t.Fatal("nil context")
	}
	if e := db.WithTransaction(context.Background(), nil, nil); e == nil {
		t.Fatal("nil callback")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := db.WithTransaction(ctx, nil, func(*sql.Tx) error { t.Fatal("canceled callback"); return nil }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if state.begin != 0 {
		t.Fatal("canceled before begin")
	}
	state.beginError = errors.New("begin failed")
	if e := db.WithTransaction(context.Background(), nil, func(*sql.Tx) error { t.Fatal("callback after begin failure"); return nil }); !errors.Is(e, state.beginError) {
		t.Fatal(e)
	}
	state.beginError = nil
	value := context.WithValue(context.Background(), "probe", "request")
	if e := db.WithTransaction(value, &sql.TxOptions{ReadOnly: false}, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(value, "INSERT INTO notes(id,title) VALUES(?,?)", int64(1), "one")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if state.commit != 1 || state.rollback != 0 || state.exec != 1 || state.observedContext.Value("probe") != "request" {
		t.Fatal("transaction not committed with context", state)
	}
	workError := errors.New("repository failed")
	if e := db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		if _, e := tx.ExecContext(context.Background(), "UPDATE notes SET title=? WHERE id=?", "two", int64(1)); e != nil {
			return e
		}
		return workError
	}); !errors.Is(e, workError) {
		t.Fatal(e)
	}
	if state.commit != 1 || state.rollback != 1 {
		t.Fatal("failed work was not rolled back")
	}
	state.rollbackError = errors.New("rollback failed")
	if e := db.WithTransaction(context.Background(), nil, func(*sql.Tx) error { return workError }); !errors.Is(e, workError) || !errors.Is(e, state.rollbackError) {
		t.Fatal(e)
	}
	state.rollbackError = nil
	state.commitError = errors.New("commit failed")
	if e := db.WithTransaction(context.Background(), nil, func(*sql.Tx) error { return nil }); !errors.Is(e, state.commitError) {
		t.Fatal(e)
	}
	if state.commit != 2 || state.rollback != 2 {
		t.Fatal("failed commit outcome", state)
	}
}

func TestSQLDatabaseTransactionCancellationAndPanic(t *testing.T) {
	name, state := registerSQLProbe()
	db, e := openSQLDatabase(context.Background(), name, "")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	justBegun, cancelBegin := context.WithCancel(context.Background())
	state.afterBegin = cancelBegin
	e = db.WithTransaction(justBegun, nil, func(*sql.Tx) error { t.Fatal("callback after begin cancellation"); return nil })
	state.afterBegin = nil
	if !errors.Is(e, context.Canceled) || state.commit != 0 {
		t.Fatal("canceled begin committed", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e = db.WithTransaction(ctx, nil, func(*sql.Tx) error { cancel(); return nil })
	if !errors.Is(e, context.Canceled) || state.commit != 0 {
		t.Fatal("canceled work committed", e)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("callback panic did not propagate")
		}
		deadline := time.After(time.Second)
		for {
			state.mutex.Lock()
			count := state.rollback
			state.mutex.Unlock()
			if count >= 2 {
				return
			}
			select {
			case <-deadline:
				t.Fatal("panic did not roll back")
			case <-time.After(time.Millisecond):
			}
		}
	}()
	_ = db.WithTransaction(context.Background(), nil, func(*sql.Tx) error { panic("callback panic") })
}

func TestSQLDatabaseRollbackTransaction(t *testing.T) {
	name, state := registerSQLProbe()
	db, e := openSQLDatabase(context.Background(), name, "")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e := db.WithRollbackTransaction(nil, nil, func(*sql.Tx) error { t.Fatal("nil-context callback"); return nil }); e == nil {
		t.Fatal("nil context accepted")
	}
	if e := db.WithRollbackTransaction(context.Background(), nil, nil); e == nil {
		t.Fatal("nil callback accepted")
	}
	preCanceled, cancel := context.WithCancel(context.Background())
	cancel()
	if e := db.WithRollbackTransaction(preCanceled, nil, func(*sql.Tx) error { t.Fatal("canceled callback"); return nil }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if state.begin != 0 {
		t.Fatal("canceled context began a transaction")
	}
	state.beginError = errors.New("begin failed")
	if e := db.WithRollbackTransaction(context.Background(), nil, func(*sql.Tx) error { t.Fatal("begin-failure callback"); return nil }); !errors.Is(e, state.beginError) {
		t.Fatal(e)
	}
	state.beginError = nil
	request := context.WithValue(context.Background(), "probe", "isolated")
	if e := db.WithRollbackTransaction(request, nil, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(request, "INSERT isolated")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if state.begin != 2 || state.rollback != 1 || state.commit != 0 || state.observedContext.Value("probe") != "isolated" {
		t.Fatal("successful isolated work committed or lost its context", state)
	}
	workError := errors.New("isolated callback failed")
	if e := db.WithRollbackTransaction(context.Background(), nil, func(*sql.Tx) error { return workError }); !errors.Is(e, workError) {
		t.Fatal(e)
	}
	if state.rollback != 2 || state.commit != 0 {
		t.Fatal("failed isolated work was not rolled back", state)
	}
	state.rollbackError = errors.New("rollback failed")
	if e := db.WithRollbackTransaction(context.Background(), nil, func(*sql.Tx) error { return workError }); !errors.Is(e, workError) || !errors.Is(e, state.rollbackError) {
		t.Fatal("callback and rollback failure were not retained", e)
	}
	if e := db.WithRollbackTransaction(context.Background(), nil, func(*sql.Tx) error { return nil }); !errors.Is(e, state.rollbackError) {
		t.Fatal("successful callback hid rollback failure", e)
	}
	state.rollbackError = nil
	if e := db.WithRollbackTransaction(context.Background(), nil, func(tx *sql.Tx) error { return tx.Commit() }); !errors.Is(e, sql.ErrTxDone) {
		t.Fatal("callback commit was not detected", e)
	}
	ctx, cancelDuringWork := context.WithCancel(context.Background())
	if e := db.WithRollbackTransaction(ctx, nil, func(*sql.Tx) error { cancelDuringWork(); return nil }); !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation was not returned", e)
	}
	if e := db.Close(); e != nil {
		t.Fatal(e)
	}
	if e := db.WithRollbackTransaction(context.Background(), nil, func(*sql.Tx) error { t.Fatal("closed callback"); return nil }); e == nil {
		t.Fatal("closed database began a transaction")
	}
}

func TestSQLDatabaseRollbackTransactionPanic(t *testing.T) {
	name, state := registerSQLProbe()
	db, e := openSQLDatabase(context.Background(), name, "")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	defer func() {
		if recover() == nil {
			t.Fatal("callback panic did not propagate")
		}
		if state.rollback != 1 || state.commit != 0 {
			t.Fatal("callback panic did not roll back", state)
		}
	}()
	_ = db.WithRollbackTransaction(context.Background(), nil, func(*sql.Tx) error { panic("isolated callback panic") })
}

func TestSQLDatabaseRollbackTransactionCanceledAfterBegin(t *testing.T) {
	name, state := registerSQLProbe()
	db, e := openSQLDatabase(context.Background(), name, "")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	state.afterBegin = cancel
	if e := db.WithRollbackTransaction(ctx, nil, func(*sql.Tx) error { t.Fatal("callback after begin cancellation"); return nil }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if state.commit != 0 {
		t.Fatal("canceled isolated work committed")
	}
}

func TestSQLDatabaseProviderHTTPContextAndShutdown(t *testing.T) {
	name, state := registerSQLProbe()
	key := ServiceKey[*SQLDatabase]{Name: "db"}
	kernel := createKernel(createApplication())
	if e := installSQLDatabase(kernel, "database", key, name, ""); e != nil {
		t.Fatal(e)
	}
	if e := kernel.Add(ServiceProvider{
		Name: "routes",
		Boot: func(a *Application, _ *ServiceResolver, _ context.Context) error {
			a.OnError(func(c *Context, _ error) { c.Text(503, "database unavailable") })
			a.PostResult("/notes", func(c *Context) error {
				services, e := c.Services()
				if e != nil {
					return e
				}
				owned, e := testServiceResolverGet(services, key)
				if e != nil {
					return e
				}
				e = owned.WithTransaction(c.RequestContext(), nil, func(tx *sql.Tx) error {
					query := "INSERT INTO notes(id,title) VALUES(?,?)"
					if c.Native().Request.URL.Query().Has("fail") {
						query = "FAIL"
					}
					_, e := tx.ExecContext(c.RequestContext(), query, int64(2), "from-http")
					return e
				})
				if e != nil {
					return e
				}
				c.Status(204)
				return nil
			})
			return nil
		},
	}); e != nil {
		t.Fatal(e)
	}
	app, e := kernel.Start(context.WithValue(context.Background(), "probe", "startup"), time.Second)
	if e != nil {
		t.Fatal(e)
	}
	if state.ping != 1 || state.observedContext.Value("probe") != "startup" {
		t.Fatal("startup context was not used to ping")
	}
	resolver, e := kernel.Services().Resolver()
	if e != nil {
		t.Fatal(e)
	}
	db, e := testServiceResolverGet(resolver, key)
	if e != nil {
		t.Fatal(e)
	}
	request := httptest.NewRequest("POST", "/notes", nil)
	request = request.WithContext(context.WithValue(request.Context(), "probe", "from-http"))
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	if response.Code != 204 || state.commit != 1 || state.observedContext.Value("probe") != "from-http" {
		t.Fatal(response.Code, state)
	}
	failed := httptest.NewRecorder()
	app.Native().ServeHTTP(failed, httptest.NewRequest("POST", "/notes?fail=1", nil))
	if failed.Code != 503 || failed.Body.String() != "database unavailable" || state.commit != 1 || state.rollback != 1 {
		t.Fatal("execution failure changed the response or committed", failed.Code, failed.Body.String(), state)
	}
	state.commitError = errors.New("private commit failure")
	commitFailed := httptest.NewRecorder()
	app.Native().ServeHTTP(commitFailed, httptest.NewRequest("POST", "/notes", nil))
	if commitFailed.Code != 503 || strings.Contains(commitFailed.Body.String(), "private") || state.commit != 2 {
		t.Fatal("commit failure produced a success or leaked details", commitFailed.Code, commitFailed.Body.String())
	}
	if e := kernel.Shutdown(context.Background()); e != nil {
		t.Fatal(e)
	}
	if state.close != 1 {
		t.Fatal("provider did not close pool")
	}
	if _, e := db.Native(); e == nil {
		t.Fatal("closed provider pool still available")
	}
}

func TestSQLDatabasePrepareOrderAndFailureCleanup(t *testing.T) {
	name, state := registerSQLProbe()
	key := ServiceKey[*SQLDatabase]{Name: "db"}
	if e := installSQLDatabase(nil, "database", key, name, ""); e == nil {
		t.Fatal("nil kernel")
	}
	kernel := createKernel(createApplication())
	if e := installSQLDatabase(kernel, "database", key, name, ""); e != nil {
		t.Fatal(e)
	}
	if e := kernel.AddPrepared(ServiceProvider{Name: "database"}, func(context.Context) error { t.Fatal("duplicate preparation ran"); return nil }); e == nil {
		t.Fatal("duplicate provider with preparation")
	}
	preparationFailure := errors.New("prepare failed")
	var phases []string
	if e := kernel.AddPrepared(ServiceProvider{
		Name: "dependent",
		Register: func(c *Container) error {
			phases = append(phases, "register")
			return testContainerSingleton(c, ServiceKey[string]{Name: "dependent"}, []string{key.Name}, func(r *ServiceResolver) (string, error) {
				phases = append(phases, "warmup")
				if _, e := testServiceResolverGet(r, key); e != nil {
					return "", e
				}
				return "ready", nil
			})
		},
		Boot: func(*Application, *ServiceResolver, context.Context) error {
			phases = append(phases, "boot")
			return nil
		},
		Shutdown: func(context.Context) error { phases = append(phases, "shutdown"); return nil },
	}, func(context.Context) error { phases = append(phases, "prepare"); return preparationFailure }); e != nil {
		t.Fatal(e)
	}
	if _, e := kernel.Start(context.Background(), time.Second); !errors.Is(e, preparationFailure) {
		t.Fatal(e)
	}
	if len(phases) != 3 || phases[0] != "register" || phases[1] != "prepare" || phases[2] != "shutdown" || state.ping != 1 || state.close != 1 {
		t.Fatal("prepare failure did not precede warmup or close pool", phases, state)
	}

	// All registrations and preparations finish before singleton warmup and boot.
	name, state = registerSQLProbe()
	kernel = createKernel(createApplication())
	key = ServiceKey[*SQLDatabase]{Name: "other-db"}
	if e := installSQLDatabase(kernel, "database", key, name, ""); e != nil {
		t.Fatal(e)
	}
	phases = nil
	if e := kernel.AddPrepared(ServiceProvider{
		Name: "dependent",
		Register: func(c *Container) error {
			phases = append(phases, "register")
			return testContainerSingleton(c, ServiceKey[string]{Name: "dependent"}, []string{key.Name}, func(r *ServiceResolver) (string, error) {
				phases = append(phases, "warmup")
				if _, e := testServiceResolverGet(r, key); e != nil {
					return "", e
				}
				return "ready", nil
			})
		},
		Boot: func(*Application, *ServiceResolver, context.Context) error {
			phases = append(phases, "boot")
			return nil
		},
	}, func(context.Context) error {
		phases = append(phases, "prepare")
		if state.ping != 1 {
			return errors.New("database not prepared")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if _, e := kernel.Start(context.Background(), time.Second); e != nil {
		t.Fatal(e)
	}
	if len(phases) != 4 || phases[0] != "register" || phases[1] != "prepare" || phases[2] != "warmup" || phases[3] != "boot" {
		t.Fatal(phases)
	}
	if e := kernel.Shutdown(context.Background()); e != nil || state.close != 1 {
		t.Fatal(e, state.close)
	}
	if e := kernel.AddPrepared(ServiceProvider{Name: "late"}, func(context.Context) error { return nil }); e == nil {
		t.Fatal("late preparation registered")
	}
}

func TestSQLMissingTransactionCallbacksRejectBeforePoolAccess(t *testing.T) {
	db := NewSQLDatabase(nil)
	for _, operation := range []struct {
		name    string
		run     func(context.Context) error
		message string
	}{
		{"transaction", func(ctx context.Context) error { return db.WithTransaction(ctx, nil, nil) }, "SQL transaction callback must not be nil"},
		{"rollback", func(ctx context.Context) error { return db.WithRollbackTransaction(ctx, nil, nil) }, "SQL transaction callback must not be nil"},
		{"events", func(ctx context.Context) error { return db.WithTransactionEvents(ctx, nil, nil) }, "SQL transaction events callback must not be nil"},
	} {
		t.Run(operation.name, func(t *testing.T) {
			if err := operation.run(context.Background()); err == nil || err.Error() != operation.message {
				t.Fatal("pool access preceded callback rejection", err)
			}
		})
	}
	// Preserve the established context-first order on the two direct work APIs.
	for _, operation := range []func(context.Context) error{
		func(ctx context.Context) error { return db.WithTransaction(ctx, nil, nil) },
		func(ctx context.Context) error { return db.WithRollbackTransaction(ctx, nil, nil) },
	} {
		if err := operation(nil); err == nil || err.Error() != "SQL transaction context must not be nil" {
			t.Fatal("nil context validation order changed", err)
		}
	}
}
