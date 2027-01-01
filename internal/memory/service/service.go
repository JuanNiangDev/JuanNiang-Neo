// Package service 实现 Memory V2 的写入、形成、召回、索引与 GC 业务逻辑。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"JuanNiang-Neo/internal/chatarea"
	"JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
)

var (
	ErrClosed               = errors.New("memory service closed")
	ErrInvalidScope         = errors.New("memory: invalid scope")
	ErrSensitive            = errors.New("memory: sensitive content rejected")
	ErrPermission           = errors.New("memory: permission denied")
	ErrInvalidProposal      = errors.New("memory: invalid proposal")
	ErrFormationUnavailable = errors.New("Memory V2 压缩未就绪")
	ErrPolicyDisabled       = errors.New("当前会话的 Memory V2 策略已禁用")
)

type WorkingStore interface {
	Append(ctx context.Context, chatAreaID string, message modules.WorkingMessage, window int, ttl time.Duration) error
	List(ctx context.Context, chatAreaID string) ([]modules.WorkingMessage, error)
	Len(ctx context.Context, chatAreaID string) (int, error)
	Clear(ctx context.Context, chatAreaID string) error
}

type FormationFunc func(ctx context.Context, chatAreaID, existingSummary string, messages []modules.WorkingMessage) ([]modules.FormationProposal, string, error)

type DenseHit struct {
	ID    string
	Score float64
}

type Indexer interface {
	Upsert(ctx context.Context, namespace, id, content string) error
	Delete(ctx context.Context, namespace, id string) error
	Search(ctx context.Context, namespace, query string, limit int) ([]DenseHit, error)
}

type Config struct {
	FormationPoll        time.Duration
	FormationWorkers     int
	OutboxPoll           time.Duration
	GCPoll               time.Duration
	Lease                time.Duration
	CheckWorkingEvidence bool
}

func defaultConfig(c Config) Config {
	if c.FormationPoll <= 0 {
		c.FormationPoll = time.Second
	}
	if c.FormationWorkers <= 0 {
		c.FormationWorkers = 4
	}
	if c.OutboxPoll <= 0 {
		c.OutboxPoll = time.Second
	}
	if c.GCPoll <= 0 {
		c.GCPoll = time.Hour
	}
	if c.Lease <= 0 {
		c.Lease = 2 * time.Minute
	}
	return c
}

type Service struct {
	dao       *dao.Dao
	working   WorkingStore
	formation FormationFunc
	indexer   Indexer
	conf      Config

	done      chan struct{}
	startOnce sync.Once
	closeOnce sync.Once
	wg        sync.WaitGroup
	areaMu    sync.Mutex
	areaLocks map[string]*sync.Mutex
}

func NewService(d *dao.Dao, working WorkingStore, formation FormationFunc, indexer Indexer, conf Config) *Service {
	return &Service{
		dao: d, working: working, formation: formation, indexer: indexer,
		conf: defaultConfig(conf), done: make(chan struct{}), areaLocks: make(map[string]*sync.Mutex),
	}
}

func (s *Service) Start() {
	s.startOnce.Do(func() {
		s.wg.Add(s.conf.FormationWorkers + 2)
		for range s.conf.FormationWorkers {
			go s.formationLoop()
		}
		go s.outboxLoop()
		go s.gcLoop()
	})
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() { close(s.done) })
	s.wg.Wait()
	return nil
}

func (s *Service) isClosed() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *Service) ObserveTurn(ctx context.Context, req modules.ObserveTurnRequest) error {
	if s.isClosed() {
		return ErrClosed
	}
	if req.ChatAreaID == "" {
		return ErrInvalidScope
	}
	req.Message.Content = sanitizeWorkingContent(req.Message.Content)
	if req.Message.Content == "" {
		return nil
	}
	if req.Message.CreatedAt.IsZero() {
		req.Message.CreatedAt = time.Now()
	}
	if req.ChatRecordID != nil {
		if req.Message.Metadata == nil {
			req.Message.Metadata = modules.JSONMap{}
		}
		req.Message.Metadata["chat_record_id"] = *req.ChatRecordID
	}
	policy, err := s.dao.GetPolicy(ctx, req.ChatAreaID)
	if err != nil || !policy.Enabled {
		return err
	}
	if s.working == nil {
		return nil
	}
	if s.conf.CheckWorkingEvidence {
		if _, err := s.readWorking(ctx, req.ChatAreaID); err != nil {
			return err
		}
	}
	req.Message.ObservationID = observationID(req.Message)

	if err := s.working.Append(ctx, req.ChatAreaID, req.Message, policy.WorkingWindow, time.Duration(policy.WorkingTTLSeconds)*time.Second); err != nil {
		return fmt.Errorf("observe turn -> append working: %w", err)
	}
	if !req.AllowFormation {
		return nil
	}
	return s.queueFormation(ctx, req.ChatAreaID, policy)
}

// QueueFormation 按当前策略安排自动形成。
func (s *Service) QueueFormation(ctx context.Context, chatAreaID string) error {
	if s.isClosed() {
		return ErrClosed
	}
	if chatAreaID == "" {
		return ErrInvalidScope
	}
	policy, err := s.dao.GetPolicy(ctx, chatAreaID)
	if err != nil || !policy.Enabled {
		return err
	}
	return s.queueFormation(ctx, chatAreaID, policy)
}

// RequestCompaction 立即安排形成，已有任务由同一 ChatArea 的队列合并。
func (s *Service) RequestCompaction(ctx context.Context, chatAreaID string) error {
	if s.isClosed() {
		return ErrClosed
	}
	if chatAreaID == "" {
		return ErrInvalidScope
	}
	if s.working == nil || s.formation == nil {
		return ErrFormationUnavailable
	}
	policy, err := s.dao.GetPolicy(ctx, chatAreaID)
	if err != nil {
		return err
	}
	if !policy.Enabled {
		return ErrPolicyDisabled
	}
	return s.dao.EnqueueFormation(ctx, chatAreaID, time.Now())
}

func (s *Service) queueFormation(ctx context.Context, chatAreaID string, policy modules.MemoryPolicy) error {
	available := time.Now().Add(time.Duration(policy.IdleFormationSeconds) * time.Second)
	if s.working != nil {
		if n, lerr := s.working.Len(ctx, chatAreaID); lerr == nil && n >= policy.FormationThreshold {
			// 满载窗口仍包含已覆盖消息。只有未覆盖的可提取消息计入阈值。
			state, stateErr := s.dao.GetWorkingState(ctx, chatAreaID)
			messages, listErr := s.working.List(ctx, chatAreaID)
			if stateErr == nil && listErr == nil {
				pending, _ := formationWindow(state, messages)
				if len(pending) >= policy.FormationThreshold {
					available = time.Now()
				}
			}
		}
	}
	return s.dao.EnqueueFormation(ctx, chatAreaID, available)
}

func (s *Service) RecordExecution(ctx context.Context, execution modules.PluginExecution) error {
	if execution.ID == "" || execution.PluginPPID == "" || execution.Entry == "" {
		return ErrInvalidProposal
	}
	if execution.StartedAt.IsZero() {
		execution.StartedAt = time.Now()
	}
	return s.dao.SavePluginExecution(ctx, &execution)
}

func (s *Service) ObservePluginOutput(ctx context.Context, req modules.ObserveTurnRequest) error {
	ppid, _ := req.Message.Metadata["plugin_ppid"].(string)
	observe, allowExtract, err := s.ResolvePluginOutputPolicy(ctx, req.ChatAreaID, ppid, "working", req.AllowFormation)
	if err != nil {
		return err
	}
	if !observe {
		return nil
	}
	req.AllowFormation = allowExtract
	req.Message.Role = "assistant"
	req.Message.Source = "plugin"
	return s.ObserveTurn(ctx, req)
}

func (s *Service) ProposePluginMemory(ctx context.Context, proposal modules.PluginMemoryProposal) error {
	if proposal.ChatAreaID == "" || proposal.PluginPPID == "" || proposal.ExecutionID == "" {
		return ErrInvalidScope
	}
	policy, err := s.dao.GetPolicy(ctx, proposal.ChatAreaID)
	if err != nil {
		return err
	}
	if !policy.Enabled {
		return nil
	}
	if strings.HasPrefix(proposal.DedupeKey, responseStrategyPrefix) {
		return ErrInvalidProposal
	}
	proposal.Content = strings.TrimSpace(proposal.Content)
	if utf8.RuneCountInString(proposal.Content) == 0 || utf8.RuneCountInString(proposal.Content) > 500 {
		return ErrInvalidProposal
	}
	if isSensitive(proposal.Content) {
		return ErrSensitive
	}
	if proposal.Importance <= 0 || proposal.Importance > 1 {
		proposal.Importance = 0.5
	}
	maxTTL := 180 * 24 * time.Hour
	switch proposal.Kind {
	case modules.KindFact:
		if proposal.DedupeKey == "" {
			return fmt.Errorf("%w: fact requires dedupe_key", ErrInvalidProposal)
		}
	case modules.KindEpisode:
		if proposal.TTL <= 0 {
			proposal.TTL = 90 * 24 * time.Hour
		}
	case modules.KindState:
		if proposal.TTL <= 0 {
			return fmt.Errorf("%w: state requires ttl", ErrInvalidProposal)
		}
	default:
		return ErrInvalidProposal
	}
	if proposal.TTL > maxTTL {
		proposal.TTL = maxTTL
	}
	var expires *time.Time
	if proposal.TTL > 0 {
		t := time.Now().Add(proposal.TTL)
		expires = &t
	}
	subject := "0"
	if proposal.SubjectUserID != nil {
		subject = fmt.Sprintf("%d", *proposal.SubjectUserID)
	}
	dedupePart := proposal.DedupeKey
	if dedupePart == "" {
		sum := sha256.Sum256([]byte(strings.Join([]string{proposal.ExecutionID, string(proposal.Kind), proposal.Content}, "\x00")))
		dedupePart = "execution:" + hex.EncodeToString(sum[:])
	}
	idempotency := strings.Join([]string{proposal.PluginPPID, proposal.ChatAreaID, subject, dedupePart}, ":")
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: proposal.ChatAreaID, SubjectUserID: proposal.SubjectUserID,
		Kind: proposal.Kind, FactKey: proposal.DedupeKey, Content: proposal.Content,
		Status: modules.StatusActive, Confidence: 1, Importance: proposal.Importance,
		PluginPPID: proposal.PluginPPID, PluginExecutionID: stringPtr(proposal.ExecutionID),
		IdempotencyKey: idempotency, ExpiresAt: expires,
	}
	if err := s.prepareMemoryItem(ctx, &item); err != nil {
		return err
	}
	source := newSource(nil, "", proposal.ExecutionID, proposal.Content, time.Now())
	source.SourceType = "plugin"
	source.PluginPPID = proposal.PluginPPID
	return s.dao.UpsertMemory(ctx, &item, &source, chatNamespace(proposal.ChatAreaID))
}

func (s *Service) ManagePersona(ctx context.Context, isAdmin bool, item modules.AgentPersonaItem) error {
	if !isAdmin {
		return ErrPermission
	}
	if item.Layer != "learned_style" && item.Layer != "autobiographical" {
		return ErrInvalidProposal
	}
	item.Content = strings.TrimSpace(item.Content)
	if item.Content == "" || utf8.RuneCountInString(item.Content) > 2000 || isSensitive(item.Content) {
		return ErrInvalidProposal
	}
	if item.Status == "" {
		item.Status = modules.StatusCandidate
	}
	if item.Status != modules.StatusCandidate && item.Status != modules.StatusActive && item.Status != modules.StatusDisabled {
		return ErrInvalidProposal
	}
	if item.Confidence == 0 {
		item.Confidence = 1
	}
	if item.Confidence < 0 || item.Confidence > 1 {
		return ErrInvalidProposal
	}
	return s.dao.SavePersona(ctx, &item)
}

func (s *Service) Recall(ctx context.Context, req modules.RecallRequest) (modules.RecallBundle, error) {
	if req.ChatAreaID == "" {
		return modules.RecallBundle{}, ErrInvalidScope
	}
	if req.TokenBudget <= 0 {
		req.TokenBudget = 1200
	}
	if req.Timeout <= 0 {
		req.Timeout = 1500 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()
	policy, err := s.dao.GetPolicy(ctx, req.ChatAreaID)
	if err != nil {
		return modules.RecallBundle{}, err
	}

	kinds := consumerKinds(req.Consumer, req.AllowedKinds)
	wantStrategies := policy.Enabled && req.Consumer == modules.ConsumerAgent && req.CurrentUserID != 0 && slices.Contains(kinds, modules.KindResponseStrategy)
	kinds = slices.DeleteFunc(kinds, func(kind modules.MemoryKind) bool { return kind == modules.KindResponseStrategy })
	subjectUserIDs := recallSubjectUserIDs(req)
	allowDurable := policy.Enabled && len(kinds) > 0
	type result struct {
		name  string
		items []modules.MemoryItem
		hits  []DenseHit
		err   error
	}
	ch := make(chan result, 4)
	lanes := 3
	if wantStrategies {
		lanes++
		go func() {
			items, err := s.dao.RecentMemory(ctx, req.ChatAreaID, []int64{req.CurrentUserID}, []modules.MemoryKind{modules.KindResponseStrategy}, 8)
			ch <- result{name: "strategies", items: items, err: err}
		}()
	}
	go func() {
		if !allowDurable {
			ch <- result{name: "lexical"}
			return
		}
		items, err := s.lexicalCandidates(ctx, req.ChatAreaID, req.Query, subjectUserIDs, kinds, 30)
		ch <- result{name: "lexical", items: items, err: err}
	}()
	go func() {
		if !allowDurable {
			ch <- result{name: "recent"}
			return
		}
		items, err := s.dao.RecentMemory(ctx, req.ChatAreaID, subjectUserIDs, kinds, 30)
		ch <- result{name: "recent", items: items, err: err}
	}()
	go func() {
		if !allowDurable || s.indexer == nil || strings.TrimSpace(req.Query) == "" {
			ch <- result{name: "dense"}
			return
		}
		hits, err := s.indexer.Search(ctx, chatNamespace(req.ChatAreaID), normalizeQuery(req.Query), 30)
		ch <- result{name: "dense", hits: hits, err: err}
	}()

	results := make(map[string]result, lanes)
collect:
	for range lanes {
		select {
		case r := <-ch:
			if r.err == nil {
				results[r.name] = r
			}
		case <-ctx.Done():
			break collect
		}
	}

	// 插件来源可能只保存在证据链上（旧数据或多来源条目），分类器需在融合前
	// 统一检查，不能靠未必存在的 item.PluginPPID 决定可见性。
	pluginDerived := make(map[string]bool)
	if req.Consumer == modules.ConsumerRelevance || req.Consumer == modules.ConsumerModeration {
		var ids []string
		for _, r := range results {
			for _, item := range r.items {
				ids = append(ids, item.ID)
			}
			for _, hit := range r.hits {
				ids = append(ids, hit.ID)
			}
		}
		blocked, err := s.dao.PluginDerivedMemoryIDs(ctx, req.ChatAreaID, ids)
		if err != nil {
			return modules.RecallBundle{}, fmt.Errorf("recall -> plugin provenance: %w", err)
		}
		for _, id := range blocked {
			pluginDerived[id] = true
		}
	}
	itemByID := make(map[string]modules.MemoryItem)
	ranks := make(map[string]float64)
	addRanked := func(items []modules.MemoryItem, weight float64) {
		for i, item := range items {
			if !slices.Contains(kinds, item.Kind) || pluginDerived[item.ID] || !consumerAllowsItem(req.Consumer, item) {
				continue
			}
			itemByID[item.ID] = item
			ranks[item.ID] += weight / float64(60+i+1)
		}
	}
	addRanked(results["lexical"].items, 1.1)
	addRanked(results["recent"].items, 0.8)
	if dense := results["dense"].hits; len(dense) > 0 {
		ids := make([]string, 0, len(dense))
		for _, hit := range dense {
			ids = append(ids, hit.ID)
		}
		if items, err := s.dao.GetMemoryByIDs(ctx, req.ChatAreaID, subjectUserIDs, ids); err == nil {
			for _, item := range items {
				if slices.Contains(kinds, item.Kind) && !pluginDerived[item.ID] && consumerAllowsItem(req.Consumer, item) {
					itemByID[item.ID] = item
				}
			}
			for i, hit := range dense {
				if _, ok := itemByID[hit.ID]; ok {
					ranks[hit.ID] += 1.2/float64(60+i+1) + hit.Score*0.01
				}
			}
		}
	}

	type scored struct {
		item  modules.MemoryItem
		score float64
	}
	scoredItems := make([]scored, 0, len(itemByID))
	now := time.Now()
	for id, item := range itemByID {
		strength := modules.EffectiveStrength(item, now)
		if strength <= policy.DormantThreshold {
			continue
		}
		score := ranks[id] + item.Confidence*0.008 + item.Importance*0.008 + strength*0.012
		if strength >= policy.ProtectionLine || modules.IsPinned(item) {
			score += 0.004
		}
		scoredItems = append(scoredItems, scored{item: item, score: score})
	}
	sort.Slice(scoredItems, func(i, j int) bool { return scoredItems[i].score > scoredItems[j].score })

	bundle := modules.RecallBundle{}
	// 全局人格只属于主 Agent。相关性和违禁检测只能使用当前 ChatArea 的
	// 最小证据集，不能让人格内容影响分类边界。
	if req.Consumer == modules.ConsumerAgent {
		personas, err := s.dao.ListPersona(ctx)
		if err != nil {
			personas = nil
		}
		for _, p := range personas {
			if p.Layer != "learned_style" && p.Layer != "autobiographical" {
				continue
			}
			entry := modules.RecallEntry{ID: p.ID, Kind: modules.KindFact, Content: p.Content, Source: "persona:" + p.Layer, Confidence: p.Confidence, Importance: 1}
			if addEntryWithinBudget(&bundle, &bundle.Persona, entry, req.TokenBudget) {
				continue
			}
			break
		}
		for _, item := range results["strategies"].items {
			strength := modules.EffectiveStrength(item, now)
			if item.SubjectUserID == nil || *item.SubjectUserID != req.CurrentUserID ||
				strength <= policy.DormantThreshold || !isCanonicalResponseStrategy(item) {
				continue
			}
			if !addEntryWithinBudget(&bundle, &bundle.ResponseStrategies, modules.RecallEntry{
				ID: item.ID, Kind: item.Kind, Content: item.Content, Source: "user_feedback",
				Confidence: item.Confidence, Strength: strength,
			}, req.TokenBudget) {
				break
			}
		}
		if state, err := s.dao.GetWorkingState(ctx, req.ChatAreaID); policy.Enabled && err == nil && state != nil && strings.TrimSpace(state.Summary) != "" {
			entry := modules.RecallEntry{
				ID: state.ID, Kind: modules.KindLegacySummary, Content: strings.TrimSpace(state.Summary),
				Source: "working_summary", Confidence: 0.7, Importance: 0.7,
			}
			_ = addEntryWithinBudget(&bundle, &bundle.Items, entry, req.TokenBudget)
		}
	}
	selectedIDs := make([]string, 0, len(scoredItems))
	for _, sc := range scoredItems {
		strength := modules.EffectiveStrength(sc.item, now)
		entry := modules.RecallEntry{
			ID: sc.item.ID, Kind: sc.item.Kind, Content: sc.item.Content, Source: "memory", Confidence: sc.item.Confidence,
			Importance: sc.item.Importance, Strength: strength,
			Protected: strength >= policy.ProtectionLine || modules.IsPinned(sc.item), Pinned: modules.IsPinned(sc.item),
			Score: sc.score, ExpiresAt: sc.item.ExpiresAt,
		}
		if !addEntryWithinBudget(&bundle, &bundle.Items, entry, req.TokenBudget) {
			break
		}
		selectedIDs = append(selectedIDs, sc.item.ID)
	}
	if len(selectedIDs) > 0 {
		_ = s.dao.TouchMemory(context.Background(), selectedIDs)
	}
	if policy.Enabled && s.working != nil {
		if working, err := s.readWorking(ctx, req.ChatAreaID); err == nil {
			for i := len(working) - 1; i >= 0; i-- {
				m := working[i]
				if m.Source == "user" && m.Role == "user" && m.MessageID != "" && slices.Contains(req.ExcludeWorkingMessageIDs, m.MessageID) {
					continue
				}
				if !consumerAllowsWorking(req.Consumer, m) {
					continue
				}
				t := estimateTokens(m.Content)
				if bundle.Tokens+t > req.TokenBudget {
					break
				}
				bundle.Working = append(bundle.Working, m)
				bundle.Tokens += t
			}
			for i, j := 0, len(bundle.Working)-1; i < j; i, j = i+1, j-1 {
				bundle.Working[i], bundle.Working[j] = bundle.Working[j], bundle.Working[i]
			}
		}
	}
	return bundle, nil
}

func (s *Service) lexicalCandidates(ctx context.Context, areaID, query string, subjectUserIDs []int64, kinds []modules.MemoryKind, limit int) ([]modules.MemoryItem, error) {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	seen := make(map[string]modules.MemoryItem)
	for _, term := range terms {
		items, err := s.dao.SearchMemory(ctx, areaID, term, subjectUserIDs, kinds, limit)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			seen[item.ID] = item
		}
	}
	out := make([]modules.MemoryItem, 0, len(seen))
	for _, item := range seen {
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) formationLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.conf.FormationPoll)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), s.conf.Lease)
			job, err := s.dao.ClaimFormation(ctx, s.conf.Lease)
			if err == nil && job != nil {
				areaLock := s.formationAreaLock(job.ChatAreaID)
				areaLock.Lock()
				err = s.processFormation(ctx, job)
				_ = s.dao.FinishFormation(context.Background(), job.ID, err)
				areaLock.Unlock()
			}
			cancel()
		}
	}
}

func (s *Service) formationAreaLock(chatAreaID string) *sync.Mutex {
	s.areaMu.Lock()
	defer s.areaMu.Unlock()
	lock := s.areaLocks[chatAreaID]
	if lock == nil {
		lock = &sync.Mutex{}
		s.areaLocks[chatAreaID] = lock
	}
	return lock
}

func (s *Service) processFormation(ctx context.Context, job *modules.MemoryFormationJob) error {
	if s.working == nil || s.formation == nil {
		return nil
	}
	policy, err := s.dao.GetPolicy(ctx, job.ChatAreaID)
	if err != nil || !policy.Enabled {
		return err
	}
	messages, err := s.readWorking(ctx, job.ChatAreaID)
	if err != nil || len(messages) == 0 {
		return err
	}
	state, err := s.dao.GetWorkingState(ctx, job.ChatAreaID)
	if err != nil {
		return err
	}
	existing := ""
	if state != nil {
		existing = state.Summary
	}
	formationMessages, covered := formationWindow(state, messages)
	if len(formationMessages) == 0 {
		return nil
	}
	var proposals []modules.FormationProposal
	summary := existing
	evidence := formationMessages
	if formationHasUserEvidence(formationMessages) {
		// 少量已覆盖旁听只作为支持证据，便于跨形成批次确认重复黑话。
		// 它们不推进计数，也不能单独触发第二次模型调用。
		evidence = appendFormationSupport(formationMessages, messages)
		proposals, summary, err = s.formation(ctx, job.ChatAreaID, existing, evidence)
		if err != nil {
			return err
		}
	}
	// 回复方式只使用有限、可从原文验证的规则，不接受模型借同一来源额外猜测偏好。
	proposals = slices.DeleteFunc(proposals, func(p modules.FormationProposal) bool { return p.Kind == modules.KindResponseStrategy })
	// 明确的有限值反馈由原文确定性补齐，避免一条反馈里只学到一个槽位。
	proposals = append(proposals, explicitResponseStrategies(evidence)...)
	catalog, err := s.FormationCatalog(ctx, job.ChatAreaID, evidence)
	if err != nil {
		return err
	}
	for _, proposal := range proposals {
		if proposal.Action == "noop" || proposal.Action == "" {
			continue
		}
		if err := validateFormationProposal(proposal); err != nil {
			continue
		}
		var sources []modules.MemorySource
		var strategySource *modules.MemorySource
		if proposal.Kind == modules.KindResponseStrategy {
			proposal, strategySource = formResponseStrategy(proposal, evidence)
			if strategySource == nil {
				continue
			}
		} else {
			if !formationSupport(proposal, evidence) {
				continue
			}
			proposal.FactKey = normalizeFormationKey(proposal, catalog)
			sources = formationProposalSources(proposal, evidence)
			if len(sources) == 0 {
				continue
			}
		}
		var expires *time.Time
		if proposal.TTLSeconds > 0 {
			t := time.Now().Add(time.Duration(proposal.TTLSeconds) * time.Second)
			expires = &t
		}
		item := modules.MemoryItem{
			Scope: modules.ScopeChatArea, ChatAreaID: job.ChatAreaID, SubjectUserID: proposal.SubjectUserID,
			Kind: proposal.Kind, Layer: proposal.Layer, FactKey: proposal.FactKey, Content: proposal.Content,
			Status: modules.StatusActive, Confidence: proposal.Confidence, Importance: proposal.Importance, ExpiresAt: expires,
			Metadata: modules.JSONMap{"formation": true},
		}
		applyPluginOrigin(&item, sources)
		if err := s.prepareMemoryItem(ctx, &item); err != nil {
			return err
		}
		fingerprintParts := []string{job.ID, job.ChatAreaID, string(proposal.Kind), proposal.FactKey, proposal.Content}
		if strategySource != nil {
			fingerprintParts = append(fingerprintParts, strategySource.OneBotMessageID)
		}
		fingerprint := sha256.Sum256([]byte(strings.Join(fingerprintParts, "\x00")))
		item.IdempotencyKey = "formation:" + hex.EncodeToString(fingerprint[:])
		if strategySource != nil {
			if err := s.dao.UpsertResponseStrategy(ctx, &item, *strategySource, chatNamespace(job.ChatAreaID)); err != nil {
				return err
			}
			continue
		}
		if err := s.dao.UpsertMemorySources(ctx, &item, sources, chatNamespace(job.ChatAreaID)); err != nil {
			return err
		}
		catalog = append([]modules.MemoryItem{item}, catalog...)
	}
	if state == nil {
		state = &modules.MemoryWorkingState{ChatAreaID: job.ChatAreaID}
	}
	if slices.ContainsFunc(formationMessages, func(message modules.WorkingMessage) bool { return !message.ResponseFeedback }) {
		state.Summary = sanitizeFormationSummary(stripResponseFeedback(summary), stripResponseFeedback(existing))
	}
	state.CoveredObservations = covered
	state.MessageCount += len(formationMessages)
	for _, message := range formationMessages {
		if recordID := workingChatRecordID(message); recordID > state.CoveredChatRecordID {
			state.CoveredChatRecordID = recordID
		}
	}
	if err := s.dao.SaveWorkingState(ctx, state); err != nil {
		return err
	}
	return nil
}

// formationWindow 只推进模型实际读取的快照。消息可在模型工作时追加，
// 也可能以比已覆盖的记录更早的时间或 ID 到达 Redis。
func formationWindow(state *modules.MemoryWorkingState, messages []modules.WorkingMessage) (pending []modules.WorkingMessage, covered []string) {
	seen := make(map[string]struct{})
	if state != nil {
		for _, id := range state.CoveredObservations {
			seen[id] = struct{}{}
		}
	}
	for _, message := range messages {
		if managed, _ := message.Metadata["management_event"].(bool); managed {
			continue
		}
		if allowed, ok := message.Metadata["allow_extract"].(bool); (ok && !allowed) || (message.Source == "plugin" && !allowed) {
			continue
		}
		id := message.ObservationID
		if id == "" {
			// 滚动升级后旧 Redis 项没有观察 ID，用其原始字段稳定识别。
			key := fmt.Sprintf("%q:%q:%q:%q:%d:%d:%q", message.Role, message.Source, message.SourceRef,
				message.MessageID, message.UserID, message.CreatedAt.UnixNano(), message.Content)
			sum := sha256.Sum256([]byte(key))
			id = hex.EncodeToString(sum[:])
			if state != nil && state.CoveredObservations == nil {
				recordID := workingChatRecordID(message)
				if (recordID > 0 && recordID <= state.CoveredChatRecordID) ||
					(recordID == 0 && !state.UpdatedAt.IsZero() && !message.CreatedAt.After(state.UpdatedAt)) {
					seen[id] = struct{}{}
				}
			}
		}
		if _, ok := seen[id]; !ok {
			pending = append(pending, message)
		}
		// 只保留当前窗口仍存在的覆盖 ID，数据库大小受窗口长度约束。
		covered = append(covered, id)
		seen[id] = struct{}{}
	}
	return pending, covered
}

func (s *Service) outboxLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.conf.OutboxPoll)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			if s.indexer == nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), s.conf.Lease)
			jobs, err := s.dao.ClaimOutbox(ctx, 50, s.conf.Lease)
			if err == nil {
				for _, job := range jobs {
					runErr := s.processOutbox(ctx, &job)
					_ = s.dao.FinishOutbox(context.Background(), job.ID, runErr)
				}
			}
			cancel()
		}
	}
}

func (s *Service) processOutbox(ctx context.Context, job *modules.MemoryIndexOutbox) error {
	operation, content, err := s.dao.ResolveIndexState(ctx, job.MemoryItemID)
	if err != nil {
		return err
	}
	if operation == modules.OutboxDelete {
		return s.indexer.Delete(ctx, job.Namespace, job.MemoryItemID)
	}
	return s.indexer.Upsert(ctx, job.Namespace, job.MemoryItemID, content)
}

func (s *Service) gcLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.conf.GCPoll)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			_ = s.RunGC(ctx, time.Now())
			cancel()
		}
	}
}

func (s *Service) ListPluginMemory(ctx context.Context, ppid, executionID string, limit int) ([]modules.MemoryItem, error) {
	items, err := s.dao.ListPluginMemory(ctx, ppid, executionID, limit)
	decorateEffectiveStrength(items, time.Now())
	return items, err
}

func (s *Service) DisableMemory(ctx context.Context, id string) error {
	return s.dao.DisableMemory(ctx, id)
}

func (s *Service) ListMemory(ctx context.Context, chatAreaID, ppid, executionID, kind, status string, limit, offset int) ([]modules.MemoryItem, int64, error) {
	items, total, err := s.dao.ListMemory(ctx, chatAreaID, ppid, executionID, kind, status, limit, offset)
	decorateEffectiveStrength(items, time.Now())
	return items, total, err
}

func (s *Service) ListSources(ctx context.Context, memoryItemID string) ([]modules.MemorySource, error) {
	return s.dao.ListSources(ctx, memoryItemID)
}

func (s *Service) ListPersona(ctx context.Context) ([]modules.AgentPersonaItem, error) {
	return s.dao.ListAllPersona(ctx)
}

// ForgetChatArea 串行化区域形成与遗忘，先保存持久化边界再清理可丢失窗口。
func (s *Service) ForgetChatArea(ctx context.Context, chatAreaID string) error {
	if chatAreaID == "" {
		return ErrInvalidScope
	}
	lock := s.formationAreaLock(chatAreaID)
	lock.Lock()
	defer lock.Unlock()
	if err := s.dao.ForgetChatArea(ctx, chatAreaID); err != nil {
		return err
	}
	if s.working != nil {
		_ = s.working.Clear(ctx, chatAreaID)
	}
	return nil
}

func (s *Service) QueueNamespaceRebuild(ctx context.Context, chatAreaID string) error {
	if chatAreaID == "" {
		return ErrInvalidScope
	}
	return s.dao.QueueNamespaceRebuild(ctx, chatAreaID)
}

func (s *Service) ListOutbox(ctx context.Context, status string, limit int) ([]modules.MemoryIndexOutbox, error) {
	return s.dao.ListOutbox(ctx, status, limit)
}

func (s *Service) RetryOutbox(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalidProposal
	}
	return s.dao.RetryOutbox(ctx, id)
}

func (s *Service) GetMigrationStatus(ctx context.Context) (modules.MigrationStatus, error) {
	return s.dao.GetMigrationStatus(ctx)
}

func (s *Service) ListPluginExecutions(
	ctx context.Context,
	chatAreaID, ppid, status string,
	limit, offset int,
) ([]modules.PluginExecution, int64, error) {
	return s.dao.ListPluginExecutions(ctx, chatAreaID, ppid, status, limit, offset)
}

// AddMemory 供管理员手工录入当前 ChatArea 的只读事实/事件。全局人格必须走
// ManagePersona，避免聊天事实绕过人格分层。
func (s *Service) AddMemory(ctx context.Context, isAdmin bool, item modules.MemoryItem) error {
	if !isAdmin {
		return ErrPermission
	}
	if item.Scope != modules.ScopeChatArea || item.ChatAreaID == "" {
		return ErrInvalidScope
	}
	if strings.HasPrefix(item.FactKey, responseStrategyPrefix) {
		return ErrInvalidProposal
	}
	item.Content = strings.TrimSpace(item.Content)
	if item.Content == "" || utf8.RuneCountInString(item.Content) > 500 || isSensitive(item.Content) {
		return ErrInvalidProposal
	}
	if item.Kind != modules.KindFact && item.Kind != modules.KindProfile && item.Kind != modules.KindEpisode && item.Kind != modules.KindRelationship && item.Kind != modules.KindState && item.Kind != modules.KindGroupCulture && item.Kind != modules.KindLegacySummary {
		return ErrInvalidProposal
	}
	if item.Kind == modules.KindState {
		now := time.Now()
		if item.ExpiresAt == nil || !item.ExpiresAt.After(now) || item.ExpiresAt.After(now.Add(180*24*time.Hour)) {
			return fmt.Errorf("%w: 状态记忆的有效期必须在未来 180 天内", ErrInvalidProposal)
		}
	}
	item.ID = ""
	item.Status = modules.StatusActive
	if item.Confidence <= 0 || item.Confidence > 1 {
		item.Confidence = 1
	}
	if item.Importance <= 0 || item.Importance > 1 {
		item.Importance = 0.5
	}
	if err := s.prepareMemoryItem(ctx, &item); err != nil {
		return err
	}
	source := newSource(nil, "", "", item.Content, time.Now())
	source.SourceType = "admin"
	return s.dao.UpsertMemory(ctx, &item, &source, chatNamespace(item.ChatAreaID))
}

func (s *Service) GetPolicy(ctx context.Context, chatAreaID string) (modules.MemoryPolicy, error) {
	return s.dao.GetPolicy(ctx, chatAreaID)
}

func (s *Service) SavePolicy(ctx context.Context, policy *modules.MemoryPolicy) error {
	if policy == nil || policy.WorkingTTLSeconds <= 0 || policy.WorkingTTLSeconds > int64((30*24*time.Hour).Seconds()) ||
		policy.WorkingWindow <= 0 || policy.WorkingWindow > 1000 || policy.FormationThreshold <= 0 ||
		policy.IdleFormationSeconds < 0 || (policy.PluginOutput != "working" && policy.PluginOutput != "none") ||
		(policy.PluginLongTerm != "explicit" && policy.PluginLongTerm != "extract") ||
		policy.ShortDecayDays < 0 || policy.ShortDecayDays > 365 || policy.LongDecayDays < 0 || policy.LongDecayDays > 3650 ||
		policy.ProtectionLine < 0 || policy.ProtectionLine > 1 || policy.DormantThreshold < 0 || policy.DormantThreshold >= 1 ||
		policy.DormantGraceDays < 0 || policy.DormantGraceDays > 365 {
		return ErrInvalidProposal
	}
	if policy.ScopeKey == "" {
		if policy.ChatAreaID == "" {
			policy.ScopeKey = "global"
		} else {
			policy.ScopeKey = "chat_area:" + policy.ChatAreaID
		}
	}
	return s.dao.SavePolicy(ctx, policy)
}

// ResolvePluginOutputPolicy 合并单次发送、插件 manifest、单插件覆盖和
// ChatArea policy。任一层声明 none 都会阻断；自动提取必须每一层都允许。
func (s *Service) ResolvePluginOutputPolicy(
	ctx context.Context,
	chatAreaID, ppid, requestedOutput string,
	requestedExtract bool,
) (observe bool, allowExtract bool, err error) {
	if chatAreaID == "" {
		return false, false, ErrInvalidScope
	}
	if requestedOutput == "none" {
		return false, false, nil
	}
	areaPolicy, err := s.dao.GetPolicy(ctx, chatAreaID)
	if err != nil {
		return false, false, err
	}
	if !areaPolicy.Enabled || areaPolicy.PluginOutput == "none" {
		return false, false, nil
	}
	allowExtract = requestedExtract && areaPolicy.PluginLongTerm == "extract"
	if ppid == "" {
		return true, allowExtract, nil
	}
	pluginPolicy, err := s.dao.GetPluginPolicy(ctx, ppid)
	if err != nil {
		return false, false, err
	}
	if pluginPolicy == nil {
		return true, allowExtract, nil
	}
	if pluginPolicy.Output == "none" {
		return false, false, nil
	}
	return true, allowExtract && pluginPolicy.LongTerm == "extract", nil
}

func (s *Service) ListPluginPolicies(ctx context.Context) ([]modules.PluginMemoryPolicy, error) {
	return s.dao.ListPluginPolicies(ctx)
}

func (s *Service) SavePluginPolicy(ctx context.Context, policy *modules.PluginMemoryPolicy) error {
	if policy == nil || strings.TrimSpace(policy.PluginPPID) == "" ||
		(policy.Output != "working" && policy.Output != "none") ||
		(policy.LongTerm != "explicit" && policy.LongTerm != "extract") {
		return ErrInvalidProposal
	}
	policy.PluginPPID = strings.TrimSpace(policy.PluginPPID)
	policy.ID = ""
	return s.dao.SavePluginPolicy(ctx, policy)
}

// RunGC advances explicit TTL expiry and the social-memory lifecycle. Dormant
// items retain their full auditable text in PostgreSQL but leave RAG and all
// model context until a user pins or explicitly restores them.
func (s *Service) RunGC(ctx context.Context, now time.Time) error {
	for {
		n, err := s.dao.ExpireItems(ctx, now, 500)
		if err != nil {
			return err
		}
		if n < 500 {
			break
		}
	}
	policies := make(map[string]modules.MemoryPolicy)
	var afterID string
	for {
		items, err := s.dao.ListDecayCandidates(ctx, afterID, 500)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			break
		}
		afterID = items[len(items)-1].ID
		for _, item := range items {
			policy, ok := policies[item.ChatAreaID]
			if !ok {
				policy, err = s.dao.GetPolicy(ctx, item.ChatAreaID)
				if err != nil {
					return err
				}
				policies[item.ChatAreaID] = policy
			}
			if item.Status == modules.StatusDormant {
				if item.GraceExpiresAt != nil && !item.GraceExpiresAt.After(now) {
					if err := s.dao.ExpireDormantMemory(ctx, item.ID, now); err != nil {
						return err
					}
				}
				continue
			}
			strength := modules.EffectiveStrength(item, now)
			if !modules.IsPinned(item) && strength <= policy.DormantThreshold {
				graceExpiresAt := now.Add(time.Duration(policy.DormantGraceDays) * 24 * time.Hour)
				if err := s.dao.MarkMemoryDormant(ctx, item.ID, strength, now, graceExpiresAt); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Service) ListUserMemory(ctx context.Context, chatAreaID string, userID int64, limit, offset int) ([]modules.MemoryItem, int64, error) {
	if chatAreaID == "" || userID == 0 {
		return nil, 0, ErrInvalidScope
	}
	items, total, err := s.dao.ListUserMemory(ctx, chatAreaID, userID, limit, offset)
	decorateEffectiveStrength(items, time.Now())
	return items, total, err
}

func (s *Service) SetMemoryPinned(ctx context.Context, actorUserID int64, isAdmin bool, id string, pinned bool) error {
	item, err := s.dao.GetMemoryByID(ctx, id)
	if err != nil {
		return err
	}
	if !isAdmin && (item.SubjectUserID == nil || *item.SubjectUserID != actorUserID) {
		return ErrPermission
	}
	return s.dao.SetMemoryPinned(ctx, id, pinned)
}

func (s *Service) CorrectUserMemory(ctx context.Context, actorUserID int64, isAdmin bool, id, content string) (*modules.MemoryItem, error) {
	item, err := s.dao.GetMemoryByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && (item.SubjectUserID == nil || *item.SubjectUserID != actorUserID) {
		return nil, ErrPermission
	}
	if item.Kind == modules.KindResponseStrategy {
		return nil, fmt.Errorf("%w: 请通过本会话的新反馈更新应答策略", ErrInvalidProposal)
	}
	content = strings.TrimSpace(content)
	if content == "" || utf8.RuneCountInString(content) > 500 || isSensitive(content) {
		return nil, ErrInvalidProposal
	}
	source := newSource(nil, "", "", content, time.Now())
	source.SourceType = "user_correction"
	return s.dao.CorrectMemory(ctx, id, content, source)
}

func (s *Service) RevokeChatRecordSources(ctx context.Context, recordID int64, actorUserID int64, reason string) (int64, error) {
	if recordID <= 0 {
		return 0, ErrInvalidProposal
	}
	return s.dao.RevokeChatRecordSources(ctx, recordID, actorUserID, strings.TrimSpace(reason))
}

func (s *Service) prepareMemoryItem(ctx context.Context, item *modules.MemoryItem) error {
	policy, err := s.dao.GetPolicy(ctx, item.ChatAreaID)
	if err != nil {
		return err
	}
	if item.Layer == "" {
		item.Layer = modules.DefaultLayerForKind(item.Kind)
	}
	if item.Layer != modules.LayerShort && item.Layer != modules.LayerLong {
		return ErrInvalidProposal
	}
	if item.Strength <= 0 || item.Strength > 1 {
		item.Strength = 1
	}
	if item.StrengthUpdatedAt.IsZero() {
		item.StrengthUpdatedAt = time.Now()
	}
	if item.DecayDays <= 0 {
		if item.Layer == modules.LayerShort {
			item.DecayDays = policy.ShortDecayDays
		} else {
			item.DecayDays = policy.LongDecayDays
		}
	}
	return nil
}

func decorateEffectiveStrength(items []modules.MemoryItem, now time.Time) {
	for i := range items {
		items[i].EffectiveStrength = modules.EffectiveStrength(items[i], now)
		items[i].EffectiveStatus = items[i].Status
		if (items[i].Status == modules.StatusActive || items[i].Status == modules.StatusDormant || items[i].Status == modules.StatusCandidate) &&
			items[i].ExpiresAt != nil && !items[i].ExpiresAt.After(now) {
			items[i].EffectiveStatus = modules.StatusExpired
		}
	}
}

func chatNamespace(chatAreaID string) string { return "chat_area:" + chatAreaID }

func newSource(recordID *int64, messageID, executionID, content string, at time.Time) modules.MemorySource {
	sum := sha256.Sum256([]byte(content))
	return modules.MemorySource{
		ChatRecordID: recordID, OneBotMessageID: messageID, PluginExecutionID: stringPtr(executionID),
		SourceType: "conversation", SourceTime: at, ContentHash: hex.EncodeToString(sum[:]),
	}
}

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func sourceFromWorkingMessage(message modules.WorkingMessage) modules.MemorySource {
	var recordID *int64
	if id := workingChatRecordID(message); id > 0 {
		recordID = &id
	}
	executionID := ""
	if message.Source == "plugin" {
		executionID = message.SourceRef
	}
	source := newSource(recordID, message.MessageID, executionID, message.Content, message.CreatedAt)
	if message.Source == "plugin" {
		source.PluginPPID, _ = message.Metadata["plugin_ppid"].(string)
	}
	if message.Source != "" {
		source.SourceType = message.Source
	}
	return source
}

// applyPluginOrigin 仅在来源唯一时投影到条目；多来源的完整归属留在 sources。
func applyPluginOrigin(item *modules.MemoryItem, sources []modules.MemorySource) {
	ppids, executions := make(map[string]bool), make(map[string]bool)
	for _, source := range sources {
		if source.PluginPPID != "" {
			ppids[source.PluginPPID] = true
		}
		if source.PluginExecutionID != nil {
			executions[*source.PluginExecutionID] = true
		}
	}
	if len(ppids) == 1 {
		for ppid := range ppids {
			item.PluginPPID = ppid
		}
	}
	if len(executions) == 1 {
		for id := range executions {
			item.PluginExecutionID = stringPtr(id)
		}
	}
}

func formationProposalSources(proposal modules.FormationProposal, messages []modules.WorkingMessage) []modules.MemorySource {
	if len(proposal.SourceRefs) == 0 {
		sources := make([]modules.MemorySource, 0, len(messages))
		for _, message := range messages {
			if !message.ResponseFeedback {
				sources = append(sources, sourceFromWorkingMessage(message))
			}
		}
		return sources
	}
	wanted := make(map[string]struct{}, len(proposal.SourceRefs))
	for _, ref := range proposal.SourceRefs {
		wanted[strings.TrimSpace(ref)] = struct{}{}
	}
	sources := make([]modules.MemorySource, 0, len(wanted))
	for i, message := range messages {
		if _, ok := wanted[fmt.Sprintf("m%d", i+1)]; ok && !message.ResponseFeedback {
			sources = append(sources, sourceFromWorkingMessage(message))
		}
	}
	return sources
}

func workingChatRecordID(message modules.WorkingMessage) int64 {
	if message.Metadata == nil {
		return 0
	}
	switch value := message.Metadata["chat_record_id"].(type) {
	case int:
		return int64(value)
	case int32:
		return int64(value)
	case int64:
		return value
	case float64:
		return int64(value)
	default:
		return 0
	}
}

func sanitizeWorkingContent(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "base64://") || len(s) > 8000 || isSensitive(s) {
		return ""
	}
	return s
}

func sanitizeFormationSummary(candidate, existing string) string {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" || isSensitive(candidate) {
		return strings.TrimSpace(existing)
	}
	runes := []rune(candidate)
	if len(runes) > 2000 {
		candidate = string(runes[:2000])
	}
	return candidate
}

var sensitivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(password|passwd|token|cookie|authorization|secret|api[_-]?key)\s*[:=]\s*\S+`),
	regexp.MustCompile(`(?i)base64://[A-Za-z0-9+/=]{32,}`),
	regexp.MustCompile(`(?i)(验证码|动态码|一次性密码|otp)[：:\s]*[0-9]{4,8}`),
	regexp.MustCompile(`(?:\d[ -]?){16,19}`),
	regexp.MustCompile(`(?i)https?://\S+(?:token|signature|expires|x-amz-)\S*`),
}

func isSensitive(s string) bool {
	if chatarea.SensitiveText(s) {
		return true
	}
	for _, re := range sensitivePatterns {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func validateFormationProposal(p modules.FormationProposal) error {
	if p.Action != "add" && p.Action != "update" && p.Action != "supersede" {
		return ErrInvalidProposal
	}
	if p.Kind == modules.KindResponseStrategy {
		return nil // 应答策略使用单独的有限值和来源检查。
	}
	if strings.HasPrefix(p.FactKey, responseStrategyPrefix) {
		return ErrInvalidProposal
	}
	if p.Kind != modules.KindFact && p.Kind != modules.KindProfile && p.Kind != modules.KindEpisode && p.Kind != modules.KindRelationship && p.Kind != modules.KindState && p.Kind != modules.KindGroupCulture {
		return ErrInvalidProposal
	}
	p.Content = strings.TrimSpace(p.Content)
	if p.Content == "" || utf8.RuneCountInString(p.Content) > 500 || isSensitive(p.Content) {
		return ErrInvalidProposal
	}
	if p.Confidence < 0 || p.Confidence > 1 || p.Importance < 0 || p.Importance > 1 {
		return ErrInvalidProposal
	}
	if p.Kind == modules.KindState && p.TTLSeconds <= 0 {
		return ErrInvalidProposal
	}
	if p.Layer != "" && p.Layer != modules.LayerShort && p.Layer != modules.LayerLong {
		return ErrInvalidProposal
	}
	return nil
}

func consumerKinds(consumer modules.Consumer, requested []modules.MemoryKind) []modules.MemoryKind {
	allowed := []modules.MemoryKind{modules.KindFact, modules.KindProfile, modules.KindEpisode, modules.KindRelationship, modules.KindState, modules.KindGroupCulture, modules.KindLegacySummary}
	switch consumer {
	case modules.ConsumerAgent:
		allowed = append(allowed, modules.KindResponseStrategy)
	case modules.ConsumerRelevance:
		allowed = []modules.MemoryKind{modules.KindFact, modules.KindProfile, modules.KindEpisode, modules.KindGroupCulture}
	case modules.ConsumerModeration:
		allowed = []modules.MemoryKind{modules.KindGroupCulture}
	}
	if len(requested) == 0 {
		return allowed
	}
	allowSet := make(map[modules.MemoryKind]struct{}, len(allowed))
	for _, kind := range allowed {
		allowSet[kind] = struct{}{}
	}
	filtered := make([]modules.MemoryKind, 0, len(requested))
	for _, kind := range requested {
		if _, ok := allowSet[kind]; ok {
			filtered = append(filtered, kind)
		}
	}
	return filtered
}

// recallSubjectUserIDs builds the only member-level subjects that a recall is
// allowed to see. Group-level memories (subject_user_id IS NULL) remain visible
// in the DAO; memories about other group members never enter the candidate set.
func recallSubjectUserIDs(req modules.RecallRequest) []int64 {
	seen := make(map[int64]struct{}, len(req.ParticipantUserIDs)+1)
	result := make([]int64, 0, len(req.ParticipantUserIDs)+1)
	add := func(userID int64) {
		if userID == 0 {
			return
		}
		if _, exists := seen[userID]; exists {
			return
		}
		seen[userID] = struct{}{}
		result = append(result, userID)
	}
	add(req.CurrentUserID)
	for _, userID := range req.ParticipantUserIDs {
		add(userID)
	}
	return result
}

func consumerAllowsItem(consumer modules.Consumer, item modules.MemoryItem) bool {
	if only, _ := item.Metadata["agent_only"].(bool); only && consumer != modules.ConsumerAgent {
		return false
	}
	if item.Kind == modules.KindRelationship && consumer != modules.ConsumerAgent {
		return false
	}
	if (consumer == modules.ConsumerModeration || consumer == modules.ConsumerRelevance) && item.PluginPPID != "" {
		return false
	}
	if consumer == modules.ConsumerRelevance && item.Kind == modules.KindState {
		return false
	}
	return true
}

func consumerAllowsWorking(consumer modules.Consumer, message modules.WorkingMessage) bool {
	if managed, _ := message.Metadata["management_event"].(bool); managed && consumer != modules.ConsumerAgent {
		return false
	}
	if message.ResponseFeedback {
		return false
	}
	if consumer == modules.ConsumerModeration && message.Source == "plugin" {
		return true // 仅作为用户已经看见的普通聊天上下文，不授予规则优先级。
	}
	return true
}

func normalizeQuery(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func queryTerms(s string) []string {
	s = normalizeQuery(s)
	if s == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || strings.ContainsRune("，。！？、,.!?;；:：()（）[]【】", r)
	})
	seen := make(map[string]bool)
	out := make([]string, 0, len(parts)+1)
	for _, p := range append([]string{s}, parts...) {
		p = strings.TrimSpace(p)
		if utf8.RuneCountInString(p) < 2 || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func estimateTokens(s string) int {
	n := utf8.RuneCountInString(s)
	if n == 0 {
		return 0
	}
	return n/2 + 1
}

func addEntryWithinBudget(bundle *modules.RecallBundle, target *[]modules.RecallEntry, entry modules.RecallEntry, budget int) bool {
	tokens := estimateTokens(entry.Content)
	if bundle.Tokens+tokens > budget {
		return false
	}
	*target = append(*target, entry)
	bundle.Tokens += tokens
	return true
}
