package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

// readWorking 做证据可见性校验，供召回与形成共用。旁听仍允许以无原文的观察参与形成。
func (s *Service) readWorking(ctx context.Context, area string) ([]modules.WorkingMessage, error) {
	working, err := s.working.List(ctx, area)
	if err != nil || !s.conf.CheckWorkingEvidence {
		return working, err
	}
	policy, err := s.dao.GetPolicy(ctx, area)
	if err != nil {
		return nil, err
	}
	if !policy.Enabled {
		return nil, nil
	}
	if len(working) == 0 {
		if restorer, ok := s.working.(interface {
			RestoreIfEmpty(context.Context, string, []modules.WorkingMessage, time.Duration) error
		}); ok {
			after := time.Now().Add(-time.Duration(policy.WorkingTTLSeconds) * time.Second)
			if policy.WorkingResetAt != nil && policy.WorkingResetAt.After(after) {
				after = *policy.WorkingResetAt
			}
			records, err := s.dao.RecentWorkingEvidence(ctx, area, after, policy.WorkingWindow)
			if err != nil {
				return nil, err
			}
			for i := len(records) - 1; i >= 0; i-- {
				record := records[i]
				content := sanitizeWorkingContent(record.Content)
				if content == "" {
					continue
				}
				metadata := make(modules.JSONMap, len(record.Metadata)+1)
				for k, v := range record.Metadata {
					metadata[k] = v
				}
				metadata["chat_record_id"] = record.ID
				working = append(working, modules.WorkingMessage{
					Role: record.Role, Content: content,
					Source: record.Source, UserID: record.UserID, MessageID: record.SourceRef, CreatedAt: record.CreatedAt,
					Metadata: metadata,
				})
			}
			for i := range working {
				working[i].ObservationID = observationID(working[i])
			}
			if err := restorer.RestoreIfEmpty(ctx, area, working, time.Duration(policy.WorkingTTLSeconds)*time.Second); err != nil {
				return nil, err
			}
			working, err = s.working.List(ctx, area)
			if err != nil {
				return nil, err
			}
		}
	}
	ids := make([]int64, 0, len(working))
	refs := make([]string, 0, len(working))
	for _, msg := range working {
		if policy.WorkingResetAt != nil && !msg.CreatedAt.After(*policy.WorkingResetAt) {
			continue
		}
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
		if policy.WorkingResetAt != nil && !msg.CreatedAt.After(*policy.WorkingResetAt) {
			continue
		}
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

// observationID 使重放与实时接收使用同一幂等键；显式反馈有独立的形成观察。
func observationID(message modules.WorkingMessage) string {
	if message.ResponseFeedback && workingChatRecordID(message) > 0 {
		return fmt.Sprintf("feedback:%d", workingChatRecordID(message))
	}
	if message.MessageID != "" && message.Source == "user" {
		return message.Source + ":" + message.Role + ":" + message.MessageID
	}
	if recordID := workingChatRecordID(message); recordID > 0 {
		return fmt.Sprintf("evidence:%d", recordID)
	}
	if message.MessageID != "" {
		return message.Source + ":" + message.Role + ":" + message.MessageID
	}
	if message.ObservationID != "" {
		return message.ObservationID
	}
	return uuid.NewString()
}
