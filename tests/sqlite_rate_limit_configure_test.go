package kranbelk

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSQLiteQuotaConfigurePinsWithoutConsumingOrPruning(t *testing.T) {
	f := newSQLiteQuota(t, 4)
	ctx := context.Background()
	other := reopenQuota(t, f)
	for _, store := range []*SQLiteRateLimitStore{f.store, other, f.store} {
		if err := store.Configure(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if rows, count := quotaCounts(t, f); rows != 0 || count != 0 {
		t.Fatal("startup consumed quota", rows, count)
	}
	var settings int
	if err := quotaPool(t, f).QueryRow("SELECT COUNT(*) FROM kranbelk_rate_limit_settings").Scan(&settings); err != nil || settings != 1 {
		t.Fatal("settings not pinned once", settings, err)
	}
	policy := RateLimitOptions{Namespace: "startup", Limit: 1, Window: time.Second}
	quotaDecision(t, f.store, policy, "subject", true, 0)
	if err := other.Configure(ctx); err != nil {
		t.Fatal(err)
	}
	quotaDecision(t, other, policy, "subject", false, time.Second)
	f.now.Add(int64(time.Second))
	if err := f.store.Configure(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, count := quotaCounts(t, f); rows != 1 || count != 1 {
		t.Fatal("configure cleaned buckets", rows, count)
	}
	for _, input := range []struct {
		capacity int
		secret   string
	}{{5, sqliteQuotaSecret}, {4, "different stable SQLite quota secret"}} {
		wrong, err := createSQLiteRateLimitStore(f.db, input.capacity, input.secret)
		if err != nil {
			t.Fatal(err)
		}
		if err := wrong.Configure(ctx); err == nil || !strings.Contains(err.Error(), "configuration conflicts") {
			t.Fatal("conflicting startup was accepted", err)
		}
	}
	if err := other.Configure(ctx); err != nil {
		t.Fatal("failed startup changed settings", err)
	}
	if rows, count := quotaCounts(t, f); rows != 1 || count != 1 {
		t.Fatal("conflicting startup changed budgets", rows, count)
	}
}

func TestSQLiteQuotaConfigureContextAndStorageFailures(t *testing.T) {
	f := newSQLiteQuota(t, 4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.store.Configure(nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := f.store.Configure(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation identity lost", err)
	}
	var settings int
	if err := quotaPool(t, f).QueryRow("SELECT COUNT(*) FROM kranbelk_rate_limit_settings").Scan(&settings); err != nil || settings != 0 {
		t.Fatal("canceled startup pinned settings", err)
	}
	for _, trigger := range []string{"ABORT,'unavailable'", "IGNORE"} {
		quotaSQL(t, f, "CREATE TRIGGER reject_settings BEFORE INSERT ON kranbelk_rate_limit_settings BEGIN SELECT RAISE("+trigger+"); END")
		if err := f.store.Configure(context.Background()); err == nil {
			t.Fatal("failed/suppressed configuration reported success", trigger)
		}
		quotaSQL(t, f, "DROP TRIGGER reject_settings")
	}
	if err := f.store.Configure(context.Background()); err != nil {
		t.Fatal(err)
	}
	quotaSQL(t, f, "UPDATE kranbelk_rate_limit_settings SET capacity=5")
	if err := f.store.Configure(context.Background()); err == nil {
		t.Fatal("changed settings accepted")
	}
	quotaSQL(t, f, "DROP TABLE kranbelk_rate_limit_settings")
	if err := f.store.Configure(context.Background()); err == nil {
		t.Fatal("missing schema accepted")
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Configure(context.Background()); err == nil {
		t.Fatal("closed database accepted")
	}
}
