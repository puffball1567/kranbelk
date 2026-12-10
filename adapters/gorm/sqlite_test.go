package kranbelkgorm

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

type sqliteAccount struct {
	ID     uint64 `gorm:"primaryKey"`
	Name   string `gorm:"uniqueIndex;not null"`
	Active bool
	Notes  []sqliteNote `gorm:"foreignKey:AccountID"`
}

type sqliteNote struct {
	ID        uint64 `gorm:"primaryKey"`
	AccountID uint64 `gorm:"not null;index"`
	Title     string
	Account   sqliteAccount `gorm:"foreignKey:AccountID;constraint:OnDelete:RESTRICT"`
}

func (sqliteAccount) TableName() string { return "gorm_test_accounts" }
func (sqliteNote) TableName() string    { return "gorm_test_notes" }

// Use the same pure-Go driver as the framework's SQLite example. Passing an
// existing pool must never cause the dialect to open its default sqlite3 driver.
func sqlitePool(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	pool, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	return pool
}

func sqliteDSN(t *testing.T) string {
	t.Helper()
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(t.TempDir(), "orm.db"))}
	options := url.Values{"_pragma": {"foreign_keys(1)", "busy_timeout(5000)", "journal_mode(WAL)"}}
	location.RawQuery = options.Encode()
	return location.String()
}

func TestSQLiteCRUDRelationsAndPersistence(t *testing.T) {
	dsn := sqliteDSN(t)
	pool := sqlitePool(t, dsn)
	orm, err := Open(pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	owned, err := orm.DB()
	if err != nil || owned != pool {
		t.Fatalf("SQLite dialect replaced the caller's pool: %p, %p, %v", owned, pool, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	orm = orm.WithContext(ctx)
	if err := AutoMigrateModel(orm, &sqliteAccount{}); err != nil {
		t.Fatal(err)
	}
	if err := AutoMigrateModel(orm, &sqliteNote{}); err != nil {
		t.Fatal(err)
	}
	account := sqliteAccount{Name: "Alice 日本語", Active: true}
	if err := CreateModel(orm, &account); err != nil || account.ID == 0 {
		t.Fatalf("create account = %+v, %v", account, err)
	}
	for _, title := range []string{"First", "Second", "Third"} {
		if err := CreateModel(orm, &sqliteNote{AccountID: account.ID, Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	var loaded sqliteAccount
	if err := FirstModel(orm.Preload("Notes", func(db *gorm.DB) *gorm.DB { return db.Order("id") }), &loaded, account.ID); err != nil {
		t.Fatal(err)
	}
	if loaded.Name != account.Name || len(loaded.Notes) != 3 || loaded.Notes[2].Title != "Third" {
		t.Fatalf("account round trip = %+v", loaded)
	}
	var page []sqliteNote
	if err := orm.Preload("Account").Order("id").Offset(1).Limit(1).Find(&page).Error; err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].Title != "Second" || page[0].Account.Name != account.Name {
		t.Fatalf("ordered page with belongs-to relation = %+v", page)
	}
	// Explicit field selection is required for zero values in GORM struct updates.
	// This exercises native GORM behavior, not a high-level Entity save contract.
	if err := orm.Model(&loaded).Select("name", "active").Updates(sqliteAccount{Name: "", Active: false}).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateModel(orm, &sqliteAccount{Name: ""}); err == nil {
		t.Fatal("unique constraint was ignored")
	}
	if err := CreateModel(orm, &sqliteNote{AccountID: account.ID + 1000, Title: "orphan"}); err == nil {
		t.Fatal("caller-configured foreign key enforcement was lost")
	}
	if err := orm.Delete(&sqliteNote{}, loaded.Notes[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	// A fresh caller-owned pool must see the file contents after reopening.
	reopened, err := Open(sqlitePool(t, dsn), "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	loaded = sqliteAccount{}
	if err := FirstModel(reopened.WithContext(ctx).Preload("Notes"), &loaded, account.ID); err != nil {
		t.Fatal(err)
	}
	if loaded.Name != "" || loaded.Active || len(loaded.Notes) != 2 {
		t.Fatalf("persisted zero-value update/delete = %+v", loaded)
	}
	var missing sqliteAccount
	if err := FirstModel(reopened.WithContext(ctx), &missing, account.ID+1000); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing record = %v", err)
	}
	if err := DropModelTable(reopened.WithContext(ctx), &sqliteNote{}); err != nil {
		t.Fatal(err)
	}
	if err := DropModelTable(reopened.WithContext(ctx), &sqliteAccount{}); err != nil {
		t.Fatal(err)
	}
}

func TestSQLiteSharedSQLTransactions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	testSharedSQLTransactions(t, sqlitePool(t, sqliteDSN(t)), "sqlite", ctx)
}

func TestSQLiteCancellationAndInitializationFailure(t *testing.T) {
	pool := sqlitePool(t, sqliteDSN(t))
	orm, err := Open(pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := AutoMigrateModel(orm, &probeModel{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := CreateModel(orm.WithContext(ctx), &probeModel{Name: "canceled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled write = %v", err)
	}
	var count int64
	if err := orm.Model(&probeModel{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("canceled write persisted: count=%d, %v", count, err)
	}
	if err := pool.Ping(); err != nil {
		t.Fatal("cancellation closed the caller's pool:", err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(pool, "sqlite"); err == nil {
		t.Fatal("closed pool accepted by SQLite initialization")
	}
}
