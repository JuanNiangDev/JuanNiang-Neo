package service

import (
	"context"

	"JuanNiang-Neo/internal/memory/modules"
)

// GetPersona 返回可管理的表达风格或自传条目。
func (s *Service) GetPersona(ctx context.Context, id string) (*modules.AgentPersonaItem, error) {
	return s.dao.GetPersona(ctx, id)
}

// DeletePersona 软删除表达风格或自传条目，后续召回立即生效。
func (s *Service) DeletePersona(ctx context.Context, id string) error {
	return s.dao.DeletePersona(ctx, id)
}

// CountMemory 返回 V2 条目数，供运行指标使用。
func (s *Service) CountMemory(ctx context.Context) (int64, error) { return s.dao.CountMemory(ctx) }

// RecentWorking 返回遵守区域策略与证据撤销状态的工作窗口。
func (s *Service) RecentWorking(ctx context.Context, area string) ([]modules.WorkingMessage, error) {
	if area == "" {
		return nil, ErrInvalidScope
	}
	if s.working == nil {
		return nil, nil
	}
	policy, err := s.dao.GetPolicy(ctx, area)
	if err != nil || !policy.Enabled {
		return nil, err
	}
	return s.readWorking(ctx, area)
}
