package kranbelkgorm

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func accountCursor(t *testing.T, db *gorm.DB, plan *ReadQuery, limit int, token string) *ReadCursorWindow {
	t.Helper()
	window, err := ApplyReadCursor(db, plan, accountReadFields, &sqliteAccount{}, limit, token)
	if err != nil {
		t.Fatal(err)
	}
	return window
}
func cursorAccounts(t *testing.T, window *ReadCursorWindow) []sqliteAccount {
	t.Helper()
	var rows []sqliteAccount
	if err := window.Database().Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}
func cursorToken(t *testing.T, window *ReadCursorWindow, id uint64) string {
	t.Helper()
	token, err := window.NextCursor(id)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestReadCursorSeeksAcrossDeletedBoundaryAndInsertedRows(t *testing.T) {
	db, accounts, _ := relationRows(t)
	base := NewReadQuery()
	first := accountCursor(t, db, base, 2, "")
	rows := cursorAccounts(t, first)
	if len(rows) != 3 || rows[0].ID != accounts[0].ID || rows[1].ID != accounts[1].ID {
		t.Fatal("limit+1 lookahead wrong", rows)
	}
	token := cursorToken(t, first, rows[1].ID)
	if err := db.Delete(&sqliteNote{}, "account_id IN ?", []uint64{accounts[0].ID, accounts[1].ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&sqliteAccount{}, []uint64{accounts[0].ID, accounts[1].ID}).Error; err != nil {
		t.Fatal(err)
	}
	added := sqliteAccount{Name: "D"}
	if err := db.Create(&added).Error; err != nil {
		t.Fatal(err)
	}
	second := cursorAccounts(t, accountCursor(t, db, base, 2, token))
	if len(second) != 2 || second[0].ID != accounts[2].ID || second[1].ID != added.ID {
		t.Fatal("deleted boundary skipped remaining rows", second)
	}
	dry := accountCursor(t, db.Session(&gorm.Session{DryRun: true}), base, 2, token).Database().Find(&[]sqliteAccount{})
	sql := dry.Statement.SQL.String()
	if strings.Contains(sql, "OFFSET") || !strings.Contains(sql, ">") || len(dry.Statement.Vars) != 1 || dry.Statement.Vars[0] != accounts[1].ID {
		t.Fatal("cursor must bind seek with a bounded limit and no OFFSET", sql, dry.Statement.Vars)
	}
	if base.cursor != nil || base.nodes != 0 || base.parameters != 0 {
		t.Fatal("cursor mutated reusable query")
	}
}

func TestReadCursorDescendingAndGuardsAroundOR(t *testing.T) {
	db, accounts, _ := relationRows(t)
	descending := ReadOrderBy(NewReadQuery(), "id", "desc")
	first := accountCursor(t, db, descending, 1, "")
	rows := cursorAccounts(t, first)
	if len(rows) != 2 || rows[0].ID != accounts[2].ID || rows[1].ID != accounts[1].ID {
		t.Fatal(rows)
	}
	next := cursorAccounts(t, accountCursor(t, db, descending, 2, cursorToken(t, first, rows[0].ID)))
	if len(next) != 2 || next[0].ID != accounts[1].ID || next[1].ID != accounts[0].ID {
		t.Fatal("descending seek reversed", next)
	}
	seed := accountCursor(t, db, NewReadQuery(), 1, "")
	token := cursorToken(t, seed, accounts[0].ID)
	plan := ReadOrWhereSnapshot(readWhere(NewReadQuery(), "name", "=", "A"), "name", "=", []byte(`"C"`), nil)
	scoped := db.Where("id = ?", accounts[0].ID).Or("id = ?", accounts[2].ID)
	filtered := cursorAccounts(t, accountCursor(t, scoped, plan, 2, token))
	if len(filtered) != 1 || filtered[0].ID != accounts[2].ID {
		t.Fatal("OR bypassed seek/native restriction", filtered)
	}
	guarded := ReadRequireID(plan, accounts[0].ID)
	if rows := cursorAccounts(t, accountCursor(t, db, guarded, 2, token)); len(rows) != 0 {
		t.Fatal("seek bypassed required ID", rows)
	}
}

func TestReadCursorComposesWithJoinExistenceAndPreload(t *testing.T) {
	db, _, notes := relationRows(t)
	plan := ReadHas(readWhere(ReadJoin(NewReadQuery(), "account", false), "account.name", "=", "A"), "account.notes", false, false)
	first, err := ApplyReadCursor(db.Table("gorm_test_notes AS kranbelk_related_1"), plan, noteReadFields, &sqliteNote{}, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []sqliteNote
	if err := first.Database().Preload("Account").Find(&rows).Error; err != nil || len(rows) != 2 || rows[0].Title != notes[0].Title || rows[1].ID != notes[1].ID || rows[1].Account.Name != "A" {
		t.Fatal("join cursor lost root/preload", rows, err)
	}
	next, err := ApplyReadCursor(db, plan, noteReadFields, &sqliteNote{}, 1, cursorToken(t, first, rows[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	rows = nil
	if err := next.Database().Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].ID != notes[1].ID {
		t.Fatal(rows, err)
	}
}

func TestReadCursorValidationBeforeSQL(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	seed := accountCursor(t, db, base, 1, "")
	token := cursorToken(t, seed, 123)
	calls := 0
	db.Callback().Query().Before("gorm:query").Register("cursor:validation", func(*gorm.DB) { calls++ })
	cases := []struct {
		plan  *ReadQuery
		limit int
		token string
	}{
		{base, 0, ""}, {base, 101, ""}, {base, math.MaxInt, ""}, {nil, 1, ""}, {base, 1, "bad"}, {base, 1, strings.Repeat("x", 4096)}, {base, 1, token + "="}, {base, 1, strings.Repeat("A", 56)},
		{ReadOrderBy(base, "name", "asc"), 1, ""}, {ReadOrderBy(ReadOrderBy(base, "id", "asc"), "id", "asc"), 1, ""}, {ReadOrderBy(base, "id", "desc"), 1, token}, {readWhere(base, "missing", "=", "A"), 1, ""},
	}
	payload, _ := base64.RawURLEncoding.DecodeString(token)
	for _, offset := range []int{0, 1, 2, 41} {
		altered := append([]byte(nil), payload...)
		if offset == 41 {
			binary.BigEndian.PutUint64(altered[34:], 0)
		} else {
			altered[offset] ^= 2
		}
		cases = append(cases, struct {
			plan  *ReadQuery
			limit int
			token string
		}{base, 1, base64.RawURLEncoding.EncodeToString(altered)})
	}
	for index, c := range cases {
		if _, err := ApplyReadCursor(db, c.plan, accountReadFields, &sqliteAccount{}, c.limit, c.token); err == nil {
			t.Errorf("invalid cursor %d accepted", index)
		}
	}
	for _, scoped := range []*gorm.DB{db.Order("id ASC"), db.Limit(1), db.Offset(2), db.Select("id"), db.Omit("name"), db.Group("id"), db.Distinct("id"), db.Joins("Notes"), db.Raw("SELECT 1")} {
		if _, err := ApplyReadCursor(scoped, base, accountReadFields, &sqliteAccount{}, 1, ""); err == nil {
			t.Error("native query override accepted")
		}
	}
	if _, err := ApplyReadCursor(db, base, noteReadFields, &sqliteNote{}, 1, token); err == nil {
		t.Fatal("cross-Entity cursor accepted")
	}
	if _, err := ApplyReadCursor(db, base, accountReadFields, &joinCompositeOwner{}, 1, ""); err == nil {
		t.Fatal("composite root accepted")
	}
	if _, err := ApplyReadCursor(db, base, accountReadFields, &struct{ ID int64 }{}, 1, ""); err == nil {
		t.Fatal("non-uint64 root accepted")
	}
	if _, err := ApplyReadCursor[sqliteAccount](db, base, accountReadFields, nil, 1, ""); err == nil {
		t.Fatal("nil model accepted")
	}
	if _, err := ApplyReadCursor[sqliteAccount](nil, base, accountReadFields, &sqliteAccount{}, 1, ""); err == nil {
		t.Fatal("nil DB accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ApplyReadCursor(db.WithContext(ctx), base, accountReadFields, &sqliteAccount{}, 1, ""); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	if calls != 0 {
		t.Fatal("invalid cursors executed SQL", calls)
	}
}

func TestReadCursorExactIDsAndStableBudgets(t *testing.T) {
	db := queryDB(t)
	base := NewReadQuery()
	window := accountCursor(t, db, base, 100, "")
	token := cursorToken(t, window, math.MaxUint64)
	payload, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(token) != 56 || binary.BigEndian.Uint64(payload[34:]) != math.MaxUint64 {
		t.Fatal("cursor truncated uint64", err)
	}
	if _, err := ApplyReadCursor(db, base, accountReadFields, &sqliteAccount{}, 100, token); err != nil {
		t.Fatal("exact uint64 position rejected", err)
	}
	if _, err := window.NextCursor(0); err == nil {
		t.Fatal("zero ID accepted")
	}
	var absent *ReadCursorWindow
	if _, err := absent.NextCursor(1); err == nil {
		t.Fatal("nil window accepted")
	}
	wide := base
	for i := 0; i < 63; i++ {
		wide = ReadWhereNull(wide, "name", false)
	}
	accountCursor(t, db, wide, 1, "")
	accountCursor(t, db, wide, 1, cursorToken(t, window, 1))
	if _, err := ApplyReadCursor(db, ReadWhereNull(wide, "name", false), accountReadFields, &sqliteAccount{}, 1, ""); err == nil {
		t.Fatal("cursor bypassed node budget")
	}
	many := base
	for i := 0; i < 5; i++ {
		many = readWhereIn(many, "id", make([]uint64, 100))
	}
	many = readWhereIn(many, "id", make([]uint64, 11))
	accountCursor(t, db, many, 1, "")
	accountCursor(t, db, many, 1, cursorToken(t, window, 1))
	if _, err := ApplyReadCursor(db, readWhere(many, "name", "=", "A"), accountReadFields, &sqliteAccount{}, 1, ""); err == nil {
		t.Fatal("cursor bypassed parameter budget")
	}
}

func TestReadCursorConcurrentReuse(t *testing.T) {
	db := queryDB(t).Session(&gorm.Session{DryRun: true})
	db = db.Where("name = ?", "A").Or("name = ?", "B")
	plan := ReadOrWhereSnapshot(readWhere(NewReadQuery(), "name", "=", "A"), "name", "=", []byte(`"B"`), nil)
	token := cursorToken(t, accountCursor(t, db, plan, 1, ""), 1)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				window, err := ApplyReadCursor(db, plan, accountReadFields, &sqliteAccount{}, 2, token)
				if err != nil {
					t.Error(err)
					return
				}
				result := window.Database().Find(&[]sqliteAccount{})
				if result.Error != nil {
					t.Error(result.Error)
				}
			}
		}()
	}
	wg.Wait()
	if plan.cursor != nil || plan.nodes != 2 || plan.parameters != 2 {
		t.Fatal("shared query changed")
	}
}

func TestReadOrderedCursorSeeksOutsideORAndBindsTextKey(t *testing.T) {
	db, accounts, _ := relationRows(t)
	base := ReadOrderBy(NewReadQuery(), "name", "asc")
	seed, err := ApplyReadOrderedCursor(db, base, accountReadFields, &sqliteAccount{}, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	token, err := seed.NextCursorFrom(accounts[0])
	if err != nil {
		t.Fatal(err)
	}
	plan := ReadOrWhereSnapshot(readWhere(base, "name", "=", "A"), "name", "=", []byte(`"C"`), nil)
	scoped := db.Where("id = ?", accounts[0].ID).Or("id = ?", accounts[2].ID)
	window, err := ApplyReadOrderedCursor(scoped, plan, accountReadFields, &sqliteAccount{}, 2, token)
	if err != nil {
		t.Fatal(err)
	}
	if rows := cursorAccounts(t, window); len(rows) != 1 || rows[0].ID != accounts[2].ID {
		t.Fatal("ordered seek escaped grouped predicates", rows)
	}
	boundary := sqliteAccount{ID: accounts[0].ID, Name: "金木犀' OR 1=1 --"}
	token, err = seed.NextCursorFrom(&boundary)
	if err != nil {
		t.Fatal(err)
	}
	dry, err := ApplyReadOrderedCursor(db.Session(&gorm.Session{DryRun: true}), base, accountReadFields, &sqliteAccount{}, 2, token)
	if err != nil {
		t.Fatal(err)
	}
	statement := dry.Database().Find(&[]sqliteAccount{}).Statement
	if sql := statement.SQL.String(); strings.Contains(sql, boundary.Name) || strings.Contains(sql, "OFFSET") || !strings.Contains(sql, "CASE WHEN") {
		t.Fatal("ordered seek did not bind the value or used offset", sql)
	}
	vars := statement.Vars
	if len(vars) != 3 || vars[0] != boundary.Name || vars[1] != boundary.Name || vars[2] != boundary.ID {
		t.Fatal("incorrect ordered seek arguments", vars)
	}
}

func TestReadOrderedCursorValidatesBoundaryAndBudget(t *testing.T) {
	db := queryDB(t)
	base := ReadOrderBy(NewReadQuery(), "name", "asc")
	model := &sqliteAccount{}
	seed, err := ApplyReadOrderedCursor(db, base, accountReadFields, model, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.NextCursor(1); err == nil {
		t.Fatal("sorted cursor accepted an ID without a sort key")
	}
	for _, row := range []any{nil, (*sqliteAccount)(nil), sqliteNote{}, sqliteAccount{}, sqliteAccount{ID: 1, Name: "\xff"}, sqliteAccount{ID: 1, Name: strings.Repeat("x", readCursorKeyLimit)}} {
		if _, err := seed.NextCursorFrom(row); err == nil {
			t.Errorf("invalid boundary accepted (%T)", row)
		}
	}
	for _, key := range []string{"null", "123", `{"key":"A"}`, `"A" "B"`} {
		if _, err := ApplyReadOrderedCursor(db, base, accountReadFields, model, 1, seed.encodeCursor(2, 1, []byte(key))); err == nil {
			t.Errorf("wrong boundary type accepted: %s", key)
		}
	}
	for _, scoped := range []*gorm.DB{db.MapColumns(map[string]string{"name": "other"}), db.Scopes(func(tx *gorm.DB) *gorm.DB { return tx.Order("name") })} {
		if _, err := ApplyReadOrderedCursor(scoped, base, accountReadFields, model, 1, ""); err == nil {
			t.Fatal("ordered cursor accepted an incompatible native scope")
		}
	}
	wide := base
	for i := 0; i < 5; i++ {
		wide = readWhereIn(wide, "id", make([]uint64, 100))
	}
	wide = readWhereIn(wide, "id", make([]uint64, 9))
	if _, err := ApplyReadOrderedCursor(db, wide, accountReadFields, model, 1, ""); err != nil {
		t.Fatal("valid ordered seek budget rejected", err)
	}
	if _, err := ApplyReadOrderedCursor(db, readWhere(wide, "name", "=", "A"), accountReadFields, model, 1, ""); err == nil {
		t.Fatal("ordered cursor exceeded the shared parameter budget")
	}
}

func TestReadCompositeCursorFactoredSeekAndValidation(t *testing.T) {
	db := queryDB(t)
	model := &integerAggregateRow{}
	base := ReadOrderBy(ReadOrderBy(NewReadQuery(), "quantity", "desc"), "name", "asc")
	seed, err := ApplyReadOrderedCursor(db, base, integerFields, model, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	row := integerAggregateRow{ID: 3, Quantity: -2, Name: "金木犀' OR 1=1 --"}
	token, err := seed.NextCursorFrom(row)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) <= readCursorHeaderSize || raw[0] != 3 {
		t.Fatal("invalid composite cursor version", err)
	}
	dry, err := ApplyReadOrderedCursor(db.Session(&gorm.Session{DryRun: true}), base, integerFields, model, 2, token)
	if err != nil {
		t.Fatal(err)
	}
	statement := dry.Database().Find(&[]integerAggregateRow{}).Statement
	if sql := statement.SQL.String(); strings.Contains(sql, row.Name) || strings.Contains(sql, "OFFSET") || strings.Count(sql, "CASE WHEN") != 2 {
		t.Fatal("invalid composite sort SQL", sql)
	}
	vars := statement.Vars
	if len(vars) != 5 || vars[0] != int64(row.Quantity) || vars[1] != int64(row.Quantity) || vars[2] != row.Name || vars[3] != row.Name || vars[4] != row.ID {
		t.Fatal("composite sort did not bind typed values exactly twice per key", vars)
	}
	for _, payload := range []string{`null`, `[-2]`, `[-2,"name",3]`, `["-2","name"]`, `[-2,null]`, `[-2147483649,"name"]`} {
		if _, err := ApplyReadOrderedCursor(db, base, integerFields, model, 1, seed.encodeCursor(3, 3, []byte(payload))); err == nil {
			t.Errorf("invalid composite key accepted: %s", payload)
		}
	}
	wide := base
	for i := 0; i < 5; i++ {
		wide = readWhereIn(wide, "id", make([]uint64, 100))
	}
	wide = readWhereIn(wide, "id", make([]uint64, 7))
	for _, boundary := range []string{"", token} {
		if _, err := ApplyReadOrderedCursor(db, wide, integerFields, model, 1, boundary); err != nil {
			t.Fatal("valid composite seek budget refused", err)
		}
		if _, err := ApplyReadOrderedCursor(db, readWhere(wide, "name", "=", "A"), integerFields, model, 1, boundary); err == nil {
			t.Fatal("composite cursor reserved too few bindings")
		}
	}
}

func TestReadCompositeCursorPreservesSingleColumnEncoding(t *testing.T) {
	db := queryDB(t)
	base := ReadOrderBy(NewReadQuery(), "name", "desc")
	window, err := ApplyReadOrderedCursor(db, base, accountReadFields, &sqliteAccount{}, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	identity := sha256.Sum256([]byte(window.primary.Schema.ModelType.PkgPath() + "\x00sqliteAccount\x00gorm_test_accounts\x00id\x00name\x00string"))
	match := append([]byte{2, 1}, identity[:]...)
	match = binary.BigEndian.AppendUint64(match, 123)
	match = append(match, `"Z"`...)
	legacy := base64.RawURLEncoding.EncodeToString(match)
	token, err := window.NextCursorFrom(sqliteAccount{ID: 123, Name: "Z"})
	if err != nil || token != legacy {
		t.Fatal("single-column cursor encoding changed", err)
	}
	if _, err := ApplyReadOrderedCursor(db, ReadOrderBy(base, "id", "desc"), accountReadFields, &sqliteAccount{}, 1, legacy); err != nil {
		t.Fatal("equivalent explicit primary-key sort rejected the earlier cursor", err)
	}
	if _, err := ApplyReadOrderedCursor(db, ReadOrderBy(base, "id", "asc"), accountReadFields, &sqliteAccount{}, 1, legacy); err == nil {
		t.Fatal("cursor accepted the opposite primary-key tie-breaker")
	}
}

func TestReadJoinedCursorCapturesSortBeforePreload(t *testing.T) {
	db, accounts, notes := relationRows(t)
	plan := ReadOrderBy(ReadJoin(NewReadQuery(), "account", true), "account.name", "asc")
	window, err := ApplyReadJoinedCursor(db, plan, noteReadFields, &sqliteNote{}, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	if err := db.Callback().Query().After("gorm:query").Before("gorm:preload").Register("cursor:update-before-preload", func(tx *gorm.DB) {
		if !changed && tx.Statement.Schema.Table == "gorm_test_notes" {
			changed = true
			result := tx.Session(&gorm.Session{NewDB: true}).Model(&sqliteAccount{}).Where("id = ?", accounts[0].ID).Update("name", "ZZZ")
			if result.Error != nil {
				tx.AddError(result.Error)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	var rows []sqliteNote
	if err := window.Find(window.Database().Preload("Account"), &rows); err != nil || len(rows) != 2 || rows[0].ID != notes[0].ID || rows[0].Account.Name != "ZZZ" || !changed {
		t.Fatal("joined cursor bypassed query callbacks or preload", rows, err)
	}
	if _, err := window.NextCursorFrom(rows[1]); err == nil {
		t.Fatal("joined cursor accepted the lookahead row as its boundary")
	}
	token, err := window.NextCursorFrom(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	payload, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(payload) <= readCursorHeaderSize || payload[0] != 4 || string(payload[readCursorHeaderSize:]) != `["A"]` {
		t.Fatal("cursor used the relation's newer preload value", err)
	}
}

type cursorHookNote struct {
	ID        uint64
	AccountID uint64
	Title     string
	Account   sqliteAccount `gorm:"foreignKey:AccountID"`
	HookCalls int           `gorm:"-"`
}

func (cursorHookNote) TableName() string { return "gorm_test_notes" }
func (note *cursorHookNote) AfterFind(*gorm.DB) error {
	note.HookCalls++
	return nil
}

func TestReadJoinedCursorPreservesAfterFind(t *testing.T) {
	db, _, _ := relationRows(t)
	plan := ReadOrderBy(ReadJoin(NewReadQuery(), "account", false), "account.name", "asc")
	window, err := ApplyReadJoinedCursor(db, plan, noteReadFields, &cursorHookNote{}, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []cursorHookNote
	if err := window.Find(window.Database(), &rows); err != nil || len(rows) != 2 || rows[0].HookCalls != 1 || rows[1].HookCalls != 1 {
		t.Fatal("joined cursor skipped or repeated a model hook", rows, err)
	}
}
