// Package service 管理审计、统计与异步 Session 快照。
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	_ "time/tzdata"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/chatarea/dao"
	"JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/logging"

	"github.com/go-ego/gse"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gorm.io/gorm"
)

var log = logging.NewModule("chatarea")
var failures = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "neo_chatarea_failures_total", Help: "ChatArea audit and statistics write failures or dropped events.",
}, []string{"operation"})

// MetadataAdapter 只提供 Session 快照需要的两个 OneBot 查询。
type MetadataAdapter interface {
	GetGroupInfoContext(context.Context, int64) (*adapter.GroupInfo, error)
	GetStrangerInfoContext(context.Context, int64) (*adapter.StrangerInfo, error)
}

// Service 持有统计队列及其 worker。Postgres 负责持久化和去重。
type Service struct {
	dao          *dao.DAO
	adapter      MetadataAdapter
	cutover      modules.Cutover
	location     *time.Location
	segmenter    gse.Segmenter
	mu           sync.RWMutex
	closed       bool
	queue        chan modules.Message
	refreshQueue chan models.ChatArea
	pending      map[string]struct{}
	nextRefresh  map[string]time.Time
	cancel       context.CancelFunc
	done         chan struct{}
}

func NewService(d *dao.DAO, a MetadataAdapter, cutover modules.Cutover) (*Service, error) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	svc := &Service{
		dao: d, adapter: a, cutover: cutover, location: location,
		queue: make(chan modules.Message, 4096), refreshQueue: make(chan models.ChatArea, 256),
		pending: make(map[string]struct{}), nextRefresh: make(map[string]time.Time), done: make(chan struct{}),
	}
	if err := svc.segmenter.LoadDictEmbed("zh_s"); err != nil {
		return nil, fmt.Errorf("load word cloud dictionary: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	svc.cancel = cancel
	go svc.run(ctx)
	return svc, nil
}

func (s *Service) run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); s.consumeMessages() }()
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case area := <-s.refreshQueue:
				_, err := s.refresh(ctx, area, false)
				ReportFailure("metadata_refresh", err)
				s.mu.Lock()
				delete(s.pending, area.ID)
				s.mu.Unlock()
			}
		}
	}()
	wg.Wait()
	close(s.done)
}

func (s *Service) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
		s.cancel()
	}
	s.mu.Unlock()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReportFailure 记录错误指标，避免把来源内容输出到日志。
func ReportFailure(operation string, err error) {
	if err != nil {
		failures.WithLabelValues(operation).Inc()
		log.Warn("ChatArea 操作失败", "operation", operation, "err", err)
	}
}

// AuditContext 独立于 ReAct 或 HTTP 取消，保证终态仍能落库。
func AuditContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

func (s *Service) Day(at time.Time) string { return at.In(s.location).Format(time.DateOnly) }

func (s *Service) Lookup(ctx context.Context, id string) (*models.ChatArea, error) {
	return s.dao.Areas.GetByID(ctx, id)
}

func (s *Service) Begin(ctx context.Context, row modules.Interaction) (bool, error) {
	return s.dao.Begin(ctx, row)
}

func (s *Service) AddEvent(ctx context.Context, event modules.Event) error {
	event.Arguments = CleanText(event.Arguments, 1000)
	event.Result = CleanText(event.Result, 1500)
	event.Name = CleanText(event.Name, 150)
	return s.dao.PutEvent(ctx, event)
}

func (s *Service) RecordPluginRun(ctx context.Context, run modules.PluginRun) error {
	return s.dao.PutPluginRun(ctx, run)
}

func (s *Service) Finish(ctx context.Context, row modules.Interaction) error {
	return s.dao.Finish(ctx, row)
}

func (s *Service) RecordTokens(ctx context.Context, row modules.Interaction, sessionID string, usage map[string]int64) error {
	return s.dao.RecordTokens(ctx, row, sessionID, usage)
}

func (s *Service) List(ctx context.Context, area string, filter modules.Filter) ([]modules.Interaction, int64, error) {
	return s.dao.List(ctx, area, filter)
}

func (s *Service) Legacy(ctx context.Context, area, role string, limit, offset int) ([]models.ChatRecord, int64, error) {
	return s.dao.Legacy(ctx, area, role, s.cutover.LegacyMaxID, limit, offset)
}

func (s *Service) Detail(ctx context.Context, area, id string) (modules.Detail, error) {
	row, events, evidence, err := s.dao.Detail(ctx, area, id)
	detail := modules.Detail{Interaction: row, Events: make([]modules.EventView, 0, len(events))}
	if err != nil {
		return detail, err
	}
	hideToolText := false
	for _, event := range events {
		if event.RecordID != nil {
			record, found := evidence[*event.RecordID]
			hideToolText = hideToolText || !found || record.ForgottenAt != nil
		}
	}
	for _, event := range events {
		view := modules.EventView{Event: event}
		if event.RecordID != nil {
			if record, ok := evidence[*event.RecordID]; ok && record.ForgottenAt == nil {
				view.Content = CleanText(record.Content, 2000)
				view.Redacted = view.Content == ""
			} else {
				view.Forgotten = true
			}
		} else if event.Kind == "input" || event.MetadataOnly {
			view.Redacted = true
		}
		if hideToolText && event.Kind == "tool" {
			view.Arguments, view.Result = "", ""
			view.Redacted = true
		}
		detail.Events = append(detail.Events, view)
	}
	return detail, nil
}

func (s *Service) FindEvidence(ctx context.Context, area, source, ref, role string) (*models.ChatRecord, error) {
	return s.dao.FindEvidence(ctx, area, source, ref, role)
}

// Snapshot 返回已成功采集的 JSON，刷新失败只更新状态和尝试时间。
func (s *Service) Snapshot(ctx context.Context, area models.ChatArea) (modules.Snapshot, error) {
	result := modules.Snapshot{AreaID: area.ID, AreaType: area.AreaType, TargetID: area.TargetID, Metadata: models.JSONMap{}}
	session, err := s.dao.Sessions.GetByChatArea(ctx, area.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.TokenUsage = session.TokenUsage
	if session.MetaData != nil {
		result.Metadata = session.MetaData
	}
	result.RefreshedAt, result.RefreshAttemptAt = session.MetadataRefreshedAt, session.MetadataAttemptAt
	result.RefreshFailed = session.MetadataRefreshFailed
	return result, nil
}

func (s *Service) Refresh(ctx context.Context, area models.ChatArea) (modules.Snapshot, error) {
	return s.refresh(ctx, area, true)
}

func (s *Service) refresh(ctx context.Context, area models.ChatArea, force bool) (modules.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	session, err := s.dao.Sessions.GetOrCreate(ctx, area.ID)
	if err != nil {
		return modules.Snapshot{}, err
	}
	now := time.Now()
	if !force && session.MetadataAttemptAt != nil && now.Sub(*session.MetadataAttemptAt) < time.Hour {
		return s.Snapshot(ctx, area)
	}
	var metadata models.JSONMap
	if s.adapter != nil {
		if area.AreaType == models.AreaTypeGroup {
			if info, err := s.adapter.GetGroupInfoContext(ctx, area.TargetID); err == nil && info != nil {
				metadata = models.JSONMap{"group_id": area.TargetID, "group_name": CleanText(info.GroupName, 120), "member_count": info.MemberCount, "max_member_count": info.MaxMemberCount}
			}
		} else if info, err := s.adapter.GetStrangerInfoContext(ctx, area.TargetID); err == nil && info != nil {
			metadata = models.JSONMap{"user_id": area.TargetID, "nickname": CleanText(info.Nickname, 120)}
		}
	}
	if metadata == nil {
		failures.WithLabelValues("metadata_adapter").Inc()
	}
	writeCtx, writeCancel := AuditContext(ctx)
	defer writeCancel()
	if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return modules.Snapshot{}, ctx.Err()
	}
	if err := s.dao.SaveSnapshot(writeCtx, session.ID, now, metadata); err != nil {
		return modules.Snapshot{}, err
	}
	return s.Snapshot(writeCtx, area)
}

// CountUnfinished 为既有 inventory 指标提供超期交互数。
func (s *Service) CountUnfinished(ctx context.Context, before time.Time) (int64, error) {
	return s.dao.CountUnfinished(ctx, before)
}
