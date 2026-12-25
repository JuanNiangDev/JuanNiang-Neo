// Package dao 只负责 Memory V2 的 Postgres 持久化与事务边界。
package dao

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"JuanNiang-Neo/internal/memory/modules"
)

type Dao struct {
	db *gorm.DB
}

func NewDao(db *gorm.DB) *Dao { return &Dao{db: db} }

func (d *Dao) WithTx(tx *gorm.DB) *Dao { return &Dao{db: tx} }

// Setup 幂等创建 Memory V2 表及 PostgreSQL 专用索引。
func (d *Dao) Setup(ctx context.Context) error {
	if d == nil || d.db == nil {
		return errors.New("memory dao: db is nil")
	}
	if err := d.db.WithContext(ctx).AutoMigrate(
		&modules.MemoryItem{},
		&modules.MemorySource{},
		&modules.MemoryWorkingState{},
		&modules.MemoryFormationJob{},
		&modules.MemoryIndexOutbox{},
		&modules.AgentPersonaItem{},
		&modules.MemoryMigrationRecord{},
		&modules.MemoryMigrationRun{},
		&modules.MemoryPolicy{},
		&modules.PluginMemoryPolicy{},
		&modules.PluginExecution{},
	); err != nil {
		return fmt.Errorf("memory setup -> migrate: %w", err)
	}
	if err := d.db.WithContext(ctx).Exec(
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_pending_area ON memory_formation_jobs (chat_area_id) WHERE status = 'pending'",
	).Error; err != nil {
		return fmt.Errorf("memory setup -> pending job index: %w", err)
	}
	if d.db.Dialector.Name() != "postgres" {
		return nil
	}
	statements := []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_active_fact_by_plugin ON memory_items " +
			"(scope, chat_area_id, COALESCE(subject_user_id, 0), COALESCE(plugin_ppid, ''), fact_key) " +
			"WHERE status = 'active' AND fact_key <> '' AND deleted_at IS NULL",
		// 先建新约束再移除旧约束，升级期间始终有活跃事实唯一性保护。
		"DROP INDEX IF EXISTS idx_memory_active_fact",
		"CREATE INDEX IF NOT EXISTS idx_memory_items_content_trgm ON memory_items USING GIN (content gin_trgm_ops)",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_idempotency_nonempty ON memory_items (idempotency_key) " +
			"WHERE idempotency_key <> '' AND deleted_at IS NULL",
	}
	for _, sql := range statements {
		if err := d.db.WithContext(ctx).Exec(sql).Error; err != nil {
			return fmt.Errorf("memory setup -> index: %w", err)
		}
	}
	return nil
}

func (d *Dao) GetPolicy(ctx context.Context, chatAreaID string) (modules.MemoryPolicy, error) {
	var policy modules.MemoryPolicy
	if chatAreaID != "" {
		err := d.db.WithContext(ctx).Where("scope_key = ?", "chat_area:"+chatAreaID).First(&policy).Error
		if err == nil {
			modules.NormalizePolicy(&policy)
			return policy, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return policy, err
		}
	}
	err := d.db.WithContext(ctx).Where("scope_key = ?", "global").First(&policy).Error
	if err == nil {
		modules.NormalizePolicy(&policy)
		return policy, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return policy, err
	}
	policy = modules.MemoryPolicy{
		ID:                   uuid.NewString(),
		ScopeKey:             "global",
		WorkingTTLSeconds:    int64((7 * 24 * time.Hour).Seconds()),
		WorkingWindow:        100,
		FormationThreshold:   20,
		IdleFormationSeconds: 120,
		PluginOutput:         "working",
		PluginLongTerm:       "explicit",
		ShortDecayDays:       modules.DefaultShortDecayDays,
		LongDecayDays:        modules.DefaultLongDecayDays,
		ProtectionLine:       modules.DefaultProtectionLine,
		DormantThreshold:     modules.DefaultDormantThreshold,
		DormantGraceDays:     modules.DefaultDormantGraceDays,
		Enabled:              true,
	}
	if err := d.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&policy).Error; err != nil {
		return policy, err
	}
	if err := d.db.WithContext(ctx).Where("scope_key = ?", "global").First(&policy).Error; err != nil {
		return policy, err
	}
	modules.NormalizePolicy(&policy)
	return policy, nil
}

func (d *Dao) SavePolicy(ctx context.Context, policy *modules.MemoryPolicy) error {
	modules.NormalizePolicy(policy)
	if policy.ID == "" {
		policy.ID = uuid.NewString()
	}
	// GORM Create 会用模型默认值覆盖显式 false 和 0。事务内恢复策略零值，
	// 避免启用状态或调度时机在保存后与请求不一致。
	stored := *policy
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "scope_key"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"chat_area_id", "working_ttl_seconds", "working_window", "formation_threshold", "idle_formation_seconds",
				"plugin_output", "plugin_long_term", "short_decay_days", "long_decay_days", "protection_line",
				"dormant_threshold", "dormant_grace_days", "enabled", "updated_at",
			}),
		}).Create(&stored).Error; err != nil {
			return err
		}
		if stored.Enabled != policy.Enabled || stored.IdleFormationSeconds != policy.IdleFormationSeconds {
			return tx.Model(&modules.MemoryPolicy{}).Where("scope_key = ?", policy.ScopeKey).
				UpdateColumns(map[string]any{"enabled": policy.Enabled, "idle_formation_seconds": policy.IdleFormationSeconds}).Error
		}
		return nil
	})
	if err == nil {
		policy.CreatedAt, policy.UpdatedAt = stored.CreatedAt, stored.UpdatedAt
	}
	return err
}

func (d *Dao) GetPluginPolicy(ctx context.Context, ppid string) (*modules.PluginMemoryPolicy, error) {
	var policy modules.PluginMemoryPolicy
	err := d.db.WithContext(ctx).Where("plugin_ppid = ?", ppid).First(&policy).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &policy, err
}

func (d *Dao) ListPluginPolicies(ctx context.Context) ([]modules.PluginMemoryPolicy, error) {
	var policies []modules.PluginMemoryPolicy
	err := d.db.WithContext(ctx).Order("plugin_ppid ASC").Find(&policies).Error
	return policies, err
}

func (d *Dao) SavePluginPolicy(ctx context.Context, policy *modules.PluginMemoryPolicy) error {
	if policy.ID == "" {
		policy.ID = uuid.NewString()
	}
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "plugin_ppid"}},
		DoUpdates: clause.AssignmentColumns([]string{"output", "long_term", "updated_at"}),
	}).Create(policy).Error
}

func (d *Dao) SaveWorkingState(ctx context.Context, state *modules.MemoryWorkingState) error {
	if state.ID == "" {
		state.ID = uuid.NewString()
	}
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_area_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"summary", "covered_chat_record_id", "covered_observations", "message_count", "updated_at"}),
	}).Create(state).Error
}

func (d *Dao) GetWorkingState(ctx context.Context, chatAreaID string) (*modules.MemoryWorkingState, error) {
	var state modules.MemoryWorkingState
	err := d.db.WithContext(ctx).Where("chat_area_id = ?", chatAreaID).First(&state).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &state, err
}

// EnqueueFormation 合并同一 ChatArea 尚未执行的形成任务。运行中的任务不
// 吞掉新请求：它执行期间到达的消息会合并到一个后继 pending 任务。
func (d *Dao) EnqueueFormation(ctx context.Context, chatAreaID string, availableAt time.Time) error {
	id := uuid.NewString()
	job := modules.MemoryFormationJob{
		ID: id, ChatAreaID: chatAreaID, Status: modules.JobPending,
		IdempotencyKey: chatAreaID + ":" + id, AvailableAt: availableAt,
	}
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "chat_area_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "status = 'pending'"}}},
		DoUpdates:   clause.AssignmentColumns([]string{"available_at", "updated_at"}),
		Where:       clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "excluded.available_at < memory_formation_jobs.available_at"}}},
	}).Create(&job).Error
}

func (d *Dao) ClaimFormation(ctx context.Context, lease time.Duration) (*modules.MemoryFormationJob, error) {
	var claimed *modules.MemoryFormationJob
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		// 若同一区域已有后继 pending，过期 running 已被后继任务取代，直接
		// 标记失败，避免恢复为 pending 时撞上每区域 pending 唯一约束。
		if err := tx.Model(&modules.MemoryFormationJob{}).
			Where("status = ? AND lease_until < ? AND EXISTS (SELECT 1 FROM memory_formation_jobs successor WHERE successor.chat_area_id = memory_formation_jobs.chat_area_id AND successor.status = ?)", modules.JobRunning, now, modules.JobPending).
			Updates(map[string]any{"status": modules.JobFailed, "lease_until": nil, "last_error": "lease expired; superseded by pending job"}).Error; err != nil {
			return err
		}
		if err := tx.Model(&modules.MemoryFormationJob{}).
			Where("status = ? AND lease_until < ?", modules.JobRunning, now).
			Updates(map[string]any{"status": modules.JobPending, "lease_until": nil, "available_at": now}).Error; err != nil {
			return err
		}
		q := tx.Where("status = ? AND available_at <= ?", modules.JobPending, now).
			Where("NOT EXISTS (SELECT 1 FROM memory_formation_jobs active WHERE active.chat_area_id = memory_formation_jobs.chat_area_id AND active.status = ?)", modules.JobRunning).
			Order("available_at ASC")
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		var job modules.MemoryFormationJob
		if err := q.First(&job).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		until := now.Add(lease)
		if err := tx.Model(&job).Updates(map[string]any{
			"status": modules.JobRunning, "lease_until": until, "attempts": job.Attempts + 1,
		}).Error; err != nil {
			return err
		}
		job.Status = modules.JobRunning
		job.LeaseUntil = &until
		job.Attempts++
		claimed = &job
		return nil
	})
	return claimed, err
}

func (d *Dao) FinishFormation(ctx context.Context, id string, runErr error) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job modules.MemoryFormationJob
		if err := tx.Where("id = ?", id).First(&job).Error; err != nil {
			return err
		}
		updates := map[string]any{"lease_until": nil, "updated_at": time.Now()}
		if runErr == nil {
			updates["status"] = modules.JobDone
			updates["last_error"] = ""
		} else {
			var successors int64
			if err := tx.Model(&modules.MemoryFormationJob{}).
				Where("chat_area_id = ? AND status = ? AND id <> ?", job.ChatAreaID, modules.JobPending, job.ID).
				Count(&successors).Error; err != nil {
				return err
			}
			// 后继 pending 会重新读取完整未覆盖窗口；保留它即可。没有后继时
			// 才重试当前任务，避免撞上每区域 pending 唯一约束。
			if successors > 0 {
				updates["status"] = modules.JobFailed
			} else {
				updates["status"] = modules.JobPending
				updates["available_at"] = time.Now().Add(time.Minute)
			}
			updates["last_error"] = runErr.Error()
		}
		return tx.Model(&job).Updates(updates).Error
	})
}

func (d *Dao) SavePluginExecution(ctx context.Context, execution *modules.PluginExecution) error {
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"status", "finished_at", "updated_at", "trigger_chat_area_id", "trigger_user_id", "trigger_message_id", "parent_execution_id",
		}),
	}).Create(execution).Error
}

// UpsertMemory 原子处理同一 scope/subject/plugin/fact_key 的版本替换，并写入索引 outbox。
func (d *Dao) UpsertMemory(ctx context.Context, item *modules.MemoryItem, source *modules.MemorySource, namespace string) error {
	var sources []modules.MemorySource
	if source != nil {
		sources = append(sources, *source)
	}
	return d.UpsertMemorySources(ctx, item, sources, namespace)
}

// UpsertMemorySources 与 UpsertMemory 相同，但可把同一形成批次的多条证据
// 一并关联到原子记忆。来源 ID 按记忆和外部来源确定性生成，重试不会重复。
func (d *Dao) UpsertMemorySources(ctx context.Context, item *modules.MemoryItem, sources []modules.MemorySource, namespace string) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		normalizeMemoryItem(item, now)
		if formed, _ := item.Metadata["formation"].(bool); formed && item.PluginPPID == "" {
			item.FactKey = modules.CanonicalFactKey(item.FactKey)
			if tx.Dialector.Name() == "postgres" {
				if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "formation:"+item.ChatAreaID).Error; err != nil {
					return err
				}
			}
		}
		if item.IdempotencyKey != "" {
			var existing modules.MemoryItem
			err := tx.Where("idempotency_key = ?", item.IdempotencyKey).First(&existing).Error
			if err == nil {
				if existing.Content == item.Content && (existing.Status == modules.StatusActive || existing.Status == modules.StatusDormant) {
					item.ID = existing.ID
					created, createErr := createMemorySources(tx, item.ID, sources)
					if createErr != nil {
						return createErr
					}
					if created > 0 {
						return reinforceMemory(tx, item.ID, item, namespace, now)
					}
					return nil
				}
				// A stable dedupe key identifies the logical fact, not an immutable
				// value. Move the key to the new active version when content changes.
				if err := tx.Model(&existing).Update("idempotency_key", "").Error; err != nil {
					return err
				}
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if item.ID == "" {
			item.ID = uuid.NewString()
		}
		if item.Status == "" {
			item.Status = modules.StatusActive
		}
		if item.Version <= 0 {
			item.Version = 1
		}

		if item.FactKey != "" {
			keys := []string{item.FactKey}
			if formed, _ := item.Metadata["formation"].(bool); formed && item.PluginPPID == "" {
				item.FactKey = modules.CanonicalFactKey(item.FactKey)
				keys = modules.FactKeyAliases(item.FactKey)
			}
			q := tx.Where("scope = ? AND chat_area_id = ? AND fact_key IN ? AND status IN ?",
				item.Scope, item.ChatAreaID, keys, []modules.MemoryStatus{modules.StatusActive, modules.StatusDormant})
			q = q.Where("COALESCE(plugin_ppid, '') = ?", item.PluginPPID)
			if item.SubjectUserID == nil {
				q = q.Where("subject_user_id IS NULL")
			} else {
				q = q.Where("subject_user_id = ?", *item.SubjectUserID)
			}
			var previous []modules.MemoryItem
			if err := q.Order("version DESC, created_at DESC, id ASC").Find(&previous).Error; err != nil {
				return err
			}
			if len(previous) > 0 {
				old := previous[0]
				if len(previous) == 1 && old.Content == item.Content {
					if old.FactKey != item.FactKey {
						if err := tx.Model(&old).Update("fact_key", item.FactKey).Error; err != nil {
							return err
						}
					}
					item.ID = old.ID
					created, createErr := createMemorySources(tx, item.ID, sources)
					if createErr != nil {
						return createErr
					}
					if created > 0 {
						return reinforceMemory(tx, item.ID, item, namespace, now)
					}
					return tx.Model(&old).Updates(map[string]any{
						"confidence": item.Confidence, "importance": item.Importance, "expires_at": item.ExpiresAt, "updated_at": now,
					}).Error
				}
				ids := make([]string, 0, len(previous))
				for _, row := range previous {
					ids = append(ids, row.ID)
				}
				if err := tx.Model(&modules.MemoryItem{}).Where("id IN ?", ids).Update("status", modules.StatusSuperseded).Error; err != nil {
					return err
				}
				if err := enqueueDeletes(tx, ids); err != nil {
					return err
				}
				item.SupersedesID = stringPtr(old.ID)
				item.Version = old.Version + 1
			}
		}
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		if _, err := createMemorySources(tx, item.ID, sources); err != nil {
			return err
		}
		outbox := modules.MemoryIndexOutbox{
			ID: uuid.NewString(), MemoryItemID: item.ID, Operation: modules.OutboxUpsert,
			Namespace: namespace, Content: item.Content, Status: modules.JobPending, AvailableAt: time.Now(),
		}
		return tx.Create(&outbox).Error
	})
}

func normalizeMemoryItem(item *modules.MemoryItem, now time.Time) {
	if item.Layer == "" {
		item.Layer = modules.DefaultLayerForKind(item.Kind)
	}
	if item.Strength <= 0 || item.Strength > 1 {
		item.Strength = 1
	}
	if item.StrengthUpdatedAt.IsZero() {
		item.StrengthUpdatedAt = now
	}
	if item.DecayDays <= 0 {
		item.DecayDays = modules.DefaultDecayDays(item.Layer)
	}
}

func reinforceMemory(tx *gorm.DB, id string, item *modules.MemoryItem, namespace string, now time.Time) error {
	if err := tx.Model(&modules.MemoryItem{}).Where("id = ?", id).Updates(map[string]any{
		"confidence": item.Confidence, "importance": item.Importance, "expires_at": item.ExpiresAt,
		"strength": 1.0, "strength_updated_at": now,
		"reinforcement_count": gorm.Expr("reinforcement_count + 1"), "status": modules.StatusActive,
		"dormant_at": nil, "grace_expires_at": nil, "updated_at": now,
	}).Error; err != nil {
		return err
	}
	outbox := modules.MemoryIndexOutbox{
		ID: uuid.NewString(), MemoryItemID: id, Operation: modules.OutboxUpsert,
		Namespace: namespace, Content: item.Content, Status: modules.JobPending, AvailableAt: now,
	}
	return tx.Create(&outbox).Error
}

func createMemorySources(tx *gorm.DB, memoryItemID string, sources []modules.MemorySource) (int64, error) {
	var created int64
	for i := range sources {
		source := &sources[i]
		source.MemoryItemID = memoryItemID
		if source.ID == "" {
			recordID := ""
			if source.ChatRecordID != nil {
				recordID = fmt.Sprint(*source.ChatRecordID)
			}
			key := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s", memoryItemID, recordID, source.OneBotMessageID, stringValue(source.PluginExecutionID), source.ContentHash)
			source.ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(source)
		if result.Error != nil {
			return created, result.Error
		}
		created += result.RowsAffected
	}
	return created, nil
}

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (d *Dao) SearchMemory(ctx context.Context, chatAreaID, query string, subjectUserIDs []int64, kinds []modules.MemoryKind, limit int) ([]modules.MemoryItem, error) {
	if limit <= 0 {
		limit = 20
	}
	now := time.Now()
	q := d.db.WithContext(ctx).Model(&modules.MemoryItem{}).
		Where("scope = ? AND chat_area_id = ? AND status = ?", modules.ScopeChatArea, chatAreaID, modules.StatusActive).
		Where("expires_at IS NULL OR expires_at > ?", now)
	q = scopeMemorySubjects(q, subjectUserIDs)
	if len(kinds) > 0 {
		q = q.Where("kind IN ?", kinds)
	}
	if query != "" {
		like := "%" + query + "%"
		q = q.Where("content LIKE ? OR fact_key LIKE ?", like, like)
	}
	var items []modules.MemoryItem
	err := q.Order("importance DESC, updated_at DESC").Limit(limit).Find(&items).Error
	return items, err
}

func (d *Dao) RecentMemory(ctx context.Context, chatAreaID string, subjectUserIDs []int64, kinds []modules.MemoryKind, limit int) ([]modules.MemoryItem, error) {
	if limit <= 0 {
		limit = 20
	}
	q := d.db.WithContext(ctx).Where(
		"scope = ? AND chat_area_id = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?)",
		modules.ScopeChatArea, chatAreaID, modules.StatusActive, time.Now(),
	)
	q = scopeMemorySubjects(q, subjectUserIDs)
	if len(kinds) > 0 {
		q = q.Where("kind IN ?", kinds)
	}
	var items []modules.MemoryItem
	err := q.Order("importance DESC, updated_at DESC").Limit(limit).Find(&items).Error
	return items, err
}

func (d *Dao) GetMemoryByIDs(ctx context.Context, chatAreaID string, subjectUserIDs []int64, ids []string) ([]modules.MemoryItem, error) {
	if chatAreaID == "" || len(ids) == 0 {
		return nil, nil
	}
	var items []modules.MemoryItem
	q := d.db.WithContext(ctx).
		Where("id IN ? AND scope = ? AND chat_area_id = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?)",
			ids, modules.ScopeChatArea, chatAreaID, modules.StatusActive, time.Now())
	q = scopeMemorySubjects(q, subjectUserIDs)
	err := q.Find(&items).Error
	return items, err
}

func scopeMemorySubjects(q *gorm.DB, subjectUserIDs []int64) *gorm.DB {
	if len(subjectUserIDs) == 0 {
		return q.Where("subject_user_id IS NULL")
	}
	return q.Where("subject_user_id IS NULL OR subject_user_id IN ?", subjectUserIDs)
}

func (d *Dao) TouchMemory(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return d.db.WithContext(ctx).Model(&modules.MemoryItem{}).Where("id IN ?", ids).Update("last_recalled_at", time.Now()).Error
}

func (d *Dao) ListPersona(ctx context.Context) ([]modules.AgentPersonaItem, error) {
	var items []modules.AgentPersonaItem
	err := d.db.WithContext(ctx).Where("status = ? AND layer IN ?", modules.StatusActive, []string{"learned_style", "autobiographical"}).Order("layer ASC, created_at ASC").Find(&items).Error
	return items, err
}

func (d *Dao) ListAllPersona(ctx context.Context) ([]modules.AgentPersonaItem, error) {
	var items []modules.AgentPersonaItem
	err := d.db.WithContext(ctx).Where("layer IN ?", []string{"learned_style", "autobiographical"}).Order("layer ASC, created_at ASC").Find(&items).Error
	return items, err
}

func (d *Dao) SavePersona(ctx context.Context, item *modules.AgentPersonaItem) error {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	return d.db.WithContext(ctx).Save(item).Error
}

func (d *Dao) ClaimOutbox(ctx context.Context, limit int, lease time.Duration) ([]modules.MemoryIndexOutbox, error) {
	if limit <= 0 {
		limit = 50
	}
	var claimed []modules.MemoryIndexOutbox
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if err := tx.Model(&modules.MemoryIndexOutbox{}).
			Where("status = ? AND lease_until < ?", modules.JobRunning, now).
			Updates(map[string]any{"status": modules.JobPending, "lease_until": nil, "available_at": now}).Error; err != nil {
			return err
		}
		q := tx.Where("status = ? AND available_at <= ?", modules.JobPending, now).
			Order("available_at ASC").Limit(limit)
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		if err := q.Find(&claimed).Error; err != nil {
			return err
		}
		if len(claimed) == 0 {
			return nil
		}
		ids := make([]string, len(claimed))
		until := now.Add(lease)
		for i := range claimed {
			ids[i] = claimed[i].ID
			claimed[i].Status = modules.JobRunning
			claimed[i].LeaseUntil = &until
			claimed[i].Attempts++
		}
		return tx.Model(&modules.MemoryIndexOutbox{}).Where("id IN ?", ids).Updates(map[string]any{
			"status": modules.JobRunning, "lease_until": until, "attempts": gorm.Expr("attempts + 1"),
		}).Error
	})
	return claimed, err
}

func (d *Dao) FinishOutbox(ctx context.Context, id string, runErr error) error {
	updates := map[string]any{"lease_until": nil, "updated_at": time.Now()}
	if runErr == nil {
		updates["status"] = modules.JobDone
		updates["last_error"] = ""
	} else {
		updates["status"] = modules.JobPending
		updates["last_error"] = runErr.Error()
		updates["available_at"] = time.Now().Add(time.Minute)
	}
	return d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("id = ?", id).Updates(updates).Error
}

// ResolveIndexState makes PostgreSQL authoritative at execution time. An
// outbox row may be retried after a later supersede/pin operation; replaying
// its historical operation verbatim could resurrect stale vectors or delete a
// restored memory. Resolving current state makes either order converge.
func (d *Dao) ResolveIndexState(ctx context.Context, memoryItemID string) (modules.OutboxOperation, string, error) {
	var item modules.MemoryItem
	err := d.db.WithContext(ctx).Unscoped().First(&item, "id = ?", memoryItemID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return modules.OutboxDelete, "", nil
	}
	if err != nil {
		return "", "", err
	}
	if item.DeletedAt.Valid || item.Status != modules.StatusActive || (item.ExpiresAt != nil && !item.ExpiresAt.After(time.Now())) {
		return modules.OutboxDelete, "", nil
	}
	return modules.OutboxUpsert, item.Content, nil
}

func (d *Dao) ExpireItems(ctx context.Context, now time.Time, limit int) (int64, error) {
	if limit <= 0 {
		limit = 500
	}
	var ids []string
	if err := d.db.WithContext(ctx).Model(&modules.MemoryItem{}).
		Where("status IN ? AND expires_at IS NOT NULL AND expires_at <= ?", []modules.MemoryStatus{modules.StatusActive, modules.StatusDormant}, now).
		Limit(limit).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var affected int64
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&modules.MemoryItem{}).Where("id IN ?", ids).Update("status", modules.StatusExpired)
		if r.Error != nil {
			return r.Error
		}
		affected = r.RowsAffected
		return enqueueDeletes(tx, ids)
	})
	return affected, err
}

func (d *Dao) DisableMemory(ctx context.Context, id string) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&modules.MemoryItem{}).Where("id = ?", id).Update("status", modules.StatusDisabled).Error; err != nil {
			return err
		}
		return enqueueDeletes(tx, []string{id})
	})
}

func enqueueDeletes(tx *gorm.DB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var items []modules.MemoryItem
	if err := tx.Unscoped().Where("id IN ?", ids).Find(&items).Error; err != nil {
		return err
	}
	for _, item := range items {
		namespace := "agent:global"
		if item.Scope == modules.ScopeChatArea {
			namespace = "chat_area:" + item.ChatAreaID
		}
		outbox := modules.MemoryIndexOutbox{
			ID: uuid.NewString(), MemoryItemID: item.ID, Operation: modules.OutboxDelete,
			Namespace: namespace, Status: modules.JobPending, AvailableAt: time.Now(),
		}
		if err := tx.Create(&outbox).Error; err != nil {
			return err
		}
	}
	return nil
}

func (d *Dao) ListMemory(ctx context.Context, chatAreaID, ppid, executionID, kind, status string, limit, offset int) ([]modules.MemoryItem, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := d.db.WithContext(ctx).Model(&modules.MemoryItem{})
	if chatAreaID != "" {
		q = q.Where("scope = ? AND chat_area_id = ?", modules.ScopeChatArea, chatAreaID)
	}
	if ppid != "" {
		q = q.Where(`(plugin_ppid = ? OR EXISTS (
			SELECT 1 FROM memory_sources ms WHERE ms.memory_item_id = memory_items.id
			AND (ms.plugin_ppid = ? OR ms.plugin_execution_id IN
			(SELECT id FROM plugin_executions WHERE plugin_ppid = ?))))`, ppid, ppid, ppid)
	}
	if executionID != "" {
		q = q.Where(`(plugin_execution_id = ? OR EXISTS (
			SELECT 1 FROM memory_sources ms WHERE ms.memory_item_id = memory_items.id
			AND ms.plugin_execution_id = ?))`, executionID, executionID)
	}
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if status != "" {
		// 展示状态按请求时刻计算，分页总数与结果一致，不等待 GC 改写底表。
		q = q.Where("CASE WHEN status IN ('active','dormant','candidate') AND expires_at IS NOT NULL AND expires_at <= ? THEN 'expired' ELSE status END = ?", time.Now(), status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []modules.MemoryItem
	err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

func (d *Dao) ListSources(ctx context.Context, memoryItemID string) ([]modules.MemorySource, error) {
	var sources []modules.MemorySource
	err := d.db.WithContext(ctx).Where("memory_item_id = ?", memoryItemID).Order("source_time ASC").Find(&sources).Error
	return sources, err
}

func (d *Dao) ForgetChatArea(ctx context.Context, chatAreaID string) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		policy, err := d.WithTx(tx).GetPolicy(ctx, chatAreaID)
		if err != nil {
			return err
		}
		if policy.ChatAreaID != chatAreaID {
			policy.ID = uuid.NewString()
			policy.ScopeKey = "chat_area:" + chatAreaID
			policy.ChatAreaID = chatAreaID
			if err := d.WithTx(tx).SavePolicy(ctx, &policy); err != nil {
				return err
			}
		}
		if err := tx.Model(&modules.MemoryPolicy{}).Where("scope_key = ?", "chat_area:"+chatAreaID).Update("working_reset_at", time.Now()).Error; err != nil {
			return err
		}

		var ids []string
		if err := tx.Model(&modules.MemoryItem{}).Where("scope = ? AND chat_area_id = ?", modules.ScopeChatArea, chatAreaID).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if err := tx.Model(&modules.MemoryItem{}).Where("id IN ?", ids).Update("status", modules.StatusDisabled).Error; err != nil {
			return err
		}
		if err := tx.Where("chat_area_id = ?", chatAreaID).Delete(&modules.MemoryWorkingState{}).Error; err != nil {
			return err
		}
		return enqueueDeletes(tx, ids)
	})
}

func (d *Dao) QueueNamespaceRebuild(ctx context.Context, chatAreaID string) error {
	var items []modules.MemoryItem
	if err := d.db.WithContext(ctx).Where("scope = ? AND chat_area_id = ? AND status = ?", modules.ScopeChatArea, chatAreaID, modules.StatusActive).Find(&items).Error; err != nil {
		return err
	}
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range items {
			outbox := modules.MemoryIndexOutbox{
				ID: uuid.NewString(), MemoryItemID: item.ID, Operation: modules.OutboxUpsert,
				Namespace: "chat_area:" + chatAreaID, Content: item.Content,
				Status: modules.JobPending, AvailableAt: time.Now(),
			}
			if err := tx.Create(&outbox).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *Dao) ListOutbox(ctx context.Context, status string, limit int) ([]modules.MemoryIndexOutbox, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var out []modules.MemoryIndexOutbox
	err := q.Order("created_at DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (d *Dao) RetryOutbox(ctx context.Context, id string) error {
	result := d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).
		Where("id = ? AND status <> ?", id, modules.JobRunning).
		Updates(map[string]any{
			"status": modules.JobPending, "available_at": time.Now(), "lease_until": nil,
			"last_error": "", "updated_at": time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (d *Dao) ListPluginExecutions(
	ctx context.Context,
	chatAreaID, ppid, status string,
	limit, offset int,
) ([]modules.PluginExecution, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := d.db.WithContext(ctx).Model(&modules.PluginExecution{})
	if chatAreaID != "" {
		q = q.Where("trigger_chat_area_id = ?", chatAreaID)
	}
	if ppid != "" {
		q = q.Where("plugin_ppid = ?", ppid)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var executions []modules.PluginExecution
	err := q.Order("started_at DESC").Limit(limit).Offset(offset).Find(&executions).Error
	return executions, total, err
}

func (d *Dao) ListPluginMemory(ctx context.Context, ppid, executionID string, limit int) ([]modules.MemoryItem, error) {
	if limit <= 0 {
		limit = 100
	}
	q := d.db.WithContext(ctx).Model(&modules.MemoryItem{})
	if ppid != "" {
		q = q.Where("plugin_ppid = ?", ppid)
	}
	if executionID != "" {
		q = q.Where("plugin_execution_id = ?", executionID)
	}
	var items []modules.MemoryItem
	err := q.Order("created_at DESC").Limit(limit).Find(&items).Error
	return items, err
}
