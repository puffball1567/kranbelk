package kranbelkgorm

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type integerAggregateOwner struct {
	ID      uint64
	Balance int64
	Label   string
}
type integerAggregateRow struct {
	ID       uint64
	Amount   *int64
	Quantity int32
	Total    uint64
	Ratio    float64
	Name     string
	Active   bool
	OwnerID  *uint64
	Owner    *integerAggregateOwner `gorm:"foreignKey:OwnerID"`
}

var integerFields = []ReadField{{"id", "ID"}, {"amount", "Amount"}, {"quantity", "Quantity"}, {"total", "Total"}, {"ratio", "Ratio"}, {"name", "Name"}, {"active", "Active"}, {"ownerID", "OwnerID"}}

func integerRows(t *testing.T) (*gorm.DB, []integerAggregateRow) {
	t.Helper()
	db := queryDB(t)
	if err := db.AutoMigrate(&integerAggregateOwner{}, &integerAggregateRow{}); err != nil {
		t.Fatal(err)
	}
	owner := integerAggregateOwner{Balance: 7, Label: "owner"}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatal(err)
	}
	minus, zero, plus := int64(-3), int64(0), int64(5)
	rows := []integerAggregateRow{{Amount: &minus, Quantity: -2, Name: "金木犀' OR 1=1 --", OwnerID: &owner.ID}, {Amount: &zero, Quantity: 0, Name: "zero", OwnerID: &owner.ID}, {Amount: &plus, Quantity: 4, Name: "five"}, {Name: "absent"}}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return db, rows
}
func integerAggregate(t *testing.T, db *gorm.DB, plan *ReadQuery, field, operation string) *int64 {
	t.Helper()
	result, err := ReadIntegerAggregate(db, plan, integerFields, &integerAggregateRow{}, field, operation)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestReadIntegerAggregatesNullZeroAndExtremes(t *testing.T) {
	db, _ := integerRows(t)
	base := NewReadQuery()
	for _, tc := range []struct {
		op, field string
		want      int64
	}{{"sum", "amount", 2}, {"min", "amount", -3}, {"max", "amount", 5}, {"sum", "quantity", 2}, {"min", "quantity", -2}, {"max", "quantity", 4}} {
		value := integerAggregate(t, db, base, tc.field, tc.op)
		if value == nil || *value != tc.want {
			t.Fatal(tc, value)
		}
	}
	for _, op := range []string{"sum", "min", "max"} {
		if value := integerAggregate(t, db, ReadWhereNull(base, "amount", false), "amount", op); value != nil {
			t.Fatal("all NULL was synthesized as a value", op, value)
		}
		if value := integerAggregate(t, db, readWhere(base, "id", "=", uint64(0)), "amount", op); value != nil {
			t.Fatal("empty input was synthesized as a value", op, value)
		}
	}
	if value := integerAggregate(t, db, readWhere(base, "amount", "=", int64(0)), "amount", "min"); value == nil || *value != 0 {
		t.Fatal("zero confused with NULL", value)
	}
}

func TestReadAveragesPreserveFractionsAndNulls(t *testing.T) {
	db, _ := integerRows(t)
	base := NewReadQuery()
	model := &integerAggregateRow{}
	value, err := ReadAverage(db, base, integerFields, model, "amount")
	if err != nil || value == nil || math.Abs(*value-2.0/3) > 1e-12 {
		t.Fatal("average lost fractional precision", value, err)
	}
	joined := ReadJoin(base, "owner", true)
	groups, err := ReadTextAverageGroups(db, ReadOrderByAggregate(joined, "asc"), integerFields, model, "owner.label", "owner.balance", 10, 0)
	if err != nil || len(groups) != 2 || groups[0].Key == nil || *groups[0].Key != "owner" || groups[0].Value == nil || *groups[0].Value != 7 || groups[1].Key != nil || groups[1].Value != nil {
		t.Fatal("qualified average or NULL group ordering changed", groups, err)
	}
	for _, field := range []string{"active", "name", "*", "owner.balance"} {
		if value, err := ReadAverage(db, base, integerFields, model, field); err == nil || value != nil {
			t.Errorf("average accepted %q: %v, %v", field, value, err)
		}
	}
	if err := db.Create(&integerAggregateRow{Ratio: math.Inf(1), Name: "overflow"}).Error; err != nil {
		t.Fatal(err)
	}
	if value, err := ReadAverage(db, base, integerFields, model, "ratio"); err == nil || value != nil {
		t.Fatal("non-finite scalar average escaped", value, err)
	}
	if groups, err := ReadTextAverageGroups(db, base, integerFields, model, "name", "ratio", 10, 0); err == nil || groups != nil {
		t.Fatal("non-finite group average escaped", groups, err)
	}
	if groups, err := ReadIntAverageGroups(db, base, integerFields, model, "quantity", "ratio", 10, 0); err == nil || groups != nil {
		t.Fatal("non-finite signed-key average escaped", groups, err)
	}
	if groups, err := ReadUintAverageGroups(db, base, integerFields, model, "total", "ratio", 10, 0); err == nil || groups != nil {
		t.Fatal("non-finite unsigned-key average escaped", groups, err)
	}
}
func TestReadIntegerAggregatesJoinScopeAndBinding(t *testing.T) {
	db, rows := integerRows(t)
	base := NewReadQuery()
	joined := ReadJoin(base, "owner", true)
	value := integerAggregate(t, db, joined, "owner.balance", "sum")
	if value == nil || *value != 14 {
		t.Fatal("join multiplicity/NULL semantics", value)
	}
	scoped := db.Where("id = ?", rows[0].ID).Or("id = ?", rows[2].ID).Order("id DESC")
	plan := readWhere(base, "quantity", ">", int32(0))
	if value := integerAggregate(t, scoped, plan, "amount", "sum"); value == nil || *value != 5 {
		t.Fatal("native OR bypassed WHERE", value)
	}
	if _, exists := scoped.Statement.Clauses["ORDER BY"]; !exists {
		t.Fatal("aggregate changed original order")
	}
	dry, err := applyReadQuery(db.Session(&gorm.Session{DryRun: true}), readWhere(base, "name", "=", rows[0].Name), integerFields, &integerAggregateRow{}, &readCountSpec{field: "amount", valueOperation: "sum"})
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Value *int64 `gorm:"column:kranbelk_integer"`
	}
	query := dry.Find(&result)
	sql := query.Statement.SQL.String()
	if query.Error != nil || !strings.Contains(sql, "SUM(") || strings.Contains(sql, "ORDER BY") || strings.Contains(sql, "金木犀") || len(query.Statement.Vars) != 1 {
		t.Fatal(sql, query.Statement.Vars, query.Error)
	}
}
func TestReadIntegerAggregateValidationBeforeSQL(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("integer-aggregate:validation", func(*gorm.DB) { calls++ })
	for _, field := range []string{"", "*", "amount;DROP", "missing", "id", "total", "ratio", "name", "active", "owner.balance"} {
		if _, err := ReadIntegerAggregate(db, base, integerFields, &integerAggregateRow{}, field, "sum"); err == nil {
			t.Error("invalid field accepted", field)
		}
	}
	for _, op := range []string{"", "SUM", "average", "sum);DROP"} {
		if _, err := ReadIntegerAggregate(db, base, integerFields, &integerAggregateRow{}, "amount", op); err == nil {
			t.Error("invalid operation accepted", op)
		}
	}
	for _, plan := range []*ReadQuery{ReadHavingCount(base, ">", 1), ReadOrHavingCount(base, "=", 2), ReadOrderByCount(base, "desc"), ReadOrderBy(base, "missing", "asc")} {
		if _, err := ReadIntegerAggregate(db, plan, integerFields, &integerAggregateRow{}, "amount", "sum"); err == nil {
			t.Error("invalid options accepted")
		}
	}
	for _, native := range []*gorm.DB{db.Group("amount"), db.Limit(1), db.Select("amount"), db.Distinct("amount"), db.Omit("name"), db.Preload("Owner"), db.Raw("SELECT 1")} {
		if _, err := ReadIntegerAggregate(native, base, integerFields, &integerAggregateRow{}, "amount", "sum"); err == nil {
			t.Error("native query shape accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadIntegerAggregate(db.WithContext(ctx), base, integerFields, &integerAggregateRow{}, "amount", "sum"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("invalid aggregate executed SQL", calls)
	}
}
func TestReadIntegerAggregateOverflowAndCustomNames(t *testing.T) {
	db, rows := integerRows(t)
	if err := db.Where("id IN ?", []uint64{rows[0].ID, rows[1].ID, rows[2].ID, rows[3].ID}).Delete(&integerAggregateRow{}).Error; err != nil {
		t.Fatal(err)
	}
	maximum, one := int64(math.MaxInt64), int64(1)
	if err := db.Create(&[]integerAggregateRow{{Amount: &maximum}, {Amount: &one}}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ReadIntegerAggregate(db, NewReadQuery(), integerFields, &integerAggregateRow{}, "amount", "sum"); err == nil {
		t.Fatal("overflow silently wrapped/truncated")
	}
	if value := integerAggregate(t, db, NewReadQuery(), "amount", "max"); value == nil || *value != maximum {
		t.Fatal("maximum lost precision", value)
	}
	// The same fixed result tag used by count/group projections must survive a
	// naming strategy override; use a fresh ORM cache for that strategy.
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	named, err := gorm.Open(sqlite.New(sqlite.Config{Conn: pool, DriverName: "sqlite"}), &gorm.Config{NamingStrategy: upperCountNamer{}})
	if err != nil {
		t.Fatal(err)
	}
	if value := integerAggregate(t, named, NewReadQuery(), "amount", "max"); value == nil || *value != maximum {
		t.Fatal("integer result alias was renamed", value)
	}
}
func TestReadIntegerAggregateConcurrentBranches(t *testing.T) {
	db, _ := integerRows(t)
	base := ReadOrderBy(NewReadQuery(), "quantity", "desc")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				value, err := ReadIntegerAggregate(db, base, integerFields, &integerAggregateRow{}, "amount", "sum")
				if err != nil || value == nil || *value != 2 {
					t.Errorf("concurrent aggregate %v %v", value, err)
				}
			}
		}()
	}
	wg.Wait()
	if base.nodes != 0 || len(base.orders) != 1 {
		t.Fatal("aggregate mutated reusable query")
	}
}

func TestReadIntegerGroupsJoinedKeyAndValue(t *testing.T) {
	db, _ := integerRows(t)
	base := ReadJoin(NewReadQuery(), "owner", true)
	rows, err := ReadTextIntegerGroups(db, base, integerFields, &integerAggregateRow{}, "owner.label", "owner.balance", "sum", 10, 0)
	if err != nil || len(rows) != 2 || rows[0].Key != nil || rows[0].Value != nil || rows[1].Key == nil || *rows[1].Key != "owner" || rows[1].Value == nil || *rows[1].Value != 14 {
		t.Fatal("joined key/value aggregation did not preserve NULL or multiplicity", rows, err)
	}
	filtered := ReadHavingCount(ReadOrderByCount(base, "desc"), ">=", 2)
	rows, err = ReadTextIntegerGroups(db, filtered, integerFields, &integerAggregateRow{}, "owner.label", "owner.balance", "min", 1, 1)
	if err != nil || len(rows) != 1 || rows[0].Key == nil || *rows[0].Key != "owner" || rows[0].Value == nil || *rows[0].Value != 7 {
		t.Fatal("grouped ordering, HAVING and pagination changed", rows, err)
	}
}

func TestReadIntegerGroupsOrderByAggregate(t *testing.T) {
	db, _ := integerRows(t)
	base := NewReadQuery()
	for _, tc := range []struct {
		operation, direction string
		limit, offset        int
		want                 []string
	}{
		{"sum", "asc", 10, 0, []string{"金木犀' OR 1=1 --", "absent", "zero", "five"}},
		{"sum", "DESC", 2, 1, []string{"absent", "zero"}},
		{"min", "asc", 10, 0, []string{"金木犀' OR 1=1 --", "zero", "five", "absent"}},
		{"max", "desc", 10, 0, []string{"five", "zero", "金木犀' OR 1=1 --", "absent"}},
	} {
		plan := ReadOrderByAggregate(base, tc.direction)
		groups, err := ReadTextIntegerGroups(db, plan, integerFields, &integerAggregateRow{}, "name", "amount", tc.operation, tc.limit, tc.offset)
		if err != nil {
			t.Fatal(tc, err)
		}
		keys := make([]string, 0, len(groups))
		for _, group := range groups {
			if group.Key == nil {
				t.Fatal(tc, "unexpected NULL key")
			}
			keys = append(keys, *group.Key)
		}
		if !reflect.DeepEqual(keys, tc.want) {
			t.Errorf("%s %s: got %q, want %q", tc.operation, tc.direction, keys, tc.want)
		}
	}
	if base.valueOrder != "" {
		t.Fatal("ordering mutated reusable plan")
	}

	joined := ReadJoin(base, "owner", true)
	joined = ReadHavingCount(ReadOrderByAggregate(joined, "desc"), ">=", 2)
	groups, err := ReadTextIntegerGroups(db, joined, integerFields, &integerAggregateRow{}, "owner.label", "owner.balance", "max", 10, 0)
	if err != nil || len(groups) != 2 || groups[0].Key == nil || *groups[0].Key != "owner" || groups[1].Key != nil || groups[1].Value != nil {
		t.Fatal("joined order or HAVING lost its null semantics", groups, err)
	}
}

func TestReadAggregateOrderRejectsInvalidOptionsBeforeSQL(t *testing.T) {
	db := queryDB(t)
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("aggregate-order:validation", func(*gorm.DB) { calls++ })
	base := NewReadQuery()
	ordered := ReadOrderByAggregate(base, "asc")
	model := &integerAggregateRow{}
	for _, plan := range []*ReadQuery{ReadOrderByAggregate(base, "asc;DROP"), ReadOrderByCount(ordered, "desc")} {
		if _, err := ReadTextIntegerGroups(db, plan, integerFields, model, "name", "amount", "sum", 10, 0); err == nil {
			t.Fatal("invalid aggregate order executed")
		}
	}
	if _, err := ReadTextCountGroups(db, ordered, integerFields, model, "name", 10, 0); err == nil {
		t.Fatal("countBy accepted orderByAggregate")
	}
	if _, err := ReadIntegerAggregate(db, ordered, integerFields, model, "amount", "min"); err == nil {
		t.Fatal("scalar aggregate accepted orderByAggregate")
	}
	if calls != 0 {
		t.Fatal("invalid order ran an SQL query", calls)
	}
}

func TestReadIntegerGroupsRejectOverridesAndInvalidColumns(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	for _, spec := range [][3]string{{"name", "amount", ""}, {"name", "amount", "avg"}, {"name", "", "sum"}, {"quantity", "amount", "min"}, {"name", "total", "max"}, {"name", "owner.balance", "sum"}, {"name", "*", "sum"}} {
		if _, err := ReadTextIntegerGroups(db, base, integerFields, &integerAggregateRow{}, spec[0], spec[1], spec[2], 10, 0); err == nil {
			t.Errorf("accepted invalid group spec %v", spec)
		}
	}
	deferred := db.Scopes(func(tx *gorm.DB) *gorm.DB {
		t.Error("deferred scope must not run")
		return tx
	})
	for _, native := range []*gorm.DB{deferred, db.MapColumns(map[string]string{"kranbelk_integer": "wrong"}), db.Select("name"), db.Group("amount"), db.Preload("Owner")} {
		if _, err := ReadTextIntegerGroups(native, base, integerFields, &integerAggregateRow{}, "name", "amount", "sum", 10, 0); err == nil {
			t.Error("accepted native query-shape override")
		}
	}
}
