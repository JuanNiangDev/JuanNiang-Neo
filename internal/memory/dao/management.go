package dao

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

func (d *Dao) ManagementEvidenceVisible(ctx context.Context, area string, id int64) (bool, error) {
	var n int64
	e := d.db.WithContext(ctx).Model(&models.ChatRecord{}).Where("id = ? AND chat_area_id = ? AND forgotten_at IS NULL", id, area).Count(&n).Error
	return n == 1, e
}

// UpsertManagement 原子保留事件与禁言状态，重试、撤销和乱序回执不会复活旧状态。
func (d *Dao) UpsertManagement(ctx context.Context, item *modules.MemoryItem, source modules.MemorySource, user int64, kind string, duration int, at time.Time) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 同一区域管理事件串行化，避免禁言与解禁并发产生两个活跃槽位。
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "management:"+item.ChatAreaID).Error; err != nil {
				return err
			}
		}
		if source.ChatRecordID == nil {
			return errors.New("management evidence missing")
		}
		var evidence models.ChatRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND chat_area_id = ?", *source.ChatRecordID, item.ChatAreaID).First(&evidence).Error; err != nil {
			return err
		}
		if evidence.ForgottenAt != nil {
			return nil
		}

		var n int64
		if err := tx.Unscoped().Model(&modules.MemoryItem{}).Where("idempotency_key = ?", item.IdempotencyKey).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		if err := d.WithTx(tx).UpsertMemory(ctx, item, &source, memoryNamespace(*item)); err != nil {
			return err
		}
		if kind != "mute" && kind != "unmute" {
			return nil
		}
		slot := fmt.Sprintf("management:mute:%d", user)
		var old modules.MemoryItem
		err := tx.Where("chat_area_id = ? AND fact_key = ?", item.ChatAreaID, slot).Order("created_at DESC").First(&old).Error
		if err == nil && !at.After(old.CreatedAt) {
			return nil
		}
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}

		end := at.Add(time.Duration(duration) * time.Second)

		state := modules.MemoryItem{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(item.IdempotencyKey+":state")).String(), Scope: modules.ScopeChatArea, ChatAreaID: item.ChatAreaID, SubjectUserID: &user, Kind: modules.KindState, Layer: modules.LayerShort, FactKey: slot, Content: fmt.Sprintf("成员 %d 被禁言至 %s", user, end.Format(time.RFC3339)), Status: modules.StatusActive, Confidence: 1, Importance: .7, ExpiresAt: &end, IdempotencyKey: item.IdempotencyKey + ":state", Metadata: modules.JSONMap{"agent_only": true}, CreatedAt: at}
		// 解禁也写入槽位版本（立即到期），使晚到的旧禁言不能复活。
		if kind == "unmute" || duration <= 0 || !end.After(time.Now()) {
			state.Content = fmt.Sprintf("成员 %d 已解除禁言", user)
			state.Status = modules.StatusExpired
			state.ExpiresAt = &at
		}
		return d.WithTx(tx).UpsertMemory(ctx, &state, &source, memoryNamespace(state))
	})
}
