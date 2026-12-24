package service

import (
	"context"
	"strings"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

// readWorking 做证据可见性校验，供召回与形成共用。旁听仍允许以无原文的观察参与形成。
func (s *Service) readWorking(ctx context.Context, area string) ([]modules.WorkingMessage, error) {
	working, err := s.working.List(ctx, area)
	if err != nil || !s.conf.CheckWorkingEvidence {
		return working, err
	}
	ids := make([]int64, 0, len(working))
	refs := make([]string, 0, len(working))
	for _, msg := range working {
		if id := workingChatRecordID(msg); id > 0 {
			ids = append(ids, id)
		} else if msg.Source == models.ChatSourceUser && msg.MessageID != "" {
			refs = append(refs, msg.MessageID)
		}
	}
	records, err := s.dao.WorkingEvidence(ctx, area, ids, refs)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.ChatRecord, len(records))
	byRef := make(map[string]models.ChatRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
		if record.Source == models.ChatSourceUser && record.SourceRef != "" {
			byRef[record.SourceRef] = record
		}
	}
	filtered := working[:0]
	for _, msg := range working {
		if id := workingChatRecordID(msg); id > 0 {
			if record, exists := byID[id]; !exists || record.ForgottenAt != nil {
				continue
			}
		} else if msg.Source == models.ChatSourceUser && msg.MessageID != "" {
			if record, exists := byRef[msg.MessageID]; exists {
				if record.ForgottenAt != nil {
					continue
				}
				metadata := make(modules.JSONMap, len(msg.Metadata)+1)
				for key, value := range msg.Metadata {
					metadata[key] = value
				}
				metadata["chat_record_id"] = record.ID
				msg.Metadata = metadata
			}
		}
		filtered = append(filtered, msg)
	}
	return filtered, nil
}

// ForgetEvidence 串行化同一区域内正在进行的 Compact 与证据撤销。
func (s *Service) ForgetEvidence(ctx context.Context, recordID, actor int64, reason string) (int64, error) {
	area, err := s.dao.EvidenceArea(ctx, recordID)
	if err != nil {
		return 0, err
	}
	lock := s.formationAreaLock(area)
	lock.Lock()
	defer lock.Unlock()
	return s.dao.ForgetEvidence(ctx, recordID, actor, strings.TrimSpace(reason))
}
