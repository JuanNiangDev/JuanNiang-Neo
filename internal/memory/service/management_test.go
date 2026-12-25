package service

import (
	"context"
	"testing"
	"time"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

func TestManagementProjectionIdempotencyExpiryAndRevocation(t *testing.T) {
	s, d, db := newTestServiceWithDB(t)
	if err := db.AutoMigrate(&models.ChatArea{}, &models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	s.working = &captureWorkingStore{}
	ctx := context.Background()
	area := "area-management"
	at := time.Now().Add(-time.Minute)
	record := models.ChatRecord{ChatAreaID: area, Source: models.ChatSourceGroupMgr, Role: "assistant", Content: "禁言成员 42 3600 秒"}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	e := modules.ManagementEvent{ID: "operation-1", ChatAreaID: area, Kind: "mute", Content: record.Content, UserID: 42, Duration: 3600, At: at, RecordID: record.ID}
	for range 2 {
		if err := s.ObserveManagement(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	var rows []modules.MemoryItem
	if err := db.Where("chat_area_id = ?", area).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected episode+state, got %d", len(rows))
	}
	for _, r := range rows {
		if r.Kind == modules.KindEpisode && (r.ExpiresAt == nil || r.ExpiresAt.Sub(at) != 30*24*time.Hour) {
			t.Fatal("incorrect event TTL")
		}
		if r.Kind == modules.KindState && (r.ExpiresAt == nil || r.ExpiresAt.Sub(at) != time.Hour) {
			t.Fatal("incorrect mute TTL")
		}
		if consumerAllowsItem(modules.ConsumerModeration, r) || consumerAllowsItem(modules.ConsumerRelevance, r) {
			t.Fatal("management leaked to classifier")
		}
	}
	if _, err := s.ForgetEvidence(ctx, record.ID, 1, "撤销操作证据"); err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveManagement(ctx, e); err != nil {
		t.Fatal(err)
	}
	live, err := d.RecentMemory(ctx, area, []int64{42}, []modules.MemoryKind{modules.KindEpisode, modules.KindState}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 0 {
		t.Fatal("revoked operation revived")
	}
	e.ID = "wrong-area"
	e.ChatAreaID = "other-area"
	if err := s.ObserveManagement(ctx, e); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&modules.MemoryItem{}).Where("chat_area_id = ?", "other-area").Count(&count)
	if count != 0 {
		t.Fatal("cross-area evidence accepted")
	}
}
func TestManagementUnmuteRejectsLateMuteAndDisabledPolicy(t *testing.T) {
	s, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	area := "group"
	if err := db.AutoMigrate(&models.ChatArea{}, &models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute)
	for i, kind := range []string{"unmute", "mute"} {
		record := models.ChatRecord{ChatAreaID: area, Source: models.ChatSourceGroupMgr, Role: "assistant", Content: kind}
		if err := db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
		when := at
		if i == 1 {
			when = at.Add(-time.Minute)
		}
		if err := s.ObserveManagement(ctx, modules.ManagementEvent{ID: kind, ChatAreaID: area, Kind: kind, Content: kind, At: when, RecordID: record.ID, UserID: 42, Duration: 3600}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := d.RecentMemory(ctx, area, []int64{42}, []modules.MemoryKind{modules.KindState}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) > 0 {
		t.Fatalf("late mute revived state: %+v", rows)
	}
	p, _ := d.GetPolicy(ctx, area)
	p.Enabled = false
	if err := d.SavePolicy(ctx, &p); err != nil {
		t.Fatal(err)
	}
	rec := models.ChatRecord{ChatAreaID: area, Source: models.ChatSourceGroupMgr, Role: "assistant", Content: "warning"}
	db.Create(&rec)
	if err := s.ObserveManagement(ctx, modules.ManagementEvent{ID: "disabled-op", ChatAreaID: area, Kind: "warning", Content: "warning", At: at, RecordID: rec.ID}); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&modules.MemoryItem{}).Where("idempotency_key = ?", "management:disabled-op").Count(&n)
	if n != 0 {
		t.Fatal("disabled memory created")
	}
}

func TestActivityAndManagementCannotEnterLLMFormation(t *testing.T) {
	messages := []modules.WorkingMessage{
		{Source: "agent", Content: "随口主动发言", Metadata: modules.JSONMap{"allow_extract": false}},
		{Source: "groupmgr", Content: "内部处罚事件", Metadata: modules.JSONMap{"management_event": true}},
		{Source: "groupmgr", Content: "公开告知", Metadata: modules.JSONMap{"allow_extract": false}},
		{Source: "user", Content: "真实群友消息"},
	}
	pending, _ := formationWindow(nil, messages)
	if len(pending) != 1 || pending[0].Source != "user" {
		t.Fatalf("formation accepted own facts: %+v", pending)
	}
}
