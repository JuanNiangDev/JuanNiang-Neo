// Package service 调度主动活跃任务，并重试管理操作的记忆投影。
package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"JuanNiang-Neo/internal/chatarea"
	"JuanNiang-Neo/internal/groupactivity/dao"
	"JuanNiang-Neo/internal/groupactivity/modules"
	"JuanNiang-Neo/internal/logging"
)

var log = logging.NewModule("group-activity")
var events = promauto.NewCounterVec(prometheus.CounterOpts{Name: "neo_group_activity_events_total", Help: "Group activity and action projection results."}, []string{"result"})
var ErrStale = errors.New("群聊已恢复、配置变化或不在发送时段")

type Runner func(context.Context, modules.Request) modules.Result
type Dependencies struct {
	Groups        func(context.Context) ([]modules.Group, string, error)
	Ready         func() bool
	Busy          func(string) bool
	Run           Runner
	ProjectAction func(context.Context, modules.Action) error
}
type running struct {
	groupID int64
	cancel  context.CancelFunc
}
type Service struct {
	dao        *dao.DAO
	deps       Dependencies
	mu         sync.Mutex
	active     map[string]running
	closed     bool
	done       chan struct{}
	wg         sync.WaitGroup
	once       sync.Once
	start      sync.Once
	connection string
}

func NewService(d *dao.DAO, deps Dependencies) *Service {
	return &Service{dao: d, deps: deps, active: map[string]running{}, done: make(chan struct{})}
}
func (s *Service) Start() {
	s.start.Do(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return
		}
		s.wg.Add(1)
		go s.loop()
	})
}
func (s *Service) Close() error {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		close(s.done)
		for _, r := range s.active {
			r.cancel()
		}
		s.mu.Unlock()
	})
	s.wg.Wait()
	return nil
}
func (s *Service) loop() {
	defer s.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	s.tick(time.Now())
	for {
		select {
		case <-s.done:
			return
		case now := <-ticker.C:
			s.tick(now)
		}
	}
}
func (s *Service) Config(ctx context.Context) (modules.Config, error) { return s.dao.Config(ctx) }
func (s *Service) SaveConfig(ctx context.Context, c modules.Config) error {
	if c.IdleMinutes < 1 || c.IdleMinutes > 43200 || utf8.RuneCountInString(c.ExtraPrompt) > 4000 || chatarea.SensitiveText(c.ExtraPrompt) {
		return errors.New("沉默时长为 1–43200 分钟，附加提示词最多 4000 字且不能包含敏感信息")
	}
	for _, clock := range []string{c.QuietStart, c.QuietEnd} {
		if _, e := time.Parse("15:04", clock); e != nil {
			return errors.New("免打扰时间使用 HH:mm")
		}
	}
	if c.QuietEnabled && c.QuietStart == c.QuietEnd {
		return errors.New("免打扰开始和结束时间不能相同")
	}
	if len(c.ExcludedGroups) > 2000 {
		return errors.New("排除群最多 2000 个")
	}
	for _, id := range c.ExcludedGroups {
		if id <= 0 {
			return errors.New("群号必须为正整数")
		}
	}
	slices.Sort(c.ExcludedGroups)
	c.ExcludedGroups = slices.Compact(c.ExcludedGroups)
	if e := s.dao.SaveConfig(ctx, &c, time.Now()); e != nil {
		return e
	}
	s.mu.Lock()
	for _, r := range s.active {
		r.cancel()
	}
	s.mu.Unlock()
	return nil
}
func InQuiet(now time.Time, c modules.Config) bool {
	if !c.QuietEnabled {
		return false
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	clock := now.In(loc).Format("15:04")
	if c.QuietStart < c.QuietEnd {
		return clock >= c.QuietStart && clock < c.QuietEnd
	}
	return clock >= c.QuietStart || clock < c.QuietEnd
}
func (s *Service) Observe(ctx context.Context, g modules.Group, id int64, platformAt, at time.Time) error {
	changed, e := s.dao.Observe(ctx, g, id, platformAt, at)
	if e != nil {
		events.WithLabelValues("observation_failed").Inc()
		return e
	}
	if changed {
		s.mu.Lock()
		for _, r := range s.active {
			if r.groupID == g.ID {
				r.cancel()
			}
		}
		s.mu.Unlock()
	}
	return nil
}
func (s *Service) tick(now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s.project(ctx, now)
	if s.deps.Groups == nil {
		return
	}
	groups, connection, e := s.deps.Groups(ctx)
	if e != nil || connection == "" {
		s.mu.Lock()
		s.connection = ""
		for _, r := range s.active {
			r.cancel()
		}
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	reconnect := s.connection != connection
	s.connection = connection
	if reconnect {
		for _, r := range s.active {
			r.cancel()
		}
	}
	s.mu.Unlock()
	if e = s.dao.SyncGroups(ctx, groups, now, reconnect); e != nil {
		log.Warn("群活动同步失败", "err", e)
		return
	}
	_ = s.dao.Recover(ctx)
	cfg, e := s.dao.Config(ctx)
	if e != nil {
		return
	}
	if !cfg.Enabled || InQuiet(now, cfg) || s.deps.Ready == nil || !s.deps.Ready() {
		s.mu.Lock()
		for _, r := range s.active {
			r.cancel()
		}
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	for _, r := range s.active {
		if slices.Contains(cfg.ExcludedGroups, r.groupID) {
			r.cancel()
		}
	}
	s.mu.Unlock()
	states, e := s.dao.States(ctx)
	if e != nil {
		return
	}
	for _, st := range states {
		if !st.Present || slices.Contains(cfg.ExcludedGroups, st.GroupID) || st.Cycle == st.TriggeredCycle {
			continue
		}
		from := st.ObservedFrom
		if st.LastMemberAt != nil && st.LastMemberAt.After(from) {
			from = *st.LastMemberAt
		}
		if cfg.EnabledAt.After(from) {
			from = cfg.EnabledAt
		}
		if now.Sub(from) < time.Duration(cfg.IdleMinutes)*time.Minute || s.deps.Busy != nil && s.deps.Busy(st.ChatAreaID) {
			continue
		}
		s.mu.Lock()
		if s.closed || len(s.active) >= 2 {
			s.mu.Unlock()
			return
		}
		rec, e := s.dao.Claim(ctx, st, cfg, now)
		if e != nil || rec == nil {
			s.mu.Unlock()
			continue
		}
		runCtx, runCancel := context.WithTimeout(context.Background(), 8*time.Minute)
		s.active[rec.ID] = running{st.GroupID, runCancel}
		s.wg.Add(1)
		s.mu.Unlock()
		events.WithLabelValues("triggered").Inc()
		go s.run(runCtx, *rec, cfg.ExtraPrompt)
	}
}
func (s *Service) Guard(ctx context.Context, r modules.Record) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	c, e := s.dao.Config(ctx)
	if e != nil {
		return e
	}
	if !c.Enabled || c.Version != r.ConfigVersion || slices.Contains(c.ExcludedGroups, r.GroupID) || InQuiet(time.Now(), c) {
		return ErrStale
	}
	st, e := s.dao.State(ctx, r.GroupID)
	if e != nil {
		return e
	}
	if !st.Present || st.Cycle != r.Cycle || st.ObservedFrom.After(r.StartedAt) || s.deps.Ready == nil || !s.deps.Ready() {
		return ErrStale
	}
	if s.deps.Busy != nil && s.deps.Busy(r.ChatAreaID) {
		return ErrStale
	}
	return nil
}
func (s *Service) run(ctx context.Context, r modules.Record, prompt string) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		if a, ok := s.active[r.ID]; ok {
			a.cancel()
		}
		delete(s.active, r.ID)
		s.mu.Unlock()
	}()
	result := modules.Result{Status: "failed"}
	defer func() {
		if p := recover(); p != nil {
			result.Error = "Agent 执行异常，投递状态待确认"
			result.Status = "unknown"
		}
		if result.Status == "" {
			result.Status = "failed"
		}
		result.Error = chatarea.CleanText(result.Error, 300)
		events.WithLabelValues(result.Status).Inc()
		end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := s.dao.Finish(end, r.ID, result, time.Now()); e != nil {
			events.WithLabelValues("record_write_failed").Inc()
			log.Warn("主动轮次终态写入失败", "id", r.ID, "err", e)
		}
	}()
	guard := func(c context.Context) error { return s.Guard(c, r) }
	if e := guard(ctx); e != nil {
		result.Status = "canceled"
		result.Error = e.Error()
		return
	}
	result = s.deps.Run(ctx, modules.Request{Record: r, ExtraPrompt: prompt, Guard: guard})
}
func (s *Service) States(ctx context.Context) ([]modules.State, error) {
	states, e := s.dao.States(ctx)
	if e != nil {
		return nil, e
	}
	c, e := s.dao.Config(ctx)
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	active := map[int64]bool{}
	for _, r := range s.active {
		active[r.groupID] = true
	}
	connected := s.connection != ""
	s.mu.Unlock()
	for i := range states {
		st := &states[i]
		switch {
		case !connected:
			st.Status = "offline"
		case !st.Present:
			st.Status = "left"
		case !c.Enabled:
			st.Status = "disabled"
		case slices.Contains(c.ExcludedGroups, st.GroupID):
			st.Status = "excluded"
		case active[st.GroupID]:
			st.Status = "running"
		case st.Cycle == st.TriggeredCycle:
			st.Status = "cycle_done"
		case InQuiet(time.Now(), c):
			st.Status = "quiet"
		case s.deps.Busy != nil && s.deps.Busy(st.ChatAreaID):
			st.Status = "busy"
		case s.deps.Ready != nil && !s.deps.Ready():
			st.Status = "unavailable"
		default:
			st.Status = "waiting"
		}
	}
	return states, nil
}
func (s *Service) decorate(ctx context.Context, r *modules.Record) {
	if r.EvidenceID != nil {
		content, forgotten, e := s.dao.Evidence(ctx, r.ChatAreaID, *r.EvidenceID)
		if e != nil {
			r.Forgotten = true
			return
		}
		r.Forgotten = forgotten
		if !forgotten {
			r.Content = chatarea.CleanText(content, 2000)
		}
	}
}
func (s *Service) Records(ctx context.Context, f modules.Filter) ([]modules.Record, int64, error) {
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	rows, n, e := s.dao.Records(ctx, f)
	for i := range rows {
		s.decorate(ctx, &rows[i])
	}
	return rows, n, e
}
func (s *Service) Record(ctx context.Context, id string) (modules.Record, error) {
	r, e := s.dao.Record(ctx, id)
	if e == nil {
		s.decorate(ctx, &r)
	}
	return r, e
}

// RecordAction 只保存回执；投影失败重试，不会重新执行 QQ 操作。
func (s *Service) RecordAction(ctx context.Context, a modules.Action) error {
	if a.GroupID <= 0 || a.ChatAreaID == "" {
		return errors.New("管理回执缺少目标区域")
	}
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	a.Summary = chatarea.CleanText(a.Summary, 500)
	a.Error = chatarea.CleanText(a.Error, 300)
	a.ProjectionStatus = "done"
	if a.Status == "succeeded" && a.Summary != "" {
		a.ProjectionStatus = "pending"
	}
	a.NextProjectionAt = time.Now()
	err := s.dao.SaveAction(ctx, &a)
	if err != nil {
		events.WithLabelValues("action_audit_failed").Inc()
	}
	return err
}
func (s *Service) project(ctx context.Context, now time.Time) {
	if s.deps.ProjectAction == nil {
		return
	}
	rows, e := s.dao.PendingActions(ctx, now)
	if e != nil {
		return
	}
	for _, a := range rows {
		e := s.deps.ProjectAction(ctx, a)
		if e != nil {
			events.WithLabelValues("memory_projection_failed").Inc()
			log.Warn("群管理记忆投影失败", "id", a.ID, "err", e)
		}
		if end := s.dao.FinishAction(ctx, a, e); end != nil {
			log.Warn("群管理投影回执失败", "err", end)
		}
	}
}
func (s *Service) Actions(ctx context.Context, group, user int64) ([]modules.Action, error) {
	rows, e := s.dao.Actions(ctx, group, user)
	for i := range rows {
		a := &rows[i]
		if a.EvidenceID != nil {
			_, forgotten, err := s.dao.Evidence(ctx, a.ChatAreaID, *a.EvidenceID)
			if forgotten || err != nil {
				a.Summary = ""
			}
		}
	}
	return rows, e
}

// AttachActionEvidence 将投影成功的证据 ID 持久化供审计撤销使用。
func (s *Service) AttachActionEvidence(ctx context.Context, id string, record int64) error {
	return s.dao.AttachActionEvidence(ctx, id, record)
}
