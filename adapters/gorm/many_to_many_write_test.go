package kranbelkgorm

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm"
)

type linkOwner struct {
	ID      uint64
	Targets []linkTarget `gorm:"many2many:owner_targets;joinForeignKey:OwnerID;joinReferences:TargetID"`
}

type linkTarget struct{ ID uint64 }

func linkWriteFixture(t *testing.T) (*Execution, *gorm.DB) {
	t.Helper()
	execution, db, _ := executionFixture(t)
	if err := db.AutoMigrate(&linkOwner{}, &linkTarget{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]linkOwner{{ID: 1}, {ID: 2}, {ID: 3}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]linkTarget{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}).Error; err != nil {
		t.Fatal(err)
	}
	return execution, db
}

func linkWriteIDs(t *testing.T, db *gorm.DB, id uint64) []uint64 {
	t.Helper()
	var values []uint64
	if err := db.Raw("SELECT target_id FROM owner_targets WHERE owner_id = ? ORDER BY target_id", id).Scan(&values).Error; err != nil {
		t.Fatal(err)
	}
	return values
}

func TestManyToManyWriteRollsBackFailedInsertAfterDelete(t *testing.T) {
	execution, db := linkWriteFixture(t)
	if err := WriteManyToMany(db, &linkOwner{}, "Targets", "attach", 1, []uint64{1, 2}); err != nil {
		t.Fatal(err)
	}
	// A database-side refusal exercises failure after sync has removed old links.
	if err := db.Exec(`CREATE TRIGGER refuse_link BEFORE INSERT ON owner_targets WHEN NEW.target_id = 4 BEGIN SELECT RAISE(ABORT, 'link refused'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := WriteManyToMany(db, &linkOwner{}, "Targets", "sync", 1, []uint64{2, 4}); err == nil {
		t.Fatal("database failure was suppressed")
	}
	if got := linkWriteIDs(t, db, 1); !slices.Equal(got, []uint64{1, 2}) {
		t.Fatal("standalone sync left partial changes", got)
	}
	err := execution.Transaction(func() error {
		session, err := execution.ORM(nil, context.Background())
		if err != nil {
			return err
		}
		if err := WriteManyToMany(session, &linkOwner{}, "Targets", "attach", 2, []uint64{1}); err != nil {
			return err
		}
		if err := WriteManyToMany(session, &linkOwner{}, "Targets", "sync", 1, []uint64{2, 4}); err == nil {
			t.Error("managed sync ignored insert failure")
		}
		return nil // Catching the failure cannot commit a partially executed sync.
	})
	if !errors.Is(err, ErrRollbackOnly) || !slices.Equal(linkWriteIDs(t, db, 1), []uint64{1, 2}) || len(linkWriteIDs(t, db, 2)) != 0 {
		t.Fatal("managed transaction committed failed work", err)
	}
}

func TestManyToManyWriteGuardsOwnerAndScope(t *testing.T) {
	_, db := linkWriteFixture(t)
	guarded := db.Where("id = ?", 1).Or("id = ?", 2).Session(&gorm.Session{})
	if err := WriteManyToMany(guarded, &linkOwner{}, "Targets", "attach", 3, []uint64{1}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("an OR scope admitted another owner", err)
	}
	if err := WriteManyToMany(guarded, &linkOwner{}, "Targets", "attach", 2, []uint64{1}); err != nil {
		t.Fatal(err)
	}
	deferred := db.Scopes(func(tx *gorm.DB) *gorm.DB {
		t.Error("deferred native scope must not run on a relation write")
		return tx
	})
	native := db.Begin()
	defer native.Rollback()
	for _, invalid := range []*gorm.DB{native, deferred, db.Table("link_owners"), db.Limit(1)} {
		if err := WriteManyToMany(invalid, &linkOwner{}, "Targets", "sync", 2, nil); err == nil {
			t.Fatal("unsupported native scope accepted")
		}
	}
	if err := WriteManyToMany(db, &linkOwner{}, "Targets", "attach", 2, make([]uint64, 257)); err == nil {
		t.Fatal("oversized link request accepted")
	}
	if got := linkWriteIDs(t, db, 2); !slices.Equal(got, []uint64{1}) || len(linkWriteIDs(t, db, 3)) != 0 {
		t.Fatal("invalid scope changed links", got)
	}
}

func TestManyToManyConcurrentReplacementsLeaveOneCompleteSet(t *testing.T) {
	_, db := linkWriteFixture(t)
	start := make(chan struct{})
	writes := make(chan error, 8)
	var group sync.WaitGroup
	for i := range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			first := uint64(i%2*2 + 1)
			writes <- WriteManyToMany(db.WithContext(context.Background()), &linkOwner{}, "Targets", "sync", 1, []uint64{first, first + 1})
		}()
	}
	close(start)
	group.Wait()
	close(writes)
	for err := range writes {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := linkWriteIDs(t, db, 1)
	if !slices.Equal(got, []uint64{1, 2}) && !slices.Equal(got, []uint64{3, 4}) {
		t.Fatal("concurrent replacements combined different sets", got)
	}
}
