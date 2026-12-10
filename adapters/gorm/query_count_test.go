package kranbelkgorm

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type countMetric struct {
	ID      uint64
	Name    *string
	Total   uint64
	Active  bool
	Payload []byte
}

var metricFields = []ReadField{{"id", "ID"}, {"name", "Name"}, {"total", "Total"}, {"active", "Active"}, {"payload", "Payload"}}

func metricRows(t *testing.T) *gorm.DB {
	t.Helper()
	db := queryDB(t)
	if err := db.AutoMigrate(&countMetric{}); err != nil {
		t.Fatal(err)
	}
	empty, text := "", "金木犀' OR 1=1 --"
	rows := []countMetric{{}, {Name: &empty}, {Name: &empty}, {Name: &text, Active: true, Total: 1, Payload: []byte{65, 0, 66}}, {Name: &text, Active: true, Total: 1, Payload: []byte{65, 0, 66}}}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return db
}
func metricCount(t *testing.T, db *gorm.DB, plan *ReadQuery, field string, distinct bool) int64 {
	t.Helper()
	count, err := ReadCountValues(db, plan, metricFields, &countMetric{}, field, distinct)
	if err != nil {
		t.Fatal(err)
	}
	return count
}
func TestReadColumnCountsNullDuplicatesAndZeros(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	for _, tc := range []struct {
		field    string
		distinct bool
		want     int64
	}{{"id", false, 5}, {"name", false, 4}, {"name", true, 2}, {"total", false, 5}, {"total", true, 2}, {"active", false, 5}, {"active", true, 2}, {"payload", false, 2}, {"payload", true, 1}} {
		if got := metricCount(t, db, base, tc.field, tc.distinct); got != tc.want {
			t.Errorf("%s distinct=%v: got %d want %d", tc.field, tc.distinct, got, tc.want)
		}
	}
	if got := metricCount(t, db, readWhere(base, "active", "=", false), "name", true); got != 1 {
		t.Fatal("false/empty omitted", got)
	}
	if got := metricCount(t, db, ReadWhereNull(base, "name", false), "name", false); got != 0 {
		t.Fatal("all-NULL count", got)
	}
	if got := metricCount(t, db, readWhere(base, "id", "=", uint64(0)), "id", true); got != 0 {
		t.Fatal("empty count", got)
	}
	if got := metricCount(t, db, ReadOrderBy(base, "name", "desc"), "name", true); got != 2 {
		t.Fatal("ordering changed aggregate", got)
	}
}
func TestReadColumnCountsJoinSelfAndExistence(t *testing.T) {
	db, accounts, _ := relationRows(t)
	plan := ReadHas(ReadJoin(NewReadQuery(), "account", true), "account.notes", false, false)
	for _, tc := range []struct {
		field    string
		distinct bool
		want     int64
	}{{"account.id", false, 3}, {"Account.name", true, 2}, {"accountID", true, 2}} {
		got, err := ReadCountValues(db, plan, noteReadFields, &sqliteNote{}, tc.field, tc.distinct)
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	filtered := ReadWhereHas(plan, "account", readWhere(NewReadQuery(), "name", "=", accounts[0].Name), false, false)
	if got, err := ReadCountValues(db, filtered, noteReadFields, &sqliteNote{}, "account.id", false); err != nil || got != 2 {
		t.Fatal(got, err)
	}
	if err := db.AutoMigrate(&relatedTree{}); err != nil {
		t.Fatal(err)
	}
	root := relatedTree{Label: "root"}
	if err := db.Create(&root).Error; err != nil {
		t.Fatal(err)
	}
	children := []relatedTree{{Label: "a", ParentID: &root.ID}, {Label: "b", ParentID: &root.ID}, {Label: "orphan"}}
	if err := db.Create(&children).Error; err != nil {
		t.Fatal(err)
	}
	fields := []ReadField{{"id", "ID"}, {"label", "Label"}}
	for _, tc := range []struct {
		distinct bool
		want     int64
	}{{false, 2}, {true, 1}} {
		got, err := ReadCountValues(db.Table("related_trees AS kranbelk_related_1"), ReadJoin(NewReadQuery(), "parent", true), fields, &relatedTree{}, "parent.label", tc.distinct)
		if err != nil || got != tc.want {
			t.Fatal("nullable self join count", got, err)
		}
	}
}
func TestReadColumnCountsORMORBindingAndIsolation(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	scoped := db.Where("active = ?", true).Or("total = ?", uint64(1)).Order("id DESC")
	plan := ReadOrWhereSnapshot(readWhere(base, "active", "=", false), "name", "=", []byte(`"金木犀' OR 1=1 --"`), nil)
	if got := metricCount(t, scoped, plan, "name", false); got != 2 {
		t.Fatal("ORM restriction bypassed", got)
	}
	if _, ok := scoped.Statement.Clauses["ORDER BY"]; !ok {
		t.Fatal("aggregate deleted original ordering")
	}
	dry, err := applyReadQuery(db.Session(&gorm.Session{DryRun: true}), readWhere(base, "name", "=", "金木犀' OR 1=1 --"), metricFields, &countMetric{}, &readCountSpec{field: "name", distinct: true})
	if err != nil {
		t.Fatal(err)
	}
	var count struct{ Total int64 }
	result := dry.Find(&count)
	sql := result.Statement.SQL.String()
	if result.Error != nil || !strings.Contains(sql, "COUNT(DISTINCT") || strings.Contains(sql, "ORDER BY") || strings.Contains(sql, "金木犀") || len(result.Statement.Vars) != 1 {
		t.Fatal("unsafe/wrong aggregate SQL", sql, result.Statement.Vars, result.Error)
	}
	if base.nodes != 0 || base.parameters != 0 {
		t.Fatal("count mutated base query")
	}
}
func TestReadColumnCountsRejectInvalidBeforeSQL(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("column-count:validation", func(*gorm.DB) { calls++ })
	for _, field := range []string{"", "*", "COUNT(*)", "name;DROP TABLE users", "missing", "account.name", strings.Repeat("n", 129)} {
		if _, err := ReadCountValues(db, base, metricFields, &countMetric{}, field, true); err == nil {
			t.Error("invalid field accepted", field)
		}
	}
	for _, native := range []*gorm.DB{db.Select("name"), db.Omit("name"), db.Group("name"), db.Limit(1), db.Offset(1), db.Distinct("name"), db.Joins("Account"), db.Preload("Account"), db.Raw("SELECT 1"), db.Clauses(clause.From{Tables: []clause.Table{{Name: "count_metrics"}}})} {
		if _, err := ReadCountValues(native, base, metricFields, &countMetric{}, "name", false); err == nil {
			t.Error("native query override accepted")
		}
	}
	if _, err := ReadCountValues(db, nil, metricFields, &countMetric{}, "name", false); err == nil {
		t.Fatal("nil plan accepted")
	}
	if _, err := ReadCountValues(db, ReadOrderBy(base, "missing", "asc"), metricFields, &countMetric{}, "name", false); err == nil {
		t.Fatal("invalid unused order accepted")
	}
	if _, err := ReadCountValues(db, base, []ReadField{{"id", "ID"}}, &countMetric{}, "name", false); err == nil {
		t.Fatal("field allowlist bypassed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadCountValues(db.WithContext(ctx), base, metricFields, &countMetric{}, "name", false); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation identity lost", err)
	}
	if calls != 0 {
		t.Fatal("invalid count executed SQL", calls)
	}
}
func TestReadColumnCountsConcurrentReuse(t *testing.T) {
	db := metricRows(t).Where("active = ?", false).Or("active = ?", true).Order("id ASC")
	plan := ReadOrderBy(ReadWhereNull(NewReadQuery(), "name", true), "name", "desc")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 12; j++ {
				count, err := ReadCountValues(db, plan, metricFields, &countMetric{}, "name", true)
				if err != nil || count != 2 {
					t.Errorf("concurrent count: %d %v", count, err)
				}
			}
		}()
	}
	wg.Wait()
	if len(plan.orders) != 1 || plan.nodes != 1 {
		t.Fatal("count modified reusable plan")
	}
}
