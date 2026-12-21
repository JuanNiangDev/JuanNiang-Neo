package dao

import (
	"context"
	"time"

	"JuanNiang-Neo/internal/core/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ChatRecordDAO struct{ db *gorm.DB }

func NewChatRecordDAO(db *gorm.DB) *ChatRecordDAO { return &ChatRecordDAO{db: db} }

func (d *ChatRecordDAO) Create(ctx context.Context, r *models.ChatRecord) error {
	return d.db.WithContext(ctx).Create(r).Error
}

// CreateIfSourceAbsent 以 ChatArea/source/source_ref/role 做幂等写入。
// sourceRef 为空时退化为普通 Create，避免无外部 ID 的普通回复互相冲突。
func (d *ChatRecordDAO) CreateIfSourceAbsent(ctx context.Context, r *models.ChatRecord) (bool, error) {
	if r.SourceRef == "" {
		return true, d.Create(ctx, r)
	}
	result := d.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(r)
	return result.RowsAffected > 0, result.Error
}

func (d *ChatRecordDAO) BatchCreate(ctx context.Context, records []models.ChatRecord) error {
	return d.db.WithContext(ctx).Create(&records).Error
}

func (d *ChatRecordDAO) GetByID(ctx context.Context, id int64) (*models.ChatRecord, error) {
	var record models.ChatRecord
	if err := d.db.WithContext(ctx).First(&record, id).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

// ForgetEvidence 是原文证据唯一允许的内容变更：清空可识别正文但保留哈希、
// 时间与来源 tombstone。普通业务没有 Update ChatRecord 接口。
func (d *ChatRecordDAO) ForgetEvidence(ctx context.Context, id int64, actorUserID int64, reason string) error {
	now := time.Now()
	return d.db.WithContext(ctx).Model(&models.ChatRecord{}).Where("id = ? AND forgotten_at IS NULL", id).Updates(map[string]any{
		"content": "", "tool_calls": models.JSONMap{}, "metadata": models.JSONMap{},
		"forgotten_at": now, "forgotten_by_user_id": actorUserID, "forget_reason": reason,
		"updated_at": now,
	}).Error
}

func (d *ChatRecordDAO) ListByChatArea(ctx context.Context, chatAreaID string, limit, offset int) ([]models.ChatRecord, int64, error) {
	return d.listByChatAreaWithRole(ctx, chatAreaID, "", limit, offset)
}

func (d *ChatRecordDAO) TotalTokenUsage(ctx context.Context) (int64, error) {
	var total int64
	err := d.db.WithContext(ctx).Model(&models.ChatRecord{}).
		Select("COALESCE(SUM(token_count), 0)").Scan(&total).Error
	return total, err
}

func (d *ChatRecordDAO) ListByChatAreaAndRole(ctx context.Context, chatAreaID, role string, limit, offset int) ([]models.ChatRecord, int64, error) {
	return d.listByChatAreaWithRole(ctx, chatAreaID, role, limit, offset)
}

// listByChatAreaWithRole 分页查询某 ChatArea 的聊天记录，role 为空时不过滤角色。
func (d *ChatRecordDAO) listByChatAreaWithRole(ctx context.Context, chatAreaID, role string, limit, offset int) ([]models.ChatRecord, int64, error) {
	var list []models.ChatRecord
	var total int64

	q := d.db.WithContext(ctx).Model(&models.ChatRecord{}).Where("chat_area_id = ?", chatAreaID)
	if role != "" {
		q = q.Where("role = ?", role)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&list).Error
	return list, total, err
}
