package prompt

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
)

func TestPromptInvalidationDuringCompileKeepsNewGeneration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:prompt-generation-test?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := db.AutoMigrate(&models.Prompt{}); err != nil {
		t.Fatal(err)
	}
	d := dao.NewPromptDAO(db)
	ctx := context.Background()
	item := models.Prompt{ID: "review-cache", Name: "cache", Type: models.PromptTypeCustom, Content: "REVIEW_OLD_PROMPT", IsActive: true}
	if err := d.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var paused atomic.Bool
	if err := db.Callback().Query().After("gorm:query").Register("review:block-old-custom", func(tx *gorm.DB) {
		rows, ok := tx.Statement.Dest.(*[]models.Prompt)
		if !ok || len(*rows) != 1 || (*rows)[0].Content != "REVIEW_OLD_PROMPT" || !strings.Contains(tx.Statement.SQL.String(), "is_active") || !paused.CompareAndSwap(false, true) {
			return
		}
		close(entered)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}); err != nil {
		t.Fatal(err)
	}
	pm := NewPromptManager(d)
	done := make(chan error, 1)
	go func() { _, err := pm.BuildSystemPrompt(ctx); done <- err }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("compile did not reach paused read")
	}
	item.Content = "REVIEW_NEW_PROMPT"
	if err := d.Update(ctx, &item); err != nil {
		close(release)
		t.Fatal(err)
	}
	pm.Invalidate()
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("旧编译未结束")
	}
	next, err := pm.BuildSystemPrompt(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(next, "REVIEW_OLD_PROMPT") || !strings.Contains(next, "REVIEW_NEW_PROMPT") {
		t.Fatalf("并发旧编译覆盖了新提示词: %s", next)
	}
}
