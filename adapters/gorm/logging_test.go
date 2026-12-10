package kranbelkgorm

import (
	"bytes"
	"log"
	"os"
	"os/exec"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestDefaultLoggingDoesNotExposeSQLValues(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestDefaultLoggingSubprocess$")
	command.Env = append(os.Environ(), "KRANBELK_GORM_LOG_CHECK=1")
	output, err := command.CombinedOutput()
	if err != nil || strings.Contains(string(output), "private-customer") || strings.Contains(string(output), "INSERT INTO") {
		t.Fatalf("default SQL logging exposed data or failed: %v\n%s", err, output)
	}
}

func TestDefaultLoggingSubprocess(t *testing.T) {
	if os.Getenv("KRANBELK_GORM_LOG_CHECK") != "1" {
		t.Skip("subprocess fixture")
	}
	pool := sqlitePool(t, sqliteDSN(t))
	orm, err := Open(pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := AutoMigrateModel(orm, &sqliteAccount{}); err != nil {
		t.Fatal(err)
	}
	if err := CreateModel(orm.Debug(), &sqliteAccount{Name: "private-customer"}); err != nil {
		t.Fatal(err)
	}
	if err := CreateModel(orm, &sqliteAccount{Name: "private-customer"}); err == nil {
		t.Fatal("duplicate insert did not fail")
	}
	var count int64
	if err := orm.Model(&sqliteAccount{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestParameterizedSQLLoggingRemainsExplicitAndIsolated(t *testing.T) {
	pool := sqlitePool(t, sqliteDSN(t))
	orm, err := Open(pool, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := AutoMigrateModel(orm, &sqliteAccount{}); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	configured := logger.New(log.New(&output, "", 0), logger.Config{LogLevel: logger.Info, ParameterizedQueries: true})
	session := orm.Session(&gorm.Session{Logger: configured})
	if err := CreateModel(session, &sqliteAccount{Name: "private-customer"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "INSERT INTO") || strings.Contains(output.String(), "private-customer") {
		t.Fatal("explicit parameterized logging did not preserve its contract", output.String())
	}
	before := output.Len()
	if err := CreateModel(orm, &sqliteAccount{Name: "private-customer"}); err == nil {
		t.Fatal("duplicate insert did not fail")
	}
	if output.Len() != before {
		t.Fatal("session logger changed the shared ORM")
	}
}
