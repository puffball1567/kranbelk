package kranbelkgorm

import (
	"reflect"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func readOr[T any](query *ReadQuery, field string, value T) *ReadQuery {
	return readAsOr(readWhere(query, field, "=", value))
}
func TestReadQueryBooleanPrecedenceGroupsAndIDGuard(t *testing.T) {
	db := queryDB(t)
	if err := db.AutoMigrate(&sqliteAccount{}, &sqliteNote{}); err != nil {
		t.Fatal(err)
	}
	rows := []sqliteAccount{{Name: "Alice", Active: false}, {Name: "Bob", Active: true}, {Name: "Carol", Active: false}}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	leaf := func(name string) *ReadQuery { return readWhere(NewReadQuery(), "name", "=", name) }
	// a OR b AND c follows SQL precedence, rather than left-fold grouping.
	ungrouped := readWhere(readOr(leaf("Alice"), "name", "Bob"), "active", "=", true)
	grouped := readWhere(ReadGroup(NewReadQuery(), readOr(leaf("Alice"), "name", "Bob"), false), "active", "=", true)
	var found []sqliteAccount
	if err := accountPlan(t, db, ungrouped).Find(&found).Error; err != nil || len(found) != 2 {
		t.Fatal("SQL AND precedence lost", found, err)
	}
	found = nil
	if err := accountPlan(t, db, grouped).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != rows[1].ID {
		t.Fatal("parentheses lost", found, err)
	}
	found = nil
	if err := accountPlan(t, db.Where("active = ?", true), readOr(leaf("Alice"), "name", "Bob")).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != rows[1].ID {
		t.Fatal("root OR escaped existing ORM restriction", found, err)
	}
	found = nil
	if err := accountPlan(t, db, ReadRequireID(readOr(leaf("Alice"), "name", "Bob"), rows[1].ID)).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != rows[1].ID {
		t.Fatal("OR escaped required ID", found, err)
	}
	nested := ReadGroup(NewReadQuery(), ReadGroup(NewReadQuery(), readOr(leaf("Alice"), "name", "Carol"), false), false)
	found = nil
	if err := accountPlan(t, db, nested).Find(&found).Error; err != nil || len(found) != 2 {
		t.Fatal("nested group failed", found, err)
	}
	dry := accountPlan(t, db.Session(&gorm.Session{DryRun: true}), ReadRequireID(ungrouped, rows[1].ID)).Find(&[]sqliteAccount{})
	if dry.Error != nil || !reflect.DeepEqual(dry.Statement.Vars, []any{"Alice", "Bob", true, rows[1].ID}) || strings.Contains(dry.Statement.SQL.String(), "Alice") {
		t.Fatal("group bind order or interpolation changed", dry.Statement.Vars, dry.Error)
	}
	firstOr := readOr(NewReadQuery(), "name", "Bob")
	found = nil
	if err := accountPlan(t, db, firstOr).Find(&found).Error; err != nil || len(found) != 1 {
		t.Fatal("leading OR should be first predicate", found, err)
	}
}
func TestReadQueryGroupsValidateBeforeSQLAndKeepBranches(t *testing.T) {
	db := queryDB(t)
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("query:group", func(*gorm.DB) { calls++ })
	base := readWhere(NewReadQuery(), "name", "=", "Alice")
	cases := []*ReadQuery{ReadGroup(base, nil, false), ReadGroup(base, NewReadQuery(), false), ReadGroup(base, ReadOrderBy(base, "name", "asc"), true), ReadGroup(base, readWhere(NewReadQuery(), "invalid", "=", "x"), true), ReadGroup(base, readWhere(NewReadQuery(), "name", "=", false), true)}
	depth := base
	for i := 0; i < 8; i++ {
		depth = ReadGroup(NewReadQuery(), depth, false)
	}
	if _, err := ApplyReadQuery(db, depth, accountReadFields, &sqliteAccount{}); err != nil {
		t.Fatal("eight levels rejected", err)
	}
	cases = append(cases, ReadGroup(NewReadQuery(), depth, false))
	nodes := NewReadQuery()
	for i := 0; i < 32; i++ {
		nodes = ReadGroup(nodes, base, false)
	}
	if _, err := ApplyReadQuery(db, nodes, accountReadFields, &sqliteAccount{}); err != nil {
		t.Fatal("64 nodes rejected", err)
	}
	cases = append(cases, ReadGroup(nodes, base, true), ReadRequireID(nodes, 1))
	params := readWhereIn(NewReadQuery(), "id", make([]uint64, 100))
	combined := NewReadQuery()
	for i := 0; i < 5; i++ {
		combined = ReadGroup(combined, params, true)
	}
	cases = append(cases, ReadGroup(combined, params, false))
	for i, plan := range cases {
		if _, err := ApplyReadQuery(db, plan, accountReadFields, &sqliteAccount{}); err == nil {
			t.Errorf("invalid group %d accepted", i)
		}
	}
	if calls != 0 {
		t.Fatal("group validation executed SQL", calls)
	}
	if base.err != nil || base.nodes != 1 || len(base.predicates) != 1 || base.depth != 0 {
		t.Fatal("group construction changed its input")
	}
}
func TestReadQueryConcurrentGroupedBranches(t *testing.T) {
	db := queryDB(t)
	base := readWhere(NewReadQuery(), "active", "=", false)
	group := readOr(readWhere(NewReadQuery(), "name", "=", "Alice"), "name", "Bob")
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			branch := ReadRequireID(ReadGroup(base, group, i%2 == 0), uint64(i+1))
			if _, err := ApplyReadQuery(db, branch, accountReadFields, &sqliteAccount{}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	workers.Wait()
	if base.nodes != 1 || group.nodes != 2 || len(base.requiredIDs) != 0 || len(group.requiredIDs) != 0 {
		t.Fatal("concurrent group reuse changed source plans")
	}
}
