package dao

import (
	"context"
	"maps"
	"slices"
	"time"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (d *Dao) GetMemoryByID(ctx context.Context, id string) (*modules.MemoryItem, error) {
	var item modules.MemoryItem
	if err := d.db.WithContext(ctx).First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *Dao) ListUserMemory(ctx context.Context, chatAreaID string, userID int64, limit, offset int) ([]modules.MemoryItem, int64, error) {
	if chatAreaID == "" || userID == 0 {
		return nil, 0, gorm.ErrRecordNotFound
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := d.db.WithContext(ctx).Model(&modules.MemoryItem{}).
		Where("scope = ? AND chat_area_id = ? AND subject_user_id = ?", modules.ScopeChatArea, chatAreaID, userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []modules.MemoryItem
	err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&items).Error
	return items, total, err
}

// SetMemoryPinned is the only operation that makes an ordinary social memory
// non-decaying. Pinning a dormant memory restores its full text and RAG entry.
func (d *Dao) SetMemoryPinned(ctx context.Context, id string, pinned bool) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var item modules.MemoryItem
		q := tx.Where("id = ? AND status IN ?", id, []modules.MemoryStatus{modules.StatusActive, modules.StatusDormant})
		q = q.Where("expires_at IS NULL OR expires_at > ?", time.Now())
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := q.First(&item).Error; err != nil {
			return err
		}
		now := time.Now()
		if !pinned {
			return tx.Model(&item).Updates(map[string]any{
				"pinned_at": nil, "protection": 0, "updated_at": now,
			}).Error
		}
		updates := map[string]any{
			"pinned_at": now, "protection": 1.0, "strength": 1.0, "strength_updated_at": now,
			"status": modules.StatusActive, "dormant_at": nil, "grace_expires_at": nil, "updated_at": now,
		}
		if err := tx.Model(&item).Updates(updates).Error; err != nil {
			return err
		}
		outbox := modules.MemoryIndexOutbox{
			ID: uuid.NewString(), MemoryItemID: item.ID, Operation: modules.OutboxUpsert,
			Namespace: memoryNamespace(item), Content: item.Content,
			Status: modules.JobPending, AvailableAt: now,
		}
		return tx.Create(&outbox).Error
	})
}

// CorrectMemory creates a new auditable version instead of mutating a user's
// previous statement. The old value remains inspectable but is never recalled.
func (d *Dao) CorrectMemory(ctx context.Context, oldID, content string, source modules.MemorySource) (*modules.MemoryItem, error) {
	var corrected modules.MemoryItem
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old modules.MemoryItem
		q := tx.Where("id = ? AND status IN ?", oldID, []modules.MemoryStatus{modules.StatusActive, modules.StatusDormant})
		q = q.Where("expires_at IS NULL OR expires_at > ?", time.Now())
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := q.First(&old).Error; err != nil {
			return err
		}
		if old.Scope != modules.ScopeChatArea {
			return gorm.ErrRecordNotFound
		}
		now := time.Now()
		if err := tx.Model(&old).Updates(map[string]any{
			"status": modules.StatusSuperseded, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		if err := enqueueDeletes(tx, []string{old.ID}); err != nil {
			return err
		}

		corrected = old
		corrected.ID = uuid.NewString()
		corrected.Content = content
		corrected.Status = modules.StatusActive
		corrected.Version = old.Version + 1
		corrected.SupersedesID = stringPtr(old.ID)
		corrected.PluginPPID = ""
		corrected.PluginExecutionID = nil
		corrected.IdempotencyKey = ""
		corrected.Strength = 1
		corrected.StrengthUpdatedAt = now
		corrected.ReinforcementCount = 0
		corrected.DormantAt = nil
		corrected.GraceExpiresAt = nil
		corrected.LastRecalledAt = nil
		corrected.CreatedAt = time.Time{}
		corrected.UpdatedAt = time.Time{}
		corrected.DeletedAt = gorm.DeletedAt{}
		if err := tx.Create(&corrected).Error; err != nil {
			return err
		}
		source.SourceType = "user_correction"
		if _, err := createMemorySources(tx, corrected.ID, []modules.MemorySource{source}); err != nil {
			return err
		}
		outbox := modules.MemoryIndexOutbox{
			ID: uuid.NewString(), MemoryItemID: corrected.ID, Operation: modules.OutboxUpsert,
			Namespace: memoryNamespace(corrected), Content: corrected.Content,
			Status: modules.JobPending, AvailableAt: now,
		}
		return tx.Create(&outbox).Error
	})
	if err != nil {
		return nil, err
	}
	return &corrected, nil
}

// RevokeChatRecordSources cascades an evidence tombstone into all derived
// memories. Memories with remaining independent evidence survive at lower
// confidence; memories with no evidence leave recall and RAG immediately.
func (d *Dao) RevokeChatRecordSources(ctx context.Context, recordID int64, actorUserID int64, reason string) (int64, error) {
	return d.revokeChatRecordSources(ctx, recordID, nil, actorUserID, reason)
}

func (d *Dao) revokeChatRecordSources(ctx context.Context, recordID int64, record *models.ChatRecord, actorUserID int64, reason string) (int64, error) {
	var revoked int64
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sources []modules.MemorySource
		query := tx.Where("revoked_at IS NULL")
		if record != nil && record.Source == models.ChatSourceUser && record.SourceRef != "" {
			// V2 的旧旁听观察可能只有 OneBot ID。绑定范围必须由该证据的 ChatArea 限定。
			withinArea := tx.Model(&modules.MemoryItem{}).Select("id").Where("chat_area_id = ?", record.ChatAreaID)
			query = query.Where("(chat_record_id = ? OR (chat_record_id IS NULL AND source_type = 'user' AND one_bot_message_id = ? AND memory_item_id IN (?)))", recordID, record.SourceRef, withinArea)
		} else {
			query = query.Where("chat_record_id = ?", recordID)
		}
		if err := query.Find(&sources).Error; err != nil {
			return err
		}
		if len(sources) == 0 {
			return nil
		}
		ids := make([]string, 0, len(sources))
		itemSet := make(map[string]struct{}, len(sources))
		for _, source := range sources {
			ids = append(ids, source.ID)
			itemSet[source.MemoryItemID] = struct{}{}
		}
		// 同一条记忆的多个来源可能同时被撤销，按条目串行判断剩余来源数。
		items := slices.Sorted(maps.Keys(itemSet))
		var locked []modules.MemoryItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("id IN ?", items).Order("id ASC").Find(&locked).Error; err != nil {
			return err
		}
		now := time.Now()
		var actor *int64
		if actorUserID != 0 {
			actor = &actorUserID
		}
		result := tx.Model(&modules.MemorySource{}).Where("id IN ?", ids).Updates(map[string]any{
			"revoked_at": now, "revoked_by_user_id": actor, "revoke_reason": reason,
		})
		if result.Error != nil {
			return result.Error
		}
		revoked = result.RowsAffected
		for _, itemID := range items {
			var remaining int64
			if err := tx.Model(&modules.MemorySource{}).
				Where("memory_item_id = ? AND revoked_at IS NULL", itemID).Count(&remaining).Error; err != nil {
				return err
			}
			if remaining > 0 {
				if err := tx.Model(&modules.MemoryItem{}).Where("id = ?", itemID).
					Update("confidence", gorm.Expr("CASE WHEN confidence * 0.85 < 0.1 THEN 0.1 ELSE confidence * 0.85 END")).Error; err != nil {
					return err
				}
				continue
			}
			result := tx.Model(&modules.MemoryItem{}).
				Where("id = ? AND status IN ?", itemID, []modules.MemoryStatus{modules.StatusCandidate, modules.StatusActive, modules.StatusDormant}).
				Updates(map[string]any{"status": modules.StatusDisabled, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected > 0 {
				if err := enqueueDeletes(tx, []string{itemID}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return revoked, err
}

// ListDecayCandidates 按不会随衰减更新的 ID 遍历，兼容旧数据空的强度时间，
// 避免固定/宽限期条目占满首批，也避免更新衰减时间导致重扫。
func (d *Dao) ListDecayCandidates(ctx context.Context, afterID string, limit int) ([]modules.MemoryItem, error) {
	if limit <= 0 {
		limit = 500
	}
	var items []modules.MemoryItem
	q := d.db.WithContext(ctx).
		Where("scope = ? AND status IN ?", modules.ScopeChatArea, []modules.MemoryStatus{modules.StatusActive, modules.StatusDormant})
	if afterID != "" {
		q = q.Where("id > ?", afterID)
	}
	err := q.Order("id ASC").Limit(limit).Find(&items).Error
	return items, err
}

func (d *Dao) MarkMemoryDormant(ctx context.Context, id string, strength float64, dormantAt, graceExpiresAt time.Time) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&modules.MemoryItem{}).
			Where("id = ? AND status = ? AND pinned_at IS NULL AND protection < 1", id, modules.StatusActive).
			Updates(map[string]any{
				"status": modules.StatusDormant, "strength": strength, "strength_updated_at": dormantAt,
				"dormant_at": dormantAt, "grace_expires_at": graceExpiresAt, "updated_at": dormantAt,
			})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		return enqueueDeletes(tx, []string{id})
	})
}

func (d *Dao) ExpireDormantMemory(ctx context.Context, id string, now time.Time) error {
	return d.db.WithContext(ctx).Model(&modules.MemoryItem{}).
		Where("id = ? AND status = ? AND grace_expires_at IS NOT NULL AND grace_expires_at <= ?", id, modules.StatusDormant, now).
		Updates(map[string]any{"status": modules.StatusExpired, "updated_at": now}).Error
}

func memoryNamespace(item modules.MemoryItem) string {
	if item.Scope == modules.ScopeChatArea {
		return "chat_area:" + item.ChatAreaID
	}
	return "agent:global"
}
