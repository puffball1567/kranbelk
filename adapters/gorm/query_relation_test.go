package kranbelkgorm

import (
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func relationRows(t *testing.T) (*gorm.DB, []sqliteAccount, []sqliteNote) {
	t.Helper()
	db := queryDB(t)
	if err := db.AutoMigrate(&sqliteAccount{}, &sqliteNote{}); err != nil {
		t.Fatal(err)
	}
	accounts := []sqliteAccount{{Name: "A"}, {Name: "B"}, {Name: "C"}}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	notes := []sqliteNote{{AccountID: accounts[0].ID, Title: "金木犀' OR 1=1 --"}, {AccountID: accounts[0].ID, Title: "second"}, {AccountID: accounts[1].ID, Title: "other"}}
	if err := db.Create(&notes).Error; err != nil {
		t.Fatal(err)
	}
	return db, accounts, notes
}
func TestReadRelatedExistenceFilteringAndPaging(t *testing.T) {
	db, accounts, notes := relationRows(t)
	base := NewReadQuery()
	var found []sqliteAccount
	has := ReadHas(base, "notes", false, false)
	if err := accountPlan(t, db, has).Find(&found).Error; err != nil || len(found) != 2 {
		t.Fatal("has-many duplicated root rows", found, err)
	}
	found = nil
	if err := accountPlan(t, db, has).Limit(1).Offset(1).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != accounts[1].ID {
		t.Fatal("related paging lost root row", found, err)
	}
	target := readWhere(NewReadQuery(), "title", "=", notes[0].Title)
	filtered := ReadWhereHas(base, "Notes", target, false, false)
	found = nil
	if err := accountPlan(t, db, filtered).Preload("Notes").Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != accounts[0].ID || len(found[0].Notes) != 2 {
		t.Fatal("filter affected preload contents", found, err)
	}
	var count int64
	if err := accountPlan(t, db, filtered).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("related count inflated", count, err)
	}
	missing := ReadWhereHas(base, "notes", target, true, false)
	found = nil
	if err := accountPlan(t, db, missing).Find(&found).Error; err != nil || len(found) != 2 || found[0].ID != accounts[1].ID {
		t.Fatal("whereDoesntHave lost unmatched/empty owners", found, err)
	}
	none := ReadHas(base, "notes", true, false)
	found = nil
	if err := accountPlan(t, db, none).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != accounts[2].ID {
		t.Fatal("doesntHave wrong", found, err)
	}
	repeated := ReadWhereHas(filtered, "notes", readWhere(NewReadQuery(), "title", "=", "second"), false, false)
	found = nil
	if err := accountPlan(t, db, repeated).Find(&found).Error; err != nil || len(found) != 1 {
		t.Fatal("independent existential filters lost", found, err)
	}
	nested := ReadWhereHas(base, "notes.account", readWhere(NewReadQuery(), "name", "=", "A"), false, false)
	found = nil
	if err := accountPlan(t, db, nested).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != accounts[0].ID {
		t.Fatal("nested association path wrong", found, err)
	}
	aliased := db.Table("gorm_test_accounts AS kranbelk_related_1")
	found = nil
	if err := accountPlan(t, aliased, filtered).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != accounts[0].ID {
		t.Fatal("subquery alias shadowed root", found, err)
	}
	guarded := ReadRequireID(ReadHas(readWhere(base, "name", "=", "A"), "notes", false, true), accounts[1].ID)
	found = nil
	if err := accountPlan(t, db, guarded).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != accounts[1].ID {
		t.Fatal("related OR bypassed ID", found, err)
	}
	dry := accountPlan(t, db.Session(&gorm.Session{DryRun: true}), filtered).Find(&[]sqliteAccount{})
	if dry.Error != nil || strings.Contains(dry.Statement.SQL.String(), notes[0].Title) || len(dry.Statement.Vars) != 1 || dry.Statement.Vars[0] != notes[0].Title {
		t.Fatal("related query interpolated value", dry.Error)
	}
}
func TestReadRelatedBelongsToAndValidation(t *testing.T) {
	db, _, notes := relationRows(t)
	fields := []ReadField{{"id", "ID"}, {"title", "Title"}, {"accountID", "AccountID"}}
	plan := ReadWhereHas(NewReadQuery(), "account", readWhere(NewReadQuery(), "name", "=", "A"), false, false)
	query, err := ApplyReadQuery(db, plan, fields, &sqliteNote{})
	if err != nil {
		t.Fatal(err)
	}
	var found []sqliteNote
	if err := query.Find(&found).Error; err != nil || len(found) != 2 || found[0].ID != notes[0].ID {
		t.Fatal("belongs-to correlation reversed", found, err)
	}
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("related:validation", func(*gorm.DB) { calls++ })
	base := NewReadQuery()
	cases := []*ReadQuery{ReadHas(base, "missing", false, false), ReadHas(base, "notes.missing", false, false), ReadHas(base, "notes;DROP", false, false), ReadHas(base, "notes..account", false, false), ReadWhereHas(base, "notes", nil, false, false), ReadWhereHas(base, "notes", NewReadQuery(), false, false), ReadWhereHas(base, "notes", readWhere(base, "name", "=", "root-only"), false, false), ReadWhereHas(base, "notes", readWhere(base, "title", "=", true), false, false), ReadWhereHas(base, "notes", ReadOrderBy(readWhere(base, "title", "=", "x"), "title", "asc"), false, false)}
	depth := "notes.account.notes.account.notes.account.notes.account"
	if _, err := ApplyReadQuery(db, ReadHas(base, depth, false, false), accountReadFields, &sqliteAccount{}); err != nil {
		t.Fatal("8 relation hops rejected", err)
	}
	cases = append(cases, ReadHas(base, depth+".notes", false, false))
	child := readWhere(base, "title", "=", "x")
	for i := 0; i < 8; i++ {
		child = ReadGroup(NewReadQuery(), child, false)
	}
	cases = append(cases, ReadWhereHas(base, "notes", child, false, false))
	for i, invalid := range cases {
		if _, err := ApplyReadQuery(db, invalid, accountReadFields, &sqliteAccount{}); err == nil {
			t.Errorf("invalid related query %d accepted", i)
		}
	}
	if calls != 0 {
		t.Fatal("related validation executed SQL", calls)
	}
}

type relatedTree struct {
	ID       uint64
	Label    string
	ParentID *uint64
	Parent   *relatedTree  `gorm:"foreignKey:ParentID"`
	Children []relatedTree `gorm:"foreignKey:ParentID"`
}

func TestReadRelatedSelfCorrelation(t *testing.T) {
	db := queryDB(t)
	if err := db.AutoMigrate(&relatedTree{}); err != nil {
		t.Fatal(err)
	}
	root := relatedTree{Label: "root"}
	if err := db.Create(&root).Error; err != nil {
		t.Fatal(err)
	}
	leaf := relatedTree{Label: "leaf", ParentID: &root.ID}
	if err := db.Create(&leaf).Error; err != nil {
		t.Fatal(err)
	}
	fields := []ReadField{{"id", "ID"}, {"label", "Label"}}
	plan := ReadWhereHas(NewReadQuery(), "children.parent", readWhere(NewReadQuery(), "label", "=", "root"), false, false)
	query, err := ApplyReadQuery(db, plan, fields, &relatedTree{})
	if err != nil {
		t.Fatal(err)
	}
	var rows []relatedTree
	if err := query.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].ID != root.ID {
		t.Fatal("self alias correlation wrong", rows, err)
	}
}

type relatedSoftOwner struct {
	ID       uint64
	Children []relatedSoftChild `gorm:"foreignKey:OwnerID"`
}
type relatedSoftChild struct {
	ID        uint64
	OwnerID   uint64
	DeletedAt gorm.DeletedAt
}

func TestReadRelatedImplicitScopesRefused(t *testing.T) {
	db := queryDB(t)
	if _, err := ApplyReadQuery(db, ReadHas(NewReadQuery(), "children", false, false), []ReadField{{"id", "ID"}}, &relatedSoftOwner{}); err == nil {
		t.Fatal("target implicit query clauses silently ignored")
	}
}
func TestReadRelatedConcurrentPlanReuse(t *testing.T) {
	db := queryDB(t)
	base := ReadWhereHas(NewReadQuery(), "notes", readWhere(NewReadQuery(), "title", "=", "金木犀"), false, false)
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			query, err := ApplyReadQuery(db.Session(&gorm.Session{DryRun: true}), ReadRequireID(base, uint64(i+1)), accountReadFields, &sqliteAccount{})
			if err != nil {
				t.Error(err)
				return
			}
			result := query.Find(&[]sqliteAccount{})
			if result.Error != nil {
				t.Error(result.Error)
			}
		}(i)
	}
	workers.Wait()
	if base.nodes != 2 || len(base.requiredIDs) != 0 {
		t.Fatal("related plan changed during concurrent reuse")
	}
}
