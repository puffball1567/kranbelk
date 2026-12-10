package kranbelkgorm

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
)

type initializationKey struct{}
type contextConnector struct {
	started chan context.Context
	block   bool
}

func (c contextConnector) Connect(context.Context) (driver.Conn, error) {
	return contextConnection{c}, nil
}
func (c contextConnector) Driver() driver.Driver { return contextDriver{c} }

type contextDriver struct{ connector contextConnector }

func (d contextDriver) Open(string) (driver.Conn, error) {
	return d.connector.Connect(context.Background())
}

type contextConnection struct{ connector contextConnector }

func (contextConnection) Close() error              { return nil }
func (contextConnection) Begin() (driver.Tx, error) { return nil, errors.New("unexpected begin") }
func (contextConnection) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (c contextConnection) QueryContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	c.connector.started <- ctx
	if c.connector.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &probeRows{version: "3.47.0"}, nil
}
func (contextConnection) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return driver.RowsAffected(1), nil
}

func TestOpenContextBoundsDialectInitialization(t *testing.T) {
	for _, backend := range []string{"sqlite", "mysql", "mariadb"} {
		t.Run(backend, func(t *testing.T) {
			started := make(chan context.Context, 1)
			pool := sql.OpenDB(contextConnector{started: started, block: true})
			defer pool.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			finished := make(chan error, 1)
			go func() { _, err := OpenContext(ctx, pool, backend); finished <- err }()
			select {
			case observed := <-started:
				if observed != ctx {
					t.Fatal("dialect ignored startup context")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("initialization query did not start")
			}
			cancel()
			select {
			case err := <-finished:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("initialization did not stop")
			}
			if err := pool.PingContext(context.Background()); err != nil {
				t.Fatal("failed initialization closed caller pool", err)
			}
		})
	}
}

func TestOpenContextDoesNotRetainStartupContext(t *testing.T) {
	started := make(chan context.Context, 1)
	pool := sql.OpenDB(contextConnector{started: started})
	defer pool.Close()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), initializationKey{}, "startup"))
	orm, err := OpenContext(ctx, pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if observed := <-started; observed.Value(initializationKey{}) != "startup" {
		t.Fatal("startup values lost")
	}
	cancel()
	if orm.Config.ConnPool != pool || orm.Statement.ConnPool != pool {
		t.Fatal("initialization wrapper escaped")
	}
	if err := orm.WithContext(context.Background()).Exec("UPDATE still_open SET value=1").Error; err != nil {
		t.Fatal(err)
	}
	owned, err := orm.DB()
	if err != nil || owned != pool {
		t.Fatal("caller pool identity lost", err)
	}
	if _, err := WithSQLTransaction(orm.Session(&gorm.Session{}), nil); !errors.Is(err, gorm.ErrInvalidTransaction) {
		t.Fatal(err)
	}
}

func TestOpenContextRejectsInvalidContext(t *testing.T) {
	if _, err := OpenContext(nil, nil, "postgres"); err == nil {
		t.Fatal("nil context accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := OpenContext(ctx, nil, "postgres"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
