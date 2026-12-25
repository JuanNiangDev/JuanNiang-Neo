package dao

import (
	"context"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"JuanNiang-Neo/internal/groupactivity/modules"
)

func TestPostgresConcurrentClaims(t *testing.T) {
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		t.Skip("TEST_PG_DSN is not set")
	}
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	schemaName := "activity_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := root.Exec("CREATE SCHEMA " + schemaName).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Exec("DROP SCHEMA " + schemaName + " CASCADE"); pool, _ := root.DB(); _ = pool.Close() })
	scoped := dsn + " search_path=" + schemaName + ",public"
	if strings.Contains(dsn, "://") {
		u, _ := url.Parse(dsn)
		q := u.Query()
		q.Set("search_path", schemaName+",public")
		u.RawQuery = q.Encode()
		scoped = u.String()
	}
	db, err := gorm.Open(postgres.Open(scoped), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = pool.Close() })
	d := NewDAO(db)
	ctx := context.Background()
	if err := d.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	c, _ := d.Config(ctx)
	c.Enabled = true
	if err := d.SaveConfig(ctx, &c, time.Now().Add(-4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	groups := []modules.Group{{ID: 1, AreaID: uuid.NewString()}, {ID: 2, AreaID: uuid.NewString()}, {ID: 3, AreaID: uuid.NewString()}}
	if err := d.SyncGroups(ctx, groups, time.Now().Add(-4*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	states, _ := d.States(ctx)
	var wg sync.WaitGroup
	var claimed atomic.Int32
	failures := make(chan error, 16)
	for i := range 16 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := d.Claim(ctx, states[i%len(states)], c, time.Now())
			if err != nil {
				failures <- err
			}
			if r != nil {
				claimed.Add(1)
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	if claimed.Load() != 2 {
		t.Fatalf("global in-flight cap or cycle uniqueness failed: %d", claimed.Load())
	}
	rows, total, err := d.Records(ctx, modules.Filter{Limit: 20})
	if err != nil || total != 2 {
		t.Fatalf("%d %v", total, err)
	}
	if err := d.Finish(ctx, rows[0].ID, modules.Result{Status: "unknown"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	// 未确认投递的周期永远不能因容量释放再次领取。
	state, _ := d.State(ctx, rows[0].GroupID)
	if r, err := d.Claim(ctx, state, c, time.Now()); err != nil || r != nil {
		t.Fatal("unknown delivery retriggered")
	}
}
