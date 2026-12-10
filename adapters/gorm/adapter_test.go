package kranbelkgorm

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"

	"gorm.io/gorm"
)

type probeConnector struct{ version string }

func (c probeConnector) Connect(context.Context) (driver.Conn, error) {
	return probeConn{version: c.version}, nil
}
func (c probeConnector) Driver() driver.Driver { return probeDriver{version: c.version} }

type probeDriver struct{ version string }

func (d probeDriver) Open(string) (driver.Conn, error) { return probeConn{version: d.version}, nil }

type probeConn struct{ version string }

func (probeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unexpected prepare") }
func (probeConn) Close() error                        { return nil }
func (probeConn) Begin() (driver.Tx, error)           { return nil, errors.New("unexpected transaction") }
func (c probeConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if query != "SELECT VERSION()" && query != "select sqlite_version()" {
		return nil, errors.New("unexpected query: " + query)
	}
	return &probeRows{version: c.version}, nil
}

type probeRows struct {
	version string
	read    bool
}

func (*probeRows) Columns() []string { return []string{"VERSION()"} }
func (*probeRows) Close() error      { return nil }
func (r *probeRows) Next(values []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read = true
	values[0] = r.version
	return nil
}

type probeModel struct {
	ID   uint64 `gorm:"primaryKey"`
	Name string
}

func TestOpenUsesCallerOwnedPoolAndDialect(t *testing.T) {
	for _, tc := range []struct {
		backend string
		version string
		quote   string
	}{
		{"postgres", "PostgreSQL 14", `"`},
		{"mariadb", "10.6.15-MariaDB", "`"},
		{"mysql", "8.0.36", "`"},
		{"sqlite", "3.47.0", "`"},
	} {
		t.Run(tc.backend, func(t *testing.T) {
			pool := sql.OpenDB(probeConnector{version: tc.version})
			defer pool.Close()
			orm, err := Open(pool, tc.backend)
			if err != nil {
				t.Fatal(err)
			}
			owned, err := orm.DB()
			if err != nil || owned != pool {
				t.Fatalf("GORM did not reuse the caller's pool: %p, %p, %v", owned, pool, err)
			}
			result := orm.Session(&gorm.Session{DryRun: true, SkipDefaultTransaction: true}).Create(&probeModel{Name: "Kinmokusei"})
			if result.Error != nil {
				t.Fatal(result.Error)
			}
			if got := result.Statement.SQL.String(); !strings.Contains(got, tc.quote+"probe_models"+tc.quote) || len(result.Statement.Vars) == 0 {
				t.Fatalf("unexpected dialect SQL: %s (%v)", got, result.Statement.Vars)
			}
			if err := pool.PingContext(context.Background()); err != nil {
				t.Fatal("adapter closed the shared pool:", err)
			}
		})
	}
}

func TestOpenRejectsMissingPoolAndUnknownBackend(t *testing.T) {
	if _, err := Open(nil, "postgres"); err == nil {
		t.Fatal("nil pool was accepted")
	}
	pool := sql.OpenDB(probeConnector{version: "8.0.36"})
	defer pool.Close()
	for _, backend := range []string{"", "sqlserver", "Postgres"} {
		if _, err := Open(pool, backend); err == nil {
			t.Fatal("unsupported backend was accepted", backend)
		}
	}
}
