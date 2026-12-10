package model

type Account struct {
	ID    uint64 `gorm:"primaryKey"`
	Name  string `gorm:"size:100;not null"`
	Notes []Note `gorm:"foreignKey:AccountID"`
}

func (Account) TableName() string { return "kranbelk_orm_accounts" }

type Note struct {
	ID        uint64 `gorm:"primaryKey"`
	AccountID uint64 `gorm:"not null;index"`
	Title     string `gorm:"size:200;not null"`
}

func (Note) TableName() string { return "kranbelk_orm_notes" }
