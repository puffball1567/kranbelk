package kranbelkgorm

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestRootProjectionSelectsOnlyRequestedColumnsWithJoin(t *testing.T) {
	db, _ := integerRows(t)
	base := ReadOrderBy(ReadJoin(NewReadQuery(), "owner", true), "owner.balance", "desc")
	plan, err := ApplyRootProjection(db.Session(&gorm.Session{DryRun: true}), base, integerFields, &integerAggregateRow{}, []string{"name", "amount"}, 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	var rows []integerAggregateRow
	result := plan.Find(&rows)
	sql := result.Statement.SQL.String()
	selectSQL, _, _ := strings.Cut(sql, " FROM ")
	if result.Error != nil || selectSQL != "SELECT `integer_aggregate_rows`.`name`,`integer_aggregate_rows`.`amount`" || !strings.Contains(sql, "LEFT JOIN") || !strings.Contains(sql, "ORDER BY") || !strings.Contains(sql, "LIMIT 3 OFFSET 1") {
		t.Fatal(sql, result.Error)
	}
	// Reusing the plan for a full read must retain all root columns.
	full, err := ApplyReadQuery(db, base, integerFields, &integerAggregateRow{})
	if err != nil {
		t.Fatal(err)
	}
	rows = nil
	if err := full.Find(&rows).Error; err != nil || len(rows) != 4 || rows[0].ID == 0 || rows[0].OwnerID == nil {
		t.Fatal(rows, err)
	}
}

func TestRootProjectionRejectsAmbiguousFieldsAndNativeShape(t *testing.T) {
	db := queryDB(t)
	plan := NewReadQuery()
	for _, fields := range [][]string{nil, {"*"}, {"owner.balance"}, {"amount", "amount"}, {"unknown"}, {"name AS amount"}} {
		if _, err := ApplyRootProjection(db, plan, integerFields, &integerAggregateRow{}, fields, 1, 0); err == nil {
			t.Errorf("accepted invalid fields %v", fields)
		}
	}
	deferred := db.Scopes(func(tx *gorm.DB) *gorm.DB {
		t.Error("deferred scope must not run")
		return tx
	})
	for _, native := range []*gorm.DB{deferred, db.Select("name"), db.Preload("Owner"), db.Group("amount"), db.Limit(1), db.MapColumns(map[string]string{"name": "amount"})} {
		if _, err := ApplyRootProjection(native, plan, integerFields, &integerAggregateRow{}, []string{"name"}, 1, 0); err == nil {
			t.Error("accepted unsupported native query shape")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ApplyRootProjection(db.WithContext(ctx), plan, integerFields, &integerAggregateRow{}, []string{"name"}, 1, 0); !errors.Is(err, context.Canceled) {
		t.Fatal("lost cancellation", err)
	}
}

func TestJoinedProjectionUsesFixedAliasesAndKeepsNull(t *testing.T) {
	db, seeded := integerRows(t)
	base := ReadJoin(NewReadQuery(), "owner", true)
	spec := []ReadProjectionColumn{{"name", "string"}, {"owner.balance", "int64"}, {"owner.id", "uint64"}}
	type dto struct {
		Name    string  `gorm:"column:kranbelk_p1"`
		Balance *int64  `gorm:"column:kranbelk_p2"`
		OwnerID *uint64 `gorm:"column:kranbelk_p3"`
	}
	plan, err := ApplyJoinedProjection(db, base, integerFields, &integerAggregateRow{}, spec, 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	var result []dto
	if err := plan.Find(&result).Error; err != nil || len(result) != 4 {
		t.Fatal(result, err)
	}
	if result[0].Name != seeded[0].Name || result[0].Balance == nil || *result[0].Balance != 7 || result[0].OwnerID == nil || *result[0].OwnerID != *seeded[0].OwnerID || result[2].Balance != nil || result[2].OwnerID != nil {
		t.Fatal("joined aliases or nullable values were lost", result)
	}
	dry, err := ApplyJoinedProjection(db.Session(&gorm.Session{DryRun: true}), base, integerFields, &integerAggregateRow{}, spec, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	query := dry.Find(&[]dto{})
	selectSQL, _, _ := strings.Cut(query.Statement.SQL.String(), " FROM ")
	if query.Error != nil || selectSQL != "SELECT `integer_aggregate_rows`.`name` AS `kranbelk_p1`,`kranbelk_related_1`.`balance` AS `kranbelk_p2`,`kranbelk_related_1`.`id` AS `kranbelk_p3`" {
		t.Fatal(query.Statement.SQL.String(), query.Error)
	}
}

func TestJoinedProjectionValidatesPathsAndTypes(t *testing.T) {
	db := queryDB(t)
	base := ReadJoin(NewReadQuery(), "owner", true)
	for _, spec := range [][]ReadProjectionColumn{
		{{"owner.balance", "uint64"}}, {{"owner.unknown", "int64"}}, {{"owner.balance", ""}},
		{{"owner.balance", "int64"}, {"Owner.balance", "int64"}}, {{"owner.balance AS other", "int64"}},
	} {
		if _, err := ApplyJoinedProjection(db, base, integerFields, &integerAggregateRow{}, spec, 1, 0); err == nil {
			t.Errorf("accepted invalid projection %v", spec)
		}
	}
	if _, err := ApplyJoinedProjection(db, NewReadQuery(), integerFields, &integerAggregateRow{}, []ReadProjectionColumn{{"owner.balance", "int64"}}, 1, 0); err == nil {
		t.Fatal("selected an association without a JOIN")
	}
}
