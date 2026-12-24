package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

type restoringWorking struct{ captureWorkingStore }

func (s *restoringWorking) RestoreIfEmpty(_ context.Context, area string, messages []modules.WorkingMessage, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.messages == nil {
		s.messages = make(map[string][]modules.WorkingMessage)
	}
	if len(s.messages[area]) == 0 {
		s.messages[area] = append([]modules.WorkingMessage(nil), messages...)
	}
	return nil
}
func TestRestorationFiltersEvidenceAndHonorsForgetBoundary(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	if err := db.AutoMigrate(&models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	svc.working = &restoringWorking{}
	svc.conf.CheckWorkingEvidence = true
	rows := []models.ChatRecord{
		{ChatAreaID: "a", Source: "user", SourceRef: "1", Role: "user", Content: "可恢复消息", CreatedAt: time.Now().Add(-time.Hour)},
		{ChatAreaID: "a", Source: "plugin", Role: "assistant", Content: "旧插件结果不反推策略", CreatedAt: time.Now()},
		{ChatAreaID: "b", Source: "user", Role: "user", Content: "其他区域", CreatedAt: time.Now()},
		{ChatAreaID: "a", Source: "user", Role: "user", Content: "验证码 123456", CreatedAt: time.Now()},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	recent, err := svc.RecentWorking(ctx, "a")
	if err != nil || len(recent) != 1 || recent[0].Content != "可恢复消息" {
		t.Fatalf("restoration leaked: %+v %v", recent, err)
	}
	// Realtime and restored messages share the identity used by Redis atomic append.
	if recent[0].ObservationID != observationID(modules.WorkingMessage{Source: "user", Role: "user", MessageID: "1"}) {
		t.Fatal("restore duplicates current message")
	}
	if _, err := svc.ForgetEvidence(ctx, rows[0].ID, 1, "撤销"); err != nil {
		t.Fatal(err)
	}
	recent, err = svc.RecentWorking(ctx, "a")
	if err != nil || len(recent) != 0 {
		t.Fatalf("revoked cache replay: %+v %v", recent, err)
	}
	if err := svc.ForgetChatArea(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	policy, err := d.GetPolicy(ctx, "a")
	if err != nil || policy.WorkingResetAt == nil {
		t.Fatalf("forget boundary not persisted: %+v %v", policy, err)
	}
	recent, err = svc.RecentWorking(ctx, "a")
	if err != nil || len(recent) != 0 {
		t.Fatalf("forgotten history restored: %+v %v", recent, err)
	}
}
func TestDisabledAreaExcludesSummaryAndCorePersona(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	policy, err := d.GetPolicy(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	policy.Enabled = false
	if err := d.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&modules.MemoryWorkingState{ID: "state", ChatAreaID: "a", Summary: "禁用后不能注入"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]modules.AgentPersonaItem{
		{ID: "core", Layer: "core", Content: "旧核心人格", Status: modules.StatusActive},
		{ID: "style", Layer: "learned_style", Content: "有效风格", Status: modules.StatusActive},
	}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := svc.Recall(ctx, modules.RecallRequest{ChatAreaID: "a", Consumer: modules.ConsumerAgent, TokenBudget: 1000})
	if err != nil || len(got.Items) != 0 || len(got.Working) != 0 || len(got.Persona) != 1 || got.Persona[0].ID != "style" {
		t.Fatalf("disabled area or core injected: %+v %v", got, err)
	}
	if _, err := svc.GetPersona(ctx, "core"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("core still mutable via memory")
	}
	if err := svc.DeletePersona(ctx, "style"); err != nil {
		t.Fatal(err)
	}
	got, err = svc.Recall(ctx, modules.RecallRequest{ChatAreaID: "a", Consumer: modules.ConsumerAgent})
	if err != nil || len(got.Persona) != 0 {
		t.Fatalf("deleted persona cached: %+v %v", got, err)
	}
	if err := svc.ManagePersona(ctx, true, modules.AgentPersonaItem{Layer: "core", Content: "new core"}); err == nil {
		t.Fatal("core accepted")
	}
}
