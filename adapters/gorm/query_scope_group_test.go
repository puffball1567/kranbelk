package kranbelkgorm

import (
	"gorm.io/gorm"
	"sync"
	"testing"
)

func TestReadQueryExistingORIsOneRestriction(t *testing.T) {
	db := queryDB(t)
	if err := db.AutoMigrate(&sqliteAccount{}, &sqliteNote{}); err != nil {
		t.Fatal(err)
	}
	rows := []sqliteAccount{{Name: "Alice", Active: false}, {Name: "Bob", Active: true}}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	existing := db.Where("name = ?", "Alice").Or("name = ?", "Bob")
	plan := ReadRequireID(readWhere(NewReadQuery(), "active", "=", true), rows[1].ID)
	var found []sqliteAccount
	if err := accountPlan(t, existing, plan).Find(&found).Error; err != nil || len(found) != 1 || found[0].ID != rows[1].ID {
		t.Fatal("existing OR escaped the complete read restriction", found, err)
	}
}

func TestReadQueryExistingORConcurrentBuilds(t *testing.T) {
	db := queryDB(t)
	// A leading OR plus another expression exercises GORM's slice reordering.
	existing := db.Or("name = ?", "Alice").Where("active = ?", false)
	plan := ReadRequireID(readWhere(NewReadQuery(), "name", "=", "Alice"), 1)
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			current := plan
			if i%2 == 0 {
				current = NewReadQuery()
			}
			query, err := ApplyReadQuery(existing.Session(&gorm.Session{DryRun: true}), current, accountReadFields, &sqliteAccount{})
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
}
