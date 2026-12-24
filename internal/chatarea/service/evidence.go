package service

import (
	"context"
	"encoding/json"

	"JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
)

func evidenceView(record models.ChatRecord, references int64) modules.EvidenceView {
	view := modules.EvidenceView{ID: record.ID, ChatAreaID: record.ChatAreaID, UserID: record.UserID,
		Role: record.Role, Source: record.Source, SourceRef: CleanText(record.SourceRef, 150),
		CreatedAt: record.CreatedAt, ForgottenAt: record.ForgottenAt, ReferencedCount: references}
	if record.ForgottenAt != nil {
		return view
	}
	view.Content = CleanText(record.Content, 2000)
	view.Redacted = SensitiveText(record.Content)
	if !view.Redacted && len(record.ToolCalls) > 0 {
		encoded, _ := json.Marshal(record.ToolCalls)
		view.ToolSummary = CleanText(string(encoded), 1500)
	}
	return view
}

// Evidence 返回当前区域全部新旧证据的脱敏投影。
func (s *Service) Evidence(ctx context.Context, area string, filter modules.EvidenceFilter) ([]modules.EvidenceView, int64, error) {
	records, total, err := s.dao.Evidence(ctx, area, filter)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(records))
	for _, row := range records {
		ids = append(ids, row.ID)
	}
	references, err := s.dao.EvidenceReferences(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	views := make([]modules.EvidenceView, 0, len(records))
	for _, record := range records {
		views = append(views, evidenceView(record, references[record.ID]))
	}
	return views, total, nil
}

// EvidenceByID 同时校验区域与证据 ID。
func (s *Service) EvidenceByID(ctx context.Context, area string, id int64) (modules.EvidenceView, error) {
	record, err := s.dao.EvidenceByID(ctx, area, id)
	if err != nil {
		return modules.EvidenceView{}, err
	}
	references, err := s.dao.EvidenceReferences(ctx, []int64{id})
	if err != nil {
		return modules.EvidenceView{}, err
	}
	return evidenceView(*record, references[id]), nil
}
