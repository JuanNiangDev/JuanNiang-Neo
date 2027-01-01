// Package migration 仅由显式 CLI 调用，读取旧表并幂等转换为 Memory V2。
package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"JuanNiang-Neo/internal/chatarea"
	"JuanNiang-Neo/internal/core/models"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
)

type Report struct {
	DryRun      bool                            `json:"dry_run"`
	Run         modules.MemoryMigrationRun      `json:"run"`
	Results     []modules.MemoryMigrationRecord `json:"results"`
	dryCore     map[string]string
	coreCreated map[string]bool
}

type legacyShort struct {
	ID          string
	ChatAreaID  string
	WindowSize  int
	AutoCompact bool
	DeletedAt   gorm.DeletedAt
}

func (legacyShort) TableName() string { return "short_term_memories" }

type legacyLongConfig struct {
	ID             string
	ChatAreaID     string
	HotAreaSize    int
	HotMemoryTTL   int
	GCIntervalDays int
	DeletedAt      gorm.DeletedAt
}

func (legacyLongConfig) TableName() string { return "long_term_memories" }

type legacyMemory struct {
	ID         string
	ChatAreaID string
	Content    string
	CreatedAt  time.Time
}

func (legacyMemory) TableName() string { return "long_term_memory_items" }

type legacySkill struct {
	ID        string
	Content   string
	UpdatedAt time.Time
}

func (legacySkill) TableName() string { return "skill_memories" }

// Run 只依赖数据库。dryRun 不建表、不取写锁、不修改源表或目标表。
func Run(ctx context.Context, db *gorm.DB, dryRun bool) (Report, error) {
	report := Report{DryRun: dryRun, Run: modules.MemoryMigrationRun{
		ID: uuid.NewString(), StartedAt: time.Now(), Status: "running",
	}, Results: []modules.MemoryMigrationRecord{}, dryCore: make(map[string]string), coreCreated: make(map[string]bool)}
	started := false
	err := db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		conn = conn.Session(&gorm.Session{NewDB: true})
		if !dryRun {
			if conn.Dialector.Name() == "postgres" {
				var acquired bool
				if err := conn.Raw("SELECT pg_try_advisory_lock(?)", int64(73461201)).Scan(&acquired).Error; err != nil {
					return err
				}
				if !acquired {
					return errors.New("memory migration: 另一个迁移正在运行")
				}
				defer func() {
					unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
					defer cancel()
					conn.WithContext(unlockCtx).Exec("SELECT pg_advisory_unlock(?)", int64(73461201))
				}()
				if err := conn.Exec("CREATE EXTENSION IF NOT EXISTS pg_trgm").Error; err != nil {
					return err
				}
			}
			if err := conn.AutoMigrate(&models.Prompt{}); err != nil {
				return err
			}
			if err := memdao.NewDao(conn).Setup(ctx); err != nil {
				return err
			}
			if err := conn.Create(&report.Run).Error; err != nil {
				return err
			}
		}
		started = !dryRun
		return migrateRows(ctx, conn, &report)
	})
	report.Run.FinishedAt = timePointer(time.Now())
	report.Run.Status = "completed"
	if err != nil || report.Run.Failed > 0 {
		report.Run.Status = "failed"
	}
	if started {
		reportCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if updateErr := db.WithContext(reportCtx).Save(&report.Run).Error; err == nil {
			err = updateErr
		}
	}
	if err == nil && report.Run.Failed > 0 {
		err = fmt.Errorf("memory migration: %d 条转换失败，可重试", report.Run.Failed)
	}
	return report, err
}

func timePointer(value time.Time) *time.Time { return &value }

type conversion func(*gorm.DB, bool) (string, string, string, error)

func convert(db *gorm.DB, report *Report, key string, metadata modules.JSONMap, work conversion) error {
	if err := db.Statement.Context.Err(); err != nil {
		return err
	}
	row := modules.MemoryMigrationRecord{SourceKey: key, Metadata: metadata}
	execute := func(tx *gorm.DB) error {
		if tx.Migrator().HasTable(&modules.MemoryMigrationRecord{}) {
			var saved modules.MemoryMigrationRecord
			result := tx.First(&saved, "source_key = ?", key)
			if result.Error == nil {
				row.TargetID, row.Outcome, row.Reason = saved.TargetID, "reused", "已处理，保留目标当前状态"
				return nil
			}
			if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
				return result.Error
			}
		}
		var err error
		row.TargetID, row.Outcome, row.Reason, err = work(tx, report.DryRun)
		if err != nil {
			return err
		}
		if !report.DryRun {
			return tx.Create(&row).Error
		}
		return nil
	}
	var err error
	if report.DryRun {
		err = execute(db)
	} else {
		err = db.Transaction(execute)
	}
	if err != nil {
		row.Outcome, row.Reason = "failed", err.Error()
		report.Run.Failed++
	} else {
		switch row.Outcome {
		case "added":
			report.Run.Added++
		case "reused":
			report.Run.Reused++
		default:
			report.Run.Skipped++
		}
	}
	report.Results = append(report.Results, row)
	return nil
}

func areaExists(db *gorm.DB, area string) (bool, error) {
	if area == "" || !db.Migrator().HasTable(&models.ChatArea{}) {
		return false, nil
	}
	if db.Dialector.Name() == "postgres" {
		if _, err := uuid.Parse(area); err != nil {
			return false, nil
		}
	}
	var count int64
	err := db.Model(&models.ChatArea{}).Where("id = ?", area).Count(&count).Error
	return count > 0, err
}

func invalidContent(content string, max int) bool {
	return strings.TrimSpace(content) == "" || utf8.RuneCountInString(content) > max || chatarea.SensitiveText(content)
}

func migrateRows(ctx context.Context, db *gorm.DB, report *Report) error {
	if db.Migrator().HasTable(&legacyShort{}) {
		var rows []legacyShort
		err := db.FindInBatches(&rows, 200, func(tx *gorm.DB, _ int) error {
			for _, old := range rows {
				if err := convert(db, report, "short-config:"+old.ID, modules.JSONMap{"chat_area_id": old.ChatAreaID, "window_size": old.WindowSize, "auto_compact": old.AutoCompact}, func(tx *gorm.DB, dry bool) (string, string, string, error) {
					exists, err := areaExists(tx, old.ChatAreaID)
					if err != nil {
						return "", "", "", err
					}
					if !exists {
						return "", "skipped", "ChatArea 不存在", nil
					}
					var policy modules.MemoryPolicy
					if tx.Migrator().HasTable(&policy) {
						result := tx.First(&policy, "scope_key = ?", "chat_area:"+old.ChatAreaID)
						if result.Error == nil {
							return policy.ID, "reused", "保留已有 V2 区域策略", nil
						}
						if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
							return "", "", "", result.Error
						}
					}
					if !dry {
						var err error
						policy, err = memdao.NewDao(tx).GetPolicy(ctx, "")
						if err != nil {
							return "", "", "", err
						}
					} else {
						policy = modules.MemoryPolicy{WorkingWindow: 100}
					}
					policy.ID, policy.ScopeKey, policy.ChatAreaID = uuid.NewString(), "chat_area:"+old.ChatAreaID, old.ChatAreaID
					policy.CreatedAt, policy.UpdatedAt = time.Time{}, time.Time{}
					policy.WorkingWindow = old.WindowSize
					reason := "窗口大小已转换；自动形成采用 V2 默认策略"
					if policy.WorkingWindow < 1 || policy.WorkingWindow > 1000 {
						policy.WorkingWindow = 100
						reason = "无效窗口大小按 100 转换；自动形成采用 V2 默认策略"
					}
					if !dry {
						if err := memdao.NewDao(tx).SavePolicy(ctx, &policy); err != nil {
							return "", "", "", err
						}
					}
					return policy.ID, "added", reason, nil
				}); err != nil {
					return err
				}
			}
			return nil
		}).Error
		if err != nil {
			return err
		}
	}
	if db.Migrator().HasTable(&legacyLongConfig{}) {
		var rows []legacyLongConfig
		if err := db.FindInBatches(&rows, 200, func(tx *gorm.DB, _ int) error {
			for _, old := range rows {
				if err := convert(db, report, "long-config:"+old.ID, modules.JSONMap{
					"chat_area_id": old.ChatAreaID, "hot_area_size": old.HotAreaSize, "hot_memory_ttl": old.HotMemoryTTL, "gc_interval_days": old.GCIntervalDays,
				}, func(*gorm.DB, bool) (string, string, string, error) {
					return "", "skipped", "旧缓存与 GC 配置已归档，使用 V2 衰减策略", nil
				}); err != nil {
					return err
				}
			}
			return nil
		}).Error; err != nil {
			return err
		}
	}
	if db.Migrator().HasTable(&legacyMemory{}) {
		var rows []legacyMemory
		if err := db.FindInBatches(&rows, 200, func(tx *gorm.DB, _ int) error {
			for _, old := range rows {
				if err := convert(db, report, "legacy-memory:"+old.ID, nil, func(tx *gorm.DB, dry bool) (string, string, string, error) {
					exists, err := areaExists(tx, old.ChatAreaID)
					if err != nil {
						return "", "", "", err
					}
					if !exists || invalidContent(old.Content, 65536) {
						return "", "skipped", "无效区域、敏感内容或摘要长度超限", nil
					}
					if tx.Migrator().HasTable(&modules.MemoryItem{}) {
						var existing modules.MemoryItem
						result := tx.Unscoped().First(&existing, "idempotency_key = ?", "legacy-memory:"+old.ID)
						if result.Error == nil {
							return existing.ID, "reused", "保留已导入条目的状态", nil
						}
						if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
							return "", "", "", result.Error
						}
					}
					item := modules.MemoryItem{
						ID: uuid.NewString(), Scope: modules.ScopeChatArea, ChatAreaID: old.ChatAreaID,
						Kind: modules.KindLegacySummary, Layer: modules.LayerLong, Content: old.Content,
						Status: modules.StatusActive, Confidence: .6, Importance: .4, Strength: 1,
						StrengthUpdatedAt: time.Now(), CreatedAt: old.CreatedAt, IdempotencyKey: "legacy-memory:" + old.ID,
					}
					hash := sha256.Sum256([]byte(old.Content))
					source := modules.MemorySource{SourceType: "legacy_import", SourceTime: old.CreatedAt, ContentHash: hex.EncodeToString(hash[:])}
					if !dry {
						if err := memdao.NewDao(tx).UpsertMemory(ctx, &item, &source, "chat_area:"+old.ChatAreaID); err != nil {
							return "", "", "", err
						}
					}
					return item.ID, "added", "", nil
				}); err != nil {
					return err
				}
			}
			return nil
		}).Error; err != nil {
			return err
		}
	}
	if db.Migrator().HasTable(&legacySkill{}) {
		var rows []legacySkill
		if err := db.Find(&rows).Error; err != nil {
			return err
		}
		for _, old := range rows {
			if err := convert(db, report, "legacy-style:"+old.ID, nil, func(tx *gorm.DB, dry bool) (string, string, string, error) {
				if invalidContent(old.Content, 2000) {
					return "", "skipped", "技能文本为空、敏感或超过 2000 字", nil
				}
				source := "legacy:skill_memories/" + old.ID
				if tx.Migrator().HasTable(&modules.AgentPersonaItem{}) {
					var existing modules.AgentPersonaItem
					result := tx.Unscoped().First(&existing, "source = ?", source)
					if result.Error == nil {
						return existing.ID, "reused", "保留已有候选与审核状态", nil
					}
					if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
						return "", "", "", result.Error
					}
				}
				item := modules.AgentPersonaItem{ID: uuid.NewString(), Layer: "learned_style", Content: old.Content,
					Status: modules.StatusCandidate, Confidence: .3, Source: source}
				if !dry {
					if err := tx.Create(&item).Error; err != nil {
						return "", "", "", err
					}
				}
				return item.ID, "added", "作为表达风格候选等待审核", nil
			}); err != nil {
				return err
			}
		}
	}
	if db.Migrator().HasTable(&modules.AgentPersonaItem{}) {
		var rows []modules.AgentPersonaItem
		if err := db.Where("layer = ?", "core").FindInBatches(&rows, 200, func(tx *gorm.DB, _ int) error {
			for _, old := range rows {
				if err := convert(db, report, "persona-core:"+old.ID, nil, func(tx *gorm.DB, dry bool) (string, string, string, error) {
					if invalidContent(old.Content, 65536) {
						return "", "skipped", "核心人格为空、敏感或长度超限", nil
					}
					if tx.Migrator().HasTable(&models.Prompt{}) {
						var existing models.Prompt
						result := tx.Unscoped().First(&existing, "type = ? AND (source = ? OR TRIM(content) = ?)", models.PromptTypePersonality, "legacy:agent_persona_items/"+old.ID, strings.TrimSpace(old.Content))
						if result.Error == nil {
							// 仅合并本次创建的重复人格启用态；绝不覆盖既有人格的人工修改。
							if !dry && report.coreCreated[existing.ID] && old.Status == modules.StatusActive && !existing.IsActive && !existing.DeletedAt.Valid {
								if err := tx.Model(&existing).UpdateColumn("is_active", true).Error; err != nil {
									return "", "", "", err
								}
							}
							return existing.ID, "reused", "按来源或内容复用人格 Prompt，保留既有状态", nil
						}
						if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
							return "", "", "", result.Error
						}
					}
					contentKey := strings.TrimSpace(old.Content)
					if dry && report.dryCore[contentKey] != "" {
						return report.dryCore[contentKey], "reused", "复用本次迁移中的相同人格内容", nil
					}
					item := models.Prompt{ID: uuid.NewString(), Name: "迁移核心人格-" + old.ID, Source: "legacy:agent_persona_items/" + old.ID, Content: old.Content,
						Type: models.PromptTypePersonality, IsActive: old.Status == modules.StatusActive, CreatedAt: old.CreatedAt}
					if dry {
						report.dryCore[contentKey] = item.ID
					}
					if !dry {
						// GORM 默认值会将 false 改成 true，显式恢复原启用状态。
						if err := tx.Create(&item).Error; err != nil {
							return "", "", "", err
						}
						if err := tx.Model(&item).Update("is_active", old.Status == modules.StatusActive).Error; err != nil {
							return "", "", "", err
						}
					}
					report.coreCreated[item.ID] = true
					return item.ID, "added", "", nil
				}); err != nil {
					return err
				}
			}
			return nil
		}).Error; err != nil {
			return err
		}
	}
	return nil
}
