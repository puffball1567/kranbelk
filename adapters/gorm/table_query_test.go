package kranbelkgorm

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

func tableJoinFixture(t *testing.T) (*Execution, *gorm.DB) {
	t.Helper()
	execution, db, _ := executionFixture(t)
	statements := []string{
		`CREATE TABLE "order" (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, code INTEGER NOT NULL, name TEXT NOT NULL)`,
		`CREATE TABLE join_members (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, team_code INTEGER NOT NULL, name TEXT NOT NULL)`,
		`INSERT INTO "order" VALUES (1,7,10,'Alpha'),(2,7,11,'Empty'),(3,8,10,'Other tenant')`,
		`INSERT INTO join_members VALUES (1,7,10,'Alice'),(2,7,10,'Bob'),(3,8,10,'Carol')`,
	}
	for _, sql := range statements {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return execution, db
}

func TestTableJoinCompositeOnProjectionAndPaging(t *testing.T) {
	execution, _ := tableJoinFixture(t)
	root := NewTableQuery("order", "select").WhereSnapshot("tenant_id", "=", []byte("7"), nil)
	joined := root.Join("join_members", "m", "m.team_code", "select.code", true).On("m.tenant_id", "select.tenant_id")
	projection := joined.Column("select.name", "team_name").Column("m.name", "member_name").OrderBy("select.id", "asc").OrderBy("m.id", "asc")
	rows, err := ReadTableRows(execution, projection, 10, 0)
	if err != nil || len(rows) != 3 {
		t.Fatal("JOIN cardinality or composite equality changed", rows, err)
	}
	checkText := func(row TableRow, column, want string) {
		t.Helper()
		value, err := row.Text(column)
		if err != nil || value == nil || *value != want {
			t.Fatalf("wrong %s: %v, %v", column, value, err)
		}
	}
	checkText(rows[0], "member_name", "Alice")
	checkText(rows[1], "member_name", "Bob")
	checkText(rows[2], "team_name", "Empty")
	if empty, err := rows[2].Text("member_name"); empty != nil || err != nil {
		t.Fatal("LEFT JOIN NULL projection changed", empty, err)
	}
	if _, err := rows[0].Text("wrong_alias"); err == nil {
		t.Fatal("unknown result alias accepted")
	}
	page, err := ReadTableRows(execution, projection, 1, 1)
	if err != nil || len(page) != 1 {
		t.Fatal("page did not use the joined-row ordering", page, err)
	}
	checkText(page[0], "member_name", "Bob")
	for _, tc := range []struct {
		query *TableQuery
		want  int64
	}{
		{root, 2},
		{joined, 3},
		{joined.WhereNull("m.id", false), 1},
		{root.Join("join_members", "m", "m.team_code", "select.code", false).On("m.tenant_id", "select.tenant_id"), 2},
	} {
		count, err := CountTableRows(execution, tc.query)
		if err != nil || count != tc.want {
			t.Errorf("got count %d, want %d: %v", count, tc.want, err)
		}
	}
}

func TestTableJoinValidatesAndUsesCurrentTransaction(t *testing.T) {
	execution, db := tableJoinFixture(t)
	base := NewTableQuery("order", "t")
	joined := base.Join("join_members", "m", "t.code", "m.team_code", false)
	queries := 0
	if err := db.Callback().Query().Before("gorm:query").Register("table-join:count-queries", func(*gorm.DB) { queries++ }); err != nil {
		t.Fatal(err)
	}
	for _, plan := range []*TableQuery{
		NewTableQuery("order; DROP TABLE join_members", "t"),
		base.Join("join_members", "T", "t.code", "T.team_code", false),
		base.Join("join_members", "m", "m.id", "m.team_code", false),
		base.Join("join_members", "m", "q.id", "m.team_code", false),
		base.On("t.code", "t.id"),
		joined.Column("t.name", "member_name").Column("m.name", "Member_name"),
		joined.WhereSnapshot("m.name", "= ? OR 1=1", []byte(`"Alice"`), nil),
		joined.WhereSnapshot("m.name", "=", []byte(`{"bad":true}`), nil),
	} {
		if _, err := CountTableRows(execution, plan); err == nil {
			t.Error("invalid table query accepted")
		}
	}
	if _, err := ReadTableRows(execution, joined, 1, 0); err == nil {
		t.Fatal("read without projection accepted")
	}
	if queries != 0 {
		t.Fatal("invalid plan executed SQL", queries)
	}
	plan := joined.On("m.tenant_id", "t.tenant_id").WhereSnapshot("m.name", "=", []byte(`"O'Hara -- literal"`), nil)
	abort := errors.New("rollback joined query")
	err := execution.Transaction(func() error {
		if _, err := execution.Connection().ExecContext(execution.Context(), "INSERT INTO join_members VALUES (4,7,10,?)", "O'Hara -- literal"); err != nil {
			return err
		}
		count, err := CountTableRows(execution, plan)
		if err != nil || count != 1 {
			t.Fatal("JOIN did not use the active transaction and bound literal", count, err)
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if count, err := CountTableRows(execution, plan); err != nil || count != 0 {
		t.Fatal("JOIN retained a rolled-back session", count, err)
	}
}
