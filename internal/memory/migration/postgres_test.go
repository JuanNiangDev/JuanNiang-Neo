package migration

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresMigrationAndMutex(t *testing.T) {
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		t.Skip("TEST_PG_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	must(t, err)
	conn, _ := db.DB()
	defer conn.Close()
	schema := "migration_test_" + uuid.NewString()[:8]
	must(t, db.Exec("CREATE SCHEMA "+schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	conn.SetMaxOpenConns(1)
	must(t, db.Exec("SET search_path TO "+schema+",public").Error)
	// UUID columns of target Prompt require real source UUIDs in PostgreSQL.
	seedLegacy(t, db)
	report, err := Run(context.Background(), db, true)
	must(t, err)
	if report.Run.Added != 5 {
		t.Fatalf("preview: %+v", report.Run)
	}
	report, err = Run(context.Background(), db, false)
	must(t, err)
	if report.Run.Added != 5 {
		t.Fatalf("apply: %+v", report.Run)
	}
	report, err = Run(context.Background(), db, false)
	must(t, err)
	if report.Run.Added != 0 || report.Run.Failed != 0 {
		t.Fatalf("idempotency: %+v", report.Run)
	}
	// A separate connection holding the lock must prevent a concurrent CLI run.
	other, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	must(t, err)
	otherConn, _ := other.DB()
	defer otherConn.Close()
	must(t, other.Connection(func(lock *gorm.DB) error {
		if err := lock.Exec("SELECT pg_advisory_lock(?)", int64(73461201)).Error; err != nil {
			return err
		}
		defer lock.Exec("SELECT pg_advisory_unlock(?)", int64(73461201))
		if _, err := Run(context.Background(), db, false); err == nil {
			t.Error("migration ran without lock")
		}
		return nil
	}))
}
