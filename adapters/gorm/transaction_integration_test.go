package kranbelkgorm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"
)

type sharedTransactionRecord struct {
	ID    int64 `gorm:"primaryKey;autoIncrement:false"`
	Label string
}

// Uses a disposable database when explicitly configured. No Kinmokusei source
// or generated framework package is involved in this integration test.
func TestWithSQLTransactionRealDatabase(t *testing.T) {
	backend := os.Getenv("KRANBELK_GORM_SQL_TX_TEST_BACKEND")
	dsn := os.Getenv("KRANBELK_GORM_SQL_TX_TEST_DSN")
	if backend == "" && dsn == "" {
		t.Skip("set KRANBELK_GORM_SQL_TX_TEST_BACKEND and KRANBELK_GORM_SQL_TX_TEST_DSN for a disposable database")
	}
	var driver string
	switch backend {
	case "postgres":
		driver = "pgx"
	case "mariadb", "mysql":
		driver = "mysql"
	default:
		t.Fatal("test backend must be postgres, mariadb, or mysql")
	}
	if dsn == "" {
		t.Fatal("test database DSN is missing")
	}
	pool, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := pool.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	testSharedSQLTransactions(t, pool, backend, ctx)
}

func testSharedSQLTransactions(t *testing.T, pool *sql.DB, backend string, ctx context.Context) {
	t.Helper()
	quote, insert := "`", "VALUES (?, ?)"
	if backend == "postgres" {
		quote, insert = `"`, "VALUES ($1, $2)"
	}
	orm, err := Open(pool, backend)
	if err != nil {
		t.Fatal(err)
	}
	table := fmt.Sprintf("kranbelk_gorm_sql_tx_%d", time.Now().UnixNano())
	quoted := quote + table + quote
	if err := orm.WithContext(ctx).Table(table).AutoMigrate(&sharedTransactionRecord{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := orm.WithContext(cleanup).Migrator().DropTable(table); err != nil {
			t.Error("clean up test table:", err)
		}
	}()
	for _, prepared := range []bool{false, true} {
		for _, commit := range []bool{false, true} {
			t.Run(fmt.Sprintf("prepared=%t/commit=%t", prepared, commit), func(t *testing.T) {
				if _, err := pool.ExecContext(ctx, "DELETE FROM "+quoted); err != nil {
					t.Fatal(err)
				}
				tx, err := pool.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				base := orm.WithContext(ctx).Table(table)
				if prepared {
					base = base.Session(&gorm.Session{PrepareStmt: true})
				}
				bound, err := WithSQLTransaction(base, tx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO "+quoted+" (id, label) "+insert, 1, "direct SQL"); err != nil {
					t.Fatal(err)
				}
				if err := bound.Create(&sharedTransactionRecord{ID: 2, Label: "GORM"}).Error; err != nil {
					t.Fatal(err)
				}
				var inside, outside int64
				if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quoted).Scan(&inside); err != nil || inside != 2 {
					t.Fatalf("SQL transaction visibility = %d, %v", inside, err)
				}
				if err := bound.Count(&inside).Error; err != nil || inside != 2 {
					t.Fatalf("GORM transaction visibility = %d, %v", inside, err)
				}
				if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quoted).Scan(&outside); err != nil || outside != 0 {
					t.Fatalf("uncommitted writes escaped the transaction: %d, %v", outside, err)
				}
				var want int64
				if commit {
					want, err = 2, tx.Commit()
				} else {
					err = tx.Rollback()
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quoted).Scan(&outside); err != nil || outside != want {
					t.Fatalf("mixed writes after completion = %d, want %d, %v", outside, want, err)
				}
				if err := bound.Where("id = ?", 2).Update("label", "must not escape").Error; !errors.Is(err, sql.ErrTxDone) {
					t.Fatal("completed transaction fell back to the pool:", err)
				}
			})
		}
	}
}
