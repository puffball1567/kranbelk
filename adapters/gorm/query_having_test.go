package kranbelkgorm

import (
	"math"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func TestReadHavingCountComparisonsAndGroupPaging(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	for _, tc := range []struct {
		operator string
		value    int64
		want     int
	}{{"=", 2, 2}, {"!=", 2, 1}, {"<>", 1, 2}, {">", 2, 0}, {">=", 2, 2}, {"<", 2, 1}, {"<=", 1, 1}, {"=", 0, 0}, {">=", math.MaxInt64, 0}} {
		rows := textGroups(t, db, ReadHavingCount(base, tc.operator, tc.value), "name", 100, 0)
		if len(rows) != tc.want {
			t.Errorf("having %s %d: %v", tc.operator, tc.value, rows)
		}
	}
	plan := ReadOrderByCount(ReadHavingCount(ReadHavingCount(base, ">=", 1), "<=", 2), "DESC")
	rows := textGroups(t, db, plan, "name", 100, 0)
	if len(rows) != 3 || rows[0].Value == nil || *rows[0].Value != "" || rows[1].Count != 2 || rows[2].Value != nil || rows[2].Count != 1 {
		t.Fatal("count DESC/key tie-breaker failed", rows)
	}
	page := textGroups(t, db, ReadOrderByCount(ReadHavingCount(base, ">=", 2), "desc"), "name", 1, 1)
	if len(page) != 1 || page[0].Value == nil || *page[0].Value != "金木犀' OR 1=1 --" {
		t.Fatal("pagination ran before HAVING/order", page)
	}
	asc := textGroups(t, db, ReadOrderByCount(base, "asc"), "name", 100, 0)
	if len(asc) != 3 || asc[0].Value != nil || asc[1].Value == nil || *asc[1].Value != "" {
		t.Fatal(asc)
	}
	if rows := textGroups(t, db, ReadHavingCount(readWhere(base, "active", "=", false), ">=", 2), "name", 10, 0); len(rows) != 1 || rows[0].Value == nil || *rows[0].Value != "" {
		t.Fatal("WHERE/HAVING boundaries changed", rows)
	}
	if base.nodes != 0 || len(base.having) != 0 || base.countOrder != "" {
		t.Fatal("builder mutated base")
	}
}
func TestReadHavingCountJoinsAndBoundSQL(t *testing.T) {
	db, _, _ := relationRows(t)
	plan := ReadOrderByCount(ReadHavingCount(ReadJoin(NewReadQuery(), "account", false), ">=", 2), "desc")
	rows, err := ReadTextCountGroups(db, plan, noteReadFields, &sqliteNote{}, "account.name", 10, 0)
	if err != nil || len(rows) != 1 || rows[0].Value == nil || *rows[0].Value != "A" || rows[0].Count != 2 {
		t.Fatal(rows, err)
	}
	raw, err := applyReadQuery(db.Session(&gorm.Session{DryRun: true}), plan, noteReadFields, &sqliteNote{}, &readCountSpec{field: "account.name", groupKey: textGroupKey, limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	result := raw.Find(&[]ReadCountGroup{})
	sql := result.Statement.SQL.String()
	if result.Error != nil || !strings.Contains(sql, "HAVING COUNT(*) >= ?") || !strings.Contains(sql, "ORDER BY COUNT(*) DESC, CASE WHEN") || len(result.Statement.Vars) != 1 || result.Statement.Vars[0] != int64(2) {
		t.Fatal(sql, result.Statement.Vars, result.Error)
	}
}
func TestReadCountOptionsRejectWrongTerminalsAndCallbacks(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("having:validation", func(*gorm.DB) { calls++ })
	for _, plan := range []*ReadQuery{ReadHavingCount(base, ">=", 1), ReadOrderByCount(base, "desc")} {
		if _, err := ApplyReadQuery(db, plan, metricFields, &countMetric{}); err == nil {
			t.Fatal("row terminal ignored aggregate option")
		}
		if _, err := ReadCountValues(db, plan, metricFields, &countMetric{}, "name", true); err == nil {
			t.Fatal("scalar count ignored aggregate option")
		}
		if _, err := ApplyReadCursor(db, plan, metricFields, &countMetric{}, 10, ""); err == nil {
			t.Fatal("cursor ignored aggregate option")
		}
		child := readWhere(plan, "name", "=", "x")
		if ReadGroup(base, child, false).err == nil {
			t.Fatal("group callback accepted aggregate option")
		}
		if ReadWhereHas(base, "account", child, false, false).err == nil {
			t.Fatal("related callback accepted aggregate option")
		}
	}
	for _, plan := range []*ReadQuery{ReadHavingCount(base, "OR 1=1", 1), ReadHavingCount(base, ">=", -1), ReadHavingCount(nil, "=", 1), ReadOrderByCount(base, "desc;DROP"), ReadOrderByCount(nil, "asc")} {
		if _, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, "name", 10, 0); err == nil {
			t.Fatal("invalid grouped option accepted")
		}
	}
	if calls != 0 {
		t.Fatal("invalid options executed SQL", calls)
	}
}
func TestReadHavingCountSharedBudgetsAndConcurrentReuse(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	wide := base
	for i := 0; i < 63; i++ {
		wide = ReadWhereNull(wide, "id", true)
	}
	textGroups(t, db, ReadHavingCount(wide, ">=", 0), "name", 10, 0)
	if ReadHavingCount(ReadHavingCount(wide, ">=", 0), "<=", 2).err == nil {
		t.Fatal("HAVING bypassed node budget")
	}
	many := base
	for i := 0; i < 5; i++ {
		many = readWhereIn(many, "id", make([]uint64, 100))
	}
	many = readWhereIn(many, "id", make([]uint64, 11))
	if ReadHavingCount(many, ">=", 1).err != nil || ReadHavingCount(ReadHavingCount(many, ">=", 1), "<=", 2).err == nil {
		t.Fatal("HAVING bypassed parameter budget")
	}
	plan := ReadOrderByCount(ReadHavingCount(base, ">=", 2), "desc")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				rows, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, "name", 10, 0)
				if err != nil || len(rows) != 2 || rows[0].Count != 2 {
					t.Errorf("shared having query %v %v", rows, err)
				}
			}
		}()
	}
	wg.Wait()
	branch := ReadHavingCount(plan, "<=", 1)
	if len(plan.having) != 1 || len(branch.having) != 2 || plan.countOrder != "desc" {
		t.Fatal("branch mutated HAVING")
	}
}

func TestReadOrHavingPrecedenceBindingAndIsolation(t *testing.T) {
	db := metricRows(t)
	base := NewReadQuery()
	plan := ReadHavingCount(ReadOrHavingCount(ReadHavingCount(base, "=", 1), "=", 2), "<", 2)
	rows := textGroups(t, db, plan, "name", 100, 0)
	if len(rows) != 1 || rows[0].Value != nil || rows[0].Count != 1 {
		t.Fatal("HAVING AND-before-OR lost", rows)
	}
	leading := ReadOrHavingCount(base, "=", 2)
	if rows := textGroups(t, db, leading, "name", 10, 0); len(rows) != 2 {
		t.Fatal("leading OR HAVING failed", rows)
	}
	filtered := ReadOrHavingCount(ReadHavingCount(readWhere(base, "active", "=", true), "=", 1), "=", 2)
	if rows := textGroups(t, db, filtered, "name", 10, 0); len(rows) != 1 || rows[0].Count != 2 || rows[0].Value == nil {
		t.Fatal("HAVING OR broadened WHERE", rows)
	}
	branch := ReadOrHavingCount(plan, "=", 5)
	if len(plan.having) != 3 || len(branch.having) != 4 || plan.having[0].disjunction || !plan.having[1].disjunction || plan.having[2].disjunction {
		t.Fatal("OR mutation escaped builder")
	}
	if ReadOrHavingCount(base, "OR 1=1", 1).err == nil || ReadOrHavingCount(nil, "=", 1).err == nil {
		t.Fatal("invalid OR HAVING accepted")
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				rows, err := ReadTextCountGroups(db, plan, metricFields, &countMetric{}, "name", 10, 0)
				if err != nil || len(rows) != 1 || rows[0].Value != nil {
					t.Errorf("shared OR HAVING: %v %v", rows, err)
				}
			}
		}()
	}
	wg.Wait()
}
