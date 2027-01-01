package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"JuanNiang-Neo/internal/memory/modules"
)

// ObserveManagement 将可信执行回执投影为当前区域的限期事件。操作原文必须先落
// 审计证据；重试只复用同一证据，不得使已撤销的条目重新生效。
func (s *Service) ObserveManagement(ctx context.Context, e modules.ManagementEvent) error {
	if s.isClosed() {
		return ErrClosed
	}
	if e.ID == "" || e.ChatAreaID == "" || e.RecordID <= 0 {
		return ErrInvalidScope
	}
	lock := s.formationAreaLock(e.ChatAreaID)
	lock.Lock()
	defer lock.Unlock()
	p, err := s.dao.GetPolicy(ctx, e.ChatAreaID)
	if err != nil || !p.Enabled {
		return err
	}
	visible, err := s.dao.ManagementEvidenceVisible(ctx, e.ChatAreaID, e.RecordID)
	if err != nil || !visible {
		return err
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.Content = sanitizeWorkingContent(e.Content)
	if e.Content == "" {
		return ErrInvalidProposal
	}
	source := newSource(&e.RecordID, "", "", e.Content, e.At)
	source.SourceType = "groupmgr"
	expiry := e.At.Add(30 * 24 * time.Hour)
	item := modules.MemoryItem{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("management:"+e.ID)).String(), Scope: modules.ScopeChatArea, ChatAreaID: e.ChatAreaID, Kind: modules.KindEpisode, Layer: modules.LayerShort, Content: e.Content, Status: modules.StatusActive, Confidence: 1, Importance: .65, ExpiresAt: &expiry, IdempotencyKey: "management:" + e.ID, Metadata: modules.JSONMap{"agent_only": true}, CreatedAt: e.At}
	if err := s.dao.UpsertManagement(ctx, &item, source, e.UserID, e.Kind, e.Duration, e.At); err != nil {
		return err
	}
	if s.working != nil {
		return s.ObserveTurn(ctx, modules.ObserveTurnRequest{ChatAreaID: e.ChatAreaID, ChatRecordID: &e.RecordID, Message: modules.WorkingMessage{ObservationID: "management:" + e.ID, Role: "assistant", Source: "groupmgr", Content: e.Content, CreatedAt: e.At, Metadata: modules.JSONMap{"management_event": e.Kind != "warning", "allow_extract": false}}})
	}
	return nil
}
