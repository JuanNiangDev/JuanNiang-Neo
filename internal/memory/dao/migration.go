package dao

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"JuanNiang-Neo/internal/memory/modules"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type legacyMemoryItem struct {
	ID         string
	ChatAreaID string
	Content    string
	CreatedAt  time.Time
}

func (legacyMemoryItem) TableName() string { return "long_term_memory_items" }

type legacySkillMemory struct {
	ID        string
	Content   string
	UpdatedAt time.Time
}

func (legacySkillMemory) TableName() string { return "skill_memories" }

// MigrateLegacy 幂等导入 V1 数据。旧表保持只读：长期内容成为当前 ChatArea 的
// legacy_summary，旧全局 skill memory 只成为未激活 learned-style 候选。
func (d *Dao) MigrateLegacy(ctx context.Context) error {
	if d.db.Migrator().HasTable(&legacyMemoryItem{}) {
		var rows []legacyMemoryItem
		if err := d.db.WithContext(ctx).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if row.ChatAreaID == "" || row.Content == "" {
				continue
			}
			item := modules.MemoryItem{
				Scope: modules.ScopeChatArea, ChatAreaID: row.ChatAreaID,
				Kind: modules.KindLegacySummary, Content: row.Content,
				Status: modules.StatusActive, Confidence: 0.6, Importance: 0.4,
				IdempotencyKey: "legacy-memory:" + row.ID,
			}
			sum := sha256.Sum256([]byte(row.Content))
			sourceAt := row.CreatedAt
			if sourceAt.IsZero() {
				sourceAt = time.Now()
			}
			source := modules.MemorySource{SourceTime: sourceAt, ContentHash: hex.EncodeToString(sum[:])}
			if err := d.UpsertMemory(ctx, &item, &source, "chat_area:"+row.ChatAreaID); err != nil {
				return err
			}
		}
	}
	if d.db.Migrator().HasTable(&legacySkillMemory{}) {
		var legacy legacySkillMemory
		err := d.db.WithContext(ctx).Where("id = ?", "global").First(&legacy).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && legacy.Content != "" {
			var count int64
			if err := d.db.WithContext(ctx).Model(&modules.AgentPersonaItem{}).Where("source = ?", "legacy:skill_memories/global").Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				candidate := modules.AgentPersonaItem{
					ID: uuid.NewString(), Layer: "learned_style", Content: legacy.Content,
					Status: modules.StatusCandidate, Confidence: 0.3, Source: "legacy:skill_memories/global",
				}
				if err := d.db.WithContext(ctx).Create(&candidate).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (d *Dao) GetMigrationStatus(ctx context.Context) (modules.MigrationStatus, error) {
	status := modules.MigrationStatus{
		LegacyLongTermTable: d.db.Migrator().HasTable(&legacyMemoryItem{}),
		LegacySkillTable:    d.db.Migrator().HasTable(&legacySkillMemory{}),
	}
	counts := []struct {
		query *gorm.DB
		dest  *int64
	}{
		{d.db.WithContext(ctx).Model(&modules.MemoryItem{}).Where("kind = ?", modules.KindLegacySummary), &status.ImportedLegacySummaries},
		{d.db.WithContext(ctx).Model(&modules.AgentPersonaItem{}).Where("source LIKE ?", "legacy:%"), &status.ImportedStyleCandidates},
		{d.db.WithContext(ctx).Model(&modules.MemoryFormationJob{}).Where("status = ?", modules.JobPending), &status.PendingFormation},
		{d.db.WithContext(ctx).Model(&modules.MemoryFormationJob{}).Where("status = ?", modules.JobRunning), &status.RunningFormation},
		{d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("status = ?", modules.JobPending), &status.PendingOutbox},
		{d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("status = ?", modules.JobRunning), &status.RunningOutbox},
		{d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("status = ?", modules.JobFailed), &status.FailedOutbox},
	}
	for _, count := range counts {
		if err := count.query.Count(count.dest).Error; err != nil {
			return status, err
		}
	}
	return status, nil
}
