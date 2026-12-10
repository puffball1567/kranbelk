package kranbelkgorm

import (
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var noteReadFields = []ReadField{{"id", "ID"}, {"title", "Title"}, {"accountID", "AccountID"}}

func notePlan(t *testing.T, db *gorm.DB, plan *ReadQuery) *gorm.DB {
	t.Helper()
	query, err := ApplyReadQuery(db, plan, noteReadFields, &sqliteNote{})
	if err != nil {
		t.Fatal(err)
	}
	return query
}

func TestReadJoinRootShapeCountOrderAndPreload(t *testing.T) {
	db, accounts, notes := relationRows(t)
	base := NewReadQuery()
	joined := ReadJoin(base, "account", false)
	selected := readWhere(joined, "Account.name", "=", "A")
	selected = ReadOrderBy(selected, "account.id", "desc")
	var rows []sqliteNote
	if err := notePlan(t, db, selected).Preload("Account").Find(&rows).Error; err != nil || len(rows) != 2 || rows[1].ID != notes[1].ID || rows[1].Title != "second" || rows[1].AccountID != accounts[0].ID || rows[1].Account.Name != "A" {
		t.Fatal("join changed root columns, root order tie-break or preload", rows, err)
	}
	var count int64
	if err := notePlan(t, db, selected).Count(&count).Error; err != nil || count != 2 {
		t.Fatal(count, err)
	}
	rows = nil
	if err := notePlan(t, db, selected).Limit(1).Offset(1).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].ID != notes[1].ID {
		t.Fatal(rows, err)
	}
	rows = nil
	if err := notePlan(t, db, base).Find(&rows).Error; err != nil || len(rows) != 3 {
		t.Fatal("builder mutated base", err)
	}
	guarded := ReadRequireID(ReadOrWhereSnapshot(readWhere(joined, "account.name", "=", "A"), "account.name", "=", []byte(`"B"`), nil), notes[2].ID)
	if err := notePlan(t, db, guarded).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("join OR bypassed ID", count, err)
	}
	combined := ReadHas(selected, "account.notes", false, false)
	if err := notePlan(t, db, combined).Count(&count).Error; err != nil || count != 2 {
		t.Fatal("join/EXISTS alias collision", count, err)
	}
	aliased := db.Table("gorm_test_notes AS kranbelk_related_1")
	if err := notePlan(t, aliased, combined).Find(&rows).Error; err != nil {
		t.Fatal("root alias collided", err)
	}
	dry := notePlan(t, db.Session(&gorm.Session{DryRun: true}), readWhere(joined, "title", "=", notes[0].Title)).Find(&[]sqliteNote{})
	if dry.Error != nil || strings.Contains(dry.Statement.SQL.String(), notes[0].Title) || len(dry.Statement.Vars) != 1 {
		t.Fatal("join interpolated values", dry.Error)
	}
}

func TestReadLeftJoinNullNestedAndGroups(t *testing.T) {
	db := queryDB(t)
	if err := db.AutoMigrate(&relatedTree{}); err != nil {
		t.Fatal(err)
	}
	root := relatedTree{Label: "root"}
	if err := db.Create(&root).Error; err != nil {
		t.Fatal(err)
	}
	child := relatedTree{Label: "child", ParentID: &root.ID}
	if err := db.Create(&child).Error; err != nil {
		t.Fatal(err)
	}
	leaf := relatedTree{Label: "leaf", ParentID: &child.ID}
	if err := db.Create(&leaf).Error; err != nil {
		t.Fatal(err)
	}
	fields := []ReadField{{"id", "ID"}, {"label", "Label"}, {"parentID", "ParentID"}}
	run := func(plan *ReadQuery) []relatedTree {
		t.Helper()
		q, err := ApplyReadQuery(db, plan, fields, &relatedTree{})
		if err != nil {
			t.Fatal(err)
		}
		var rows []relatedTree
		if err := q.Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}
	base := ReadJoin(NewReadQuery(), "parent", true)
	if rows := run(base); len(rows) != 3 || rows[0].ID != root.ID {
		t.Fatal(rows)
	}
	if rows := run(ReadWhereNull(base, "parent.id", false)); len(rows) != 1 || rows[0].ID != root.ID {
		t.Fatal(rows)
	}
	if rows := run(ReadWhereNull(base, "parent.id", true)); len(rows) != 2 {
		t.Fatal(rows)
	}
	nested := ReadJoin(base, "Parent.parent", true)
	if rows := run(readWhere(nested, "parent.Parent.label", "=", "root")); len(rows) != 1 || rows[0].ID != leaf.ID {
		t.Fatal(rows)
	}
	if rows := run(ReadJoin(base, "parent.parent", false)); len(rows) != 1 || rows[0].ID != leaf.ID {
		t.Fatal("prefix join kind changed", rows)
	}
	group := ReadOrWhereNull(readWhere(NewReadQuery(), "parent.label", "=", "root"), "parent.id", false)
	if rows := run(ReadGroup(base, group, false)); len(rows) != 2 || rows[1].ID != child.ID {
		t.Fatal(rows)
	}
	if rows := run(ReadJoin(nested, "parent", true)); len(rows) != 3 {
		t.Fatal("duplicate join multiplied rows", rows)
	}
}

func TestReadJoinValidationBeforeSQLAndBounds(t *testing.T) {
	db, _, _ := relationRows(t)
	base := NewReadQuery()
	joined := ReadJoin(base, "account", false)
	invalid := []*ReadQuery{
		ReadJoin(base, "missing", false), ReadJoin(base, "account.notes", false), ReadJoin(base, "account;DROP", false), ReadJoin(base, "account..notes", false), ReadJoin(nil, "account", false),
		ReadJoin(joined, "Account", true), readWhere(base, "account.name", "=", "A"), readWhere(joined, "account.missing", "=", "A"), readWhere(joined, "account.name", "=", true), ReadOrderBy(joined, "account.name;drop", "asc"),
		ReadGroup(base, joined, false), ReadWhereHas(base, "account", readWhere(joined, "name", "=", "A"), false, false),
	}
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("join:validation", func(*gorm.DB) { calls++ })
	for index, plan := range invalid {
		if _, err := ApplyReadQuery(db, plan, noteReadFields, &sqliteNote{}); err == nil {
			t.Errorf("invalid join %d accepted", index)
		}
	}
	for _, native := range []*gorm.DB{db.Joins("Account"), db.Select("id"), db.Omit("title"), db.Distinct("id"), db.Group("id"), db.Clauses(clause.Select{Columns: []clause.Column{{Name: "id"}}}), db.Clauses(clause.From{Tables: []clause.Table{{Name: "gorm_test_notes"}}})} {
		if _, err := ApplyReadQuery(native, joined, noteReadFields, &sqliteNote{}); err == nil {
			t.Error("native shape override accepted")
		}
	}
	if calls != 0 {
		t.Fatal("validation ran SQL", calls)
	}
	path := strings.TrimSuffix(strings.Repeat("parent.", 8), ".")
	fields := []ReadField{{"id", "ID"}, {"label", "Label"}}
	if _, err := ApplyReadQuery(db, ReadJoin(base, path, true), fields, &relatedTree{}); err != nil {
		t.Fatal("8 hops rejected", err)
	}
	if ReadJoin(base, path+".parent", true).err == nil {
		t.Fatal("9 hops accepted")
	}
	wide := ReadJoin(base, path, true)
	for i := 0; i < 56; i++ {
		wide = ReadWhereNull(wide, "label", false)
	}
	if wide.err != nil || ReadWhereNull(wide, "label", false).err == nil {
		t.Fatal("joins bypassed shared node budget")
	}
	// All paths remain within the hop bound, so this exercises the independent
	// path-count bound rather than failing on a ninth hop first.
	for index, path := range []string{"parent", "Parent", "parent.parent", "Parent.parent", "parent.Parent", "Parent.Parent", "parent.parent.parent", "Parent.parent.parent", "parent.Parent.parent"} {
		base = ReadJoin(base, path, true)
		if index < 8 && base.err != nil {
			t.Fatal("eight bounded path requests rejected", base.err)
		}
	}
	if base.err == nil {
		t.Fatal("join path limit bypassed")
	}
	if _, err := ApplyReadQuery(db, ReadJoin(NewReadQuery(), "owner", false), fields, &joinScopedChild{}); err == nil {
		t.Fatal("implicit target scope accepted")
	}
}

type joinScopedChild struct {
	ID      uint64
	OwnerID uint64
	Owner   joinScopedOwner `gorm:"foreignKey:OwnerID"`
}
type joinScopedOwner struct {
	ID        uint64
	DeletedAt gorm.DeletedAt
}
type joinNonPrimaryOwner struct {
	ID   uint64
	Code string
}
type joinNonPrimaryChild struct {
	ID        uint64
	OwnerCode string
	Owner     joinNonPrimaryOwner `gorm:"foreignKey:OwnerCode;references:Code"`
}
type joinCompositeOwner struct {
	ID   uint64 `gorm:"primaryKey;autoIncrement:false"`
	Zone string `gorm:"primaryKey"`
}
type joinCompositeChild struct {
	ID        uint64
	OwnerID   uint64
	OwnerZone string
	Owner     joinCompositeOwner `gorm:"foreignKey:OwnerID,OwnerZone;references:ID,Zone"`
}

func TestReadJoinRefusesNonPrimaryAndCompositeTargets(t *testing.T) {
	db := queryDB(t)
	plan := ReadJoin(NewReadQuery(), "owner", false)
	fields := []ReadField{{"id", "ID"}}
	if _, err := ApplyReadQuery(db, plan, fields, &joinNonPrimaryChild{}); err == nil {
		t.Fatal("non-primary reference may multiply root rows")
	}
	if _, err := ApplyReadQuery(db, plan, fields, &joinCompositeChild{}); err == nil {
		t.Fatal("composite reference accepted")
	}
}

func TestReadJoinConcurrentImmutableReuse(t *testing.T) {
	db, _, _ := relationRows(t)
	plan := readWhere(ReadJoin(NewReadQuery(), "account", false), "account.name", "=", "A")
	db = db.Session(&gorm.Session{DryRun: true})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				q, err := ApplyReadQuery(db, plan, noteReadFields, &sqliteNote{})
				if err != nil {
					t.Error(err)
					return
				}
				if err := q.Find(&[]sqliteNote{}).Error; err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
}
