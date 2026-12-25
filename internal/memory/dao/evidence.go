package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	coredao "JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

// WorkingEvidence 批量解析已有证据，保留 tombstone 以堵住 Redis 回放。
func (d *Dao) WorkingEvidence(ctx context.Context, area string, ids []int64, userRefs []string) ([]models.ChatRecord, error) {
	if len(ids) == 0 && len(userRefs) == 0 {
		return nil, nil
	}
	rows := []models.ChatRecord{}
	err := d.db.WithContext(ctx).Where("chat_area_id = ?", area).
		Where("(id IN ? OR (source = 'user' AND role = 'user' AND source_ref IN ?))", ids, userRefs).
		Select("id", "source_ref", "source", "forgotten_at").Find(&rows).Error
	return rows, err
}

// ForgetEvidence 在一个事务中撤销原文、已形成条目与可能引用原话的摘要。
func (d *Dao) ForgetEvidence(ctx context.Context, recordID, actor int64, reason string) (int64, error) {
	var revoked int64
	db := d.db.WithContext(ctx)
	hasMemory := db.Migrator().HasTable(&modules.MemorySource{})
	err := db.Transaction(func(tx *gorm.DB) error {
		var record models.ChatRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&record, recordID).Error; err != nil {
			return err
		}
		if err := coredao.NewChatRecordDAO(tx).ForgetEvidence(ctx, recordID, actor, reason); err != nil {
			return err
		}
		if !hasMemory {
			return nil
		}
		var err error
		revoked, err = d.WithTx(tx).revokeChatRecordSources(ctx, recordID, &record, actor, reason)
		if err != nil {
			return err
		}
		if record.ForgottenAt != nil {
			return nil
		}
		return tx.Where("chat_area_id = ?", record.ChatAreaID).Delete(&modules.MemoryWorkingState{}).Error
	})
	return revoked, err
}

// EvidenceArea 读取撤销与形成所共用的区域锁键。
func (d *Dao) EvidenceArea(ctx context.Context, id int64) (string, error) {
	var record models.ChatRecord
	err := d.db.WithContext(ctx).Select("chat_area_id").First(&record, id).Error
	return record.ChatAreaID, err
}

// RecentWorkingEvidence 仅读取同区域内仍可见的普通对话证据，用于空窗口恢复。
// 历史插件输出的接收策略无法证明，继续由实时输出入口接收。
func (d *Dao) RecentWorkingEvidence(ctx context.Context, area string, after time.Time, limit int) ([]models.ChatRecord, error) {
	var rows []models.ChatRecord
	err := d.db.WithContext(ctx).Where("chat_area_id = ? AND forgotten_at IS NULL AND created_at > ?", area, after).
		Where("(source IN ? OR source IS NULL)", []string{"", models.ChatSourceUser, models.ChatSourceAgent, models.ChatSourceGroupMgr}).
		Where("role IN ?", []string{"user", "assistant"}).Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
