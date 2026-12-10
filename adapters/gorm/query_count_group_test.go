package kranbelkgorm

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

func textGroups(t *testing.T, db *gorm.DB, plan *ReadQuery, field string, limit, offset int) []ReadCountGroup {
	t.Helper()
	rows, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, field, limit, offset)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
func TestReadTextGroupsNullEmptyOrderAndPagination(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	rows := textGroups(t, db, ReadOrderBy(base, "total", "desc"), "name", 100, 0)
	if len(rows) != 3 || rows[0].Value != nil || rows[0].Count != 1 || rows[1].Value == nil || *rows[1].Value != "" || rows[1].Count != 2 || rows[2].Value == nil || *rows[2].Value != "金木犀' OR 1=1 --" || rows[2].Count != 2 {
		t.Fatal(rows)
	}
	page := textGroups(t, db, base, "name", 1, 1)
	if len(page) != 1 || page[0].Value == nil || *page[0].Value != "" || page[0].Count != 2 {
		t.Fatal("group offset applied to input rows", page)
	}
	if rows := textGroups(t, db, base, "name", 1, 3); len(rows) != 0 || rows == nil {
		t.Fatal("empty page is not a non-nil array", rows)
	}
	if rows := textGroups(t, db, readWhere(base, "id", "=", uint64(0)), "name", 10, 0); len(rows) != 0 {
		t.Fatal(rows)
	}
	grouped := ReadGroup(base, ReadOrWhereNull(readWhere(base, "active", "=", true), "name", false), false)
	if rows := textGroups(t, db, grouped, "name", 10, 0); len(rows) != 2 || rows[0].Value != nil || rows[1].Count != 2 {
		t.Fatal("OR/group filtering failed", rows)
	}
	if base.nodes != 0 || len(base.orders) != 0 {
		t.Fatal("grouping changed immutable plan")
	}
}

func TestReadNumericCountsUseNumericSortBeforePaging(t *testing.T) {
	db, _ := integerRows(t)
	two, ten := int64(2), int64(10)
	large := uint64(9007199254740993)
	if err := db.Create(&[]integerAggregateRow{{Amount: &two, Total: 2}, {Amount: &ten, Total: 10}, {Total: large}, {Total: large}}).Error; err != nil {
		t.Fatal(err)
	}
	base := NewReadQuery()
	model := &integerAggregateRow{}
	signed, err := ReadIntCountGroups(db, base, integerFields, model, "amount", 1, 5)
	if err != nil || len(signed) != 1 || signed[0].Value == nil || *signed[0].Value != ten || signed[0].Count != 1 {
		t.Fatal("signed groups sorted as text or paginated before grouping", signed, err)
	}
	ordered := ReadOrderByCount(ReadHavingCount(base, ">=", 2), "desc")
	unsigned, err := ReadUintCountGroups(db, ordered, integerFields, model, "total", 1, 1)
	if err != nil || len(unsigned) != 1 || unsigned[0].Value == nil || *unsigned[0].Value != large || unsigned[0].Count != 2 {
		t.Fatal("unsigned groups lost precision or count order", unsigned, err)
	}
}

func TestReadNumericCountsValidateKeyTypesBeforeSQL(t *testing.T) {
	db := queryDB(t)
	queries := 0
	db.Callback().Query().Before("gorm:query").Register("numeric-group-count:validation", func(*gorm.DB) { queries++ })
	base := NewReadQuery()
	model := &integerAggregateRow{}
	for _, field := range []string{"total", "ratio", "name", "active", "amount;DROP", "owner.balance"} {
		if _, err := ReadIntCountGroups(db, base, integerFields, model, field, 10, 0); err == nil {
			t.Error("invalid signed group key accepted", field)
		}
	}
	for _, field := range []string{"amount", "ratio", "name", "active", "missing"} {
		if _, err := ReadUintCountGroups(db, base, integerFields, model, field, 10, 0); err == nil {
			t.Error("invalid unsigned group key accepted", field)
		}
	}
	if _, err := ReadUintCountGroups(db, base, integerFields, model, "total", 101, 0); err == nil {
		t.Fatal("out-of-range group limit accepted")
	}
	if _, err := ReadUintCountGroups(db.MapColumns(map[string]string{"kranbelk_group": "other"}), base, integerFields, model, "total", 1, 0); err == nil {
		t.Fatal("numeric group key could be silently remapped")
	}
	if queries != 0 {
		t.Fatal("invalid grouping executed SQL", queries)
	}
}
func TestReadTextGroupsJoinsExistenceAndORScope(t *testing.T) {
	db, accounts, _ := relationRows(t)
	plan := ReadHas(ReadJoin(NewReadQuery(), "account", true), "account.notes", false, false)
	rows, err := ReadTextCountGroups(db.Table("gorm_test_notes AS kranbelk_related_1"), plan, noteReadFields, &sqliteNote{}, "Account.name", 10, 0)
	if err != nil || len(rows) != 2 || rows[0].Value == nil || *rows[0].Value != "A" || rows[0].Count != 2 || rows[1].Count != 1 {
		t.Fatal(rows, err)
	}
	scope := db.Where("account_id = ?", accounts[0].ID).Or("account_id = ?", accounts[1].ID)
	filtered := readWhere(plan, "account.name", "=", "B")
	rows, err = ReadTextCountGroups(scope, filtered, noteReadFields, &sqliteNote{}, "account.name", 10, 0)
	if err != nil || len(rows) != 1 || rows[0].Value == nil || *rows[0].Value != "B" || rows[0].Count != 1 {
		t.Fatal("existing OR restriction bypassed", rows, err)
	}
}
func TestReadTextGroupsValidationAndBoundValues(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("group-count:validation", func(*gorm.DB) { calls++ })
	for _, field := range []string{"", "*", "name;DROP TABLE users", "missing", "total", "payload", "active", "account.name"} {
		if _, err := ReadTextCountGroups(db, base, metricFields, &countMetric{}, field, 10, 0); err == nil {
			t.Error("invalid group field accepted", field)
		}
	}
	for _, page := range [][2]int{{0, 0}, {101, 0}, {1, -1}} {
		if _, err := ReadTextCountGroups(db, base, metricFields, &countMetric{}, "name", page[0], page[1]); err == nil {
			t.Fatal("bad page accepted")
		}
	}
	if _, err := ReadTextCountGroups(db, ReadOrderBy(base, "missing", "asc"), metricFields, &countMetric{}, "name", 10, 0); err == nil {
		t.Fatal("invalid ignored ordering accepted")
	}
	for _, scope := range []*gorm.DB{db.Group("name"), db.Limit(1), db.Select("name"), db.Preload("Notes"), db.Clauses(clause.From{})} {
		if _, err := ReadTextCountGroups(scope, base, metricFields, &countMetric{}, "name", 10, 0); err == nil {
			t.Fatal("native query shape accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadTextCountGroups(db.WithContext(ctx), base, metricFields, &countMetric{}, "name", 10, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("validation executed SQL", calls)
	}
	dry, err := applyReadQuery(db.Session(&gorm.Session{DryRun: true}), readWhere(base, "name", "=", "金木犀' OR 1=1 --"), metricFields, &countMetric{}, &readCountSpec{field: "name", groupKey: textGroupKey, limit: 2, offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	result := dry.Find(&[]ReadCountGroup{})
	sql := result.Statement.SQL.String()
	if result.Error != nil || !strings.Contains(sql, "GROUP BY") || !strings.Contains(sql, "CASE WHEN") || strings.Contains(sql, "金木犀") || len(result.Statement.Vars) != 1 {
		t.Fatal(sql, result.Statement.Vars, result.Error)
	}
}

type upperCountNamer struct{ schema.NamingStrategy }

func (n upperCountNamer) ColumnName(table, column string) string {
	return strings.ToUpper(n.NamingStrategy.ColumnName(table, column))
}
func TestReadCountProjectionAliasesWithCustomNaming(t *testing.T) {
	original := metricRows(t)
	pool, err := original.DB()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.New(sqlite.Config{Conn: pool, DriverName: "sqlite"}), &gorm.Config{NamingStrategy: upperCountNamer{}})
	if err != nil {
		t.Fatal(err)
	}
	if count := metricCount(t, db, NewReadQuery(), "name", true); count != 2 {
		t.Fatal("count alias was renamed", count)
	}
	if rows := textGroups(t, db, NewReadQuery(), "name", 10, 0); len(rows) != 3 || rows[0].Count != 1 || rows[1].Value == nil {
		t.Fatal("group aliases were renamed", rows)
	}
}
func TestReadTextGroupsRejectInvalidOutputAndConcurrentReuse(t *testing.T) {
	db := metricRows(t)
	plan := ReadOrderBy(NewReadQuery(), "name", "desc")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				rows, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, "name", 2, 1)
				if err != nil || len(rows) != 2 || rows[0].Count != 2 {
					t.Errorf("shared group read %v %v", rows, err)
				}
			}
		}()
	}
	wg.Wait()
	huge := strings.Repeat("x", 16385)
	if err := db.Create(&countMetric{Name: &huge}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, "name", 100, 0); err == nil {
		t.Fatal("oversized group text silently accepted")
	}
	if err := db.Where("name = ?", huge).Delete(&countMetric{}).Error; err != nil {
		t.Fatal(err)
	}
	invalid := string([]byte{255})
	if err := db.Create(&countMetric{Name: &invalid}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, "name", 100, 0); err == nil {
		t.Fatal("invalid UTF-8 silently replaced")
	}
}
