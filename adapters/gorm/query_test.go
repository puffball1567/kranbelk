package kranbelkgorm

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func queryDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(sqlitePool(t, filepath.Join(t.TempDir(), "query.sqlite")), "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

var accountReadFields = []ReadField{{"id", "ID"}, {"name", "Name"}, {"active", "Active"}}

func accountPlan(t *testing.T, db *gorm.DB, plan *ReadQuery) *gorm.DB {
	t.Helper()
	result, err := ApplyReadQuery(db, plan, accountReadFields, &sqliteAccount{})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestReadQueryValuesBranchesAndStableOrdering(t *testing.T) {
	db := queryDB(t)
	if err := db.AutoMigrate(&sqliteAccount{}, &sqliteNote{}); err != nil {
		t.Fatal(err)
	}
	injection := "x' OR 1=1; --"
	rows := []sqliteAccount{{Name: "金木犀", Active: false}, {Name: "Bob", Active: true}, {Name: injection, Active: false}}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	base := NewReadQuery()
	selected := readWhere(base, "name", "=", injection)
	var found []sqliteAccount
	if err := accountPlan(t, db, selected).Find(&found).Error; err != nil || len(found) != 1 || found[0].Name != injection {
		t.Fatal("bound value changed query", found, err)
	}
	var all int64
	if err := accountPlan(t, db, base).Count(&all).Error; err != nil || all != 3 {
		t.Fatal("query branch changed base", all, err)
	}
	list := []uint64{rows[0].ID, rows[1].ID}
	in := readWhereIn(base, "id", list)
	list[0] = rows[2].ID
	found = nil
	if err := accountPlan(t, db, in).Find(&found).Error; err != nil || len(found) != 2 || found[0].ID != rows[0].ID {
		t.Fatal("whereIn retained input", found, err)
	}
	found = nil
	if err := accountPlan(t, db, readWhereIn(base, "id", []uint64{})).Find(&found).Error; err != nil || len(found) != 0 {
		t.Fatal("empty IN matched rows", found, err)
	}
	found = nil
	if err := accountPlan(t, db, ReadOrderBy(base, "active", "DESC")).Find(&found).Error; err != nil || len(found) != 3 || found[0].ID != rows[1].ID || found[1].ID != rows[0].ID {
		t.Fatal("stable order missing", found, err)
	}
	found = nil
	if err := accountPlan(t, db, readWhere(base, "active", "=", false)).Find(&found).Error; err != nil || len(found) != 2 {
		t.Fatal("false condition omitted", found, err)
	}
	dry := accountPlan(t, db.Session(&gorm.Session{DryRun: true}), selected).Find(&[]sqliteAccount{})
	if dry.Error != nil || strings.Contains(dry.Statement.SQL.String(), injection) || len(dry.Statement.Vars) != 1 || dry.Statement.Vars[0] != injection {
		t.Fatal("query did not bind input", dry.Error)
	}
}
func TestReadQueryValidationDoesNotExecuteSQL(t *testing.T) {
	db := queryDB(t)
	calls := 0
	if err := db.Callback().Query().Before("gorm:query").Register("query:test", func(*gorm.DB) { calls++ }); err != nil {
		t.Fatal(err)
	}
	base := NewReadQuery()
	var nilText *string
	cases := []*ReadQuery{nil, readWhere(base, "name;DROP TABLE users", "=", "x"), readWhere(base, "name", "OR 1=1", "x"), readWhere(base, "name", "in", "x"), readWhere(base, "name", "=", true), readWhere(base, "name", "=", nilText), readWhere(base, "name", "=", clause.Expr{SQL: "1=1"}), readWhere(base, "name", "=", map[string]string{"x": "y"}), readWhere(base, "name", "=", strings.Repeat("x", 16385)), readWhereIn(base, "name", make([]string, 101)), readWhere(base, "id", "=", int64(-1)), readWhere(base, "id", "like", uint64(1)), ReadOrderBy(base, "name;drop", "asc"), ReadOrderBy(base, "name", "desc;drop")}
	wide := base
	for i := 0; i < 65; i++ {
		wide = readWhere(wide, "name", "=", "x")
	}
	cases = append(cases, wide)
	many := base
	for i := 0; i < 6; i++ {
		many = readWhereIn(many, "id", make([]uint64, 100))
	}
	cases = append(cases, many)
	ordered := base
	for i := 0; i < 17; i++ {
		ordered = ReadOrderBy(ordered, "name", "asc")
	}
	cases = append(cases, ordered)
	for i, plan := range cases {
		if _, err := ApplyReadQuery(db, plan, accountReadFields, &sqliteAccount{}); err == nil {
			t.Errorf("invalid plan %d accepted", i)
		}
	}
	if calls != 0 {
		t.Fatal("invalid query executed SQL", calls)
	}
	if _, err := ApplyReadQuery[sqliteAccount](nil, base, accountReadFields, &sqliteAccount{}); err == nil {
		t.Fatal("nil DB accepted")
	}
	if _, err := ApplyReadQuery[sqliteAccount](db, base, accountReadFields, nil); err == nil {
		t.Fatal("nil model accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ApplyReadQuery(db.WithContext(ctx), base, accountReadFields, &sqliteAccount{}); err != context.Canceled {
		t.Fatal("cancel lost", err)
	}
}

type readTypedRecord struct {
	ID       uint64
	Number   int8
	Unsigned uint8
	Ratio    float32
	Stamp    *time.Time
	Payload  []byte
}

func TestReadQueryTypedValuesAndSnapshots(t *testing.T) {
	db := queryDB(t)
	fields := []ReadField{{"number", "Number"}, {"unsigned", "Unsigned"}, {"ratio", "Ratio"}, {"stamp", "Stamp"}, {"payload", "Payload"}}
	base := NewReadQuery()
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	data := []byte{1, 2}
	bytesPlan := readWhere(base, "payload", "=", data)
	data[0] = 9
	valid := []*ReadQuery{readWhere(base, "number", ">=", 0), readWhere(base, "unsigned", "=", int64(255)), readWhere(base, "ratio", "=", float64(1.25)), readWhere(base, "stamp", "=", stamp), ReadWhereNull(base, "stamp", false), ReadWhereNull(base, "stamp", true), bytesPlan}
	for i, plan := range valid {
		query, err := ApplyReadQuery(db.Session(&gorm.Session{DryRun: true}), plan, fields, &readTypedRecord{})
		if err != nil {
			t.Fatalf("valid %d: %v", i, err)
		}
		result := query.Find(&[]readTypedRecord{})
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		if plan == bytesPlan {
			value, ok := result.Statement.Vars[0].([]byte)
			if !ok || value[0] != 1 {
				t.Fatal("query retained byte input")
			}
		}
	}
	invalid := []*ReadQuery{readWhere(base, "number", "=", 128), readWhere(base, "unsigned", "=", 256), readWhere(base, "ratio", "=", math.NaN()), readWhere(base, "ratio", "=", math.Inf(1)), readWhere(base, "ratio", "=", math.MaxFloat64), readWhere(base, "stamp", "=", "bad"), readWhere(base, "payload", "=", make([]byte, 65537))}
	for i, plan := range invalid {
		if _, err := ApplyReadQuery(db, plan, fields, &readTypedRecord{}); err == nil {
			t.Errorf("invalid typed value %d accepted", i)
		}
	}
}
func TestReadQueryConcurrentBranches(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			query := ReadOrderBy(readWhere(base, "id", ">", i), "name", "asc")
			if _, err := ApplyReadQuery(db, query, accountReadFields, &sqliteAccount{}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	workers.Wait()
	if len(base.predicates) != 0 || len(base.orders) != 0 || base.err != nil {
		t.Fatal("concurrent branches changed base")
	}
}

func TestReadQuerySourceSnapshots(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	fields := []ReadField{{"number", "Number"}, {"unsigned", "Unsigned"}, {"ratio", "Ratio"}, {"stamp", "Stamp"}, {"payload", "Payload"}}
	for _, test := range []struct{ field, encoded string }{{"number", "0"}, {"unsigned", "255"}, {"ratio", "1.25"}, {"stamp", `"2026-01-01T00:00:00Z"`}, {"payload", `"AQI="`}} {
		plan := ReadWhereSnapshot(base, test.field, "=", []byte(test.encoded), nil)
		query, err := ApplyReadQuery(db.Session(&gorm.Session{DryRun: true}), plan, fields, &readTypedRecord{})
		if err != nil {
			t.Fatal(test, err)
		}
		query.Find(&[]readTypedRecord{})
		if test.field == "payload" {
			query.Statement.Vars[0].([]byte)[0] = 9
			again, err := ApplyReadQuery(db.Session(&gorm.Session{DryRun: true}), plan, fields, &readTypedRecord{})
			if err != nil {
				t.Fatal(err)
			}
			result := again.Find(&[]readTypedRecord{})
			if result.Statement.Vars[0].([]byte)[0] != 1 {
				t.Fatal("result changed query snapshot")
			}
		}
	}
	for _, encoded := range []string{`null`, `{"value":1}`, `[1]`, `1 2`, `"bad time"`, strings.Repeat(" ", 2*1024*1024+1)} {
		plan := ReadWhereSnapshot(base, "stamp", "=", []byte(encoded), nil)
		if _, err := ApplyReadQuery(db, plan, fields, &readTypedRecord{}); err == nil {
			t.Fatal("invalid source snapshot accepted")
		}
	}
	list := ReadWhereInSnapshot(base, "number", []byte(`[0,1,2]`), nil)
	if _, err := ApplyReadQuery(db, list, fields, &readTypedRecord{}); err != nil {
		t.Fatal(err)
	}
	invalid := ReadWhereInSnapshot(base, "number", []byte(`[null]`), nil)
	if _, err := ApplyReadQuery(db, invalid, fields, &readTypedRecord{}); err == nil {
		t.Fatal("null list value accepted")
	}
}

// Native supplemental tests use the same canonical bridge as generated source.
func readWhere[T any](query *ReadQuery, field, operator string, value T) *ReadQuery {
	encoded, err := json.Marshal(value)
	return ReadWhereSnapshot(query, field, operator, encoded, err)
}
func readWhereIn[T any](query *ReadQuery, field string, values []T) *ReadQuery {
	encoded, err := json.Marshal(values)
	return ReadWhereInSnapshot(query, field, encoded, err)
}
