package dao

import (
	"context"
	"errors"

	"JuanNiang-Neo/internal/memory/modules"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UpsertResponseStrategy 只从当前成员已归档且尚未撤销的反馈学习。
func (d *Dao) UpsertResponseStrategy(ctx context.Context, item *modules.MemoryItem, source modules.MemorySource, namespace string) error {
	if item.SubjectUserID == nil || source.OneBotMessageID == "" {
		return errors.New("response strategy requires member feedback")
	}
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var record struct{ ID int64 }
		q := tx.Table("chat_records").Select("id").
			Where("chat_area_id = ? AND user_id = ? AND source_ref = ? AND content_hash = ?",
				item.ChatAreaID, *item.SubjectUserID, source.OneBotMessageID, source.ContentHash).
			Where("source = 'user' AND role = 'user' AND forgotten_at IS NULL AND deleted_at IS NULL")
		if tx.Dialector.Name() == "postgres" {
			// 原文撤销与记忆写入共享这条证据的行锁，避免撤销后再新增派生项。
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		err := q.Take(&record).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// 候选顺序由模型生成，保存时按原消息时间判断最新反馈。
		var newer int64
		if err := tx.Table("memory_sources AS evidence").
			Joins("JOIN memory_items AS item ON item.id = evidence.memory_item_id").
			Where("item.scope = ? AND item.chat_area_id = ? AND item.subject_user_id = ? AND item.fact_key = ?",
				modules.ScopeChatArea, item.ChatAreaID, *item.SubjectUserID, item.FactKey).
			Where("item.status IN ? AND item.deleted_at IS NULL AND evidence.revoked_at IS NULL",
				[]modules.MemoryStatus{modules.StatusActive, modules.StatusDormant}).
			Where("(evidence.source_time > ? OR (evidence.source_time = ? AND evidence.chat_record_id > ?))",
				source.SourceTime, source.SourceTime, record.ID).Count(&newer).Error; err != nil {
			return err
		}
		if newer > 0 {
			return nil
		}
		source.ChatRecordID = &record.ID
		return d.WithTx(tx).UpsertMemory(ctx, item, &source, namespace)
	})
}
