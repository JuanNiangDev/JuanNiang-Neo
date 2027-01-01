package dao

import (
	"context"

	"JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
)

func (d *DAO) Evidence(ctx context.Context, area string, filter modules.EvidenceFilter) ([]models.ChatRecord, int64, error) {
	query := d.db.WithContext(ctx).Model(&models.ChatRecord{}).Where("chat_area_id = ?", area)
	if filter.Source != "" {
		if filter.Source == "legacy" {
			query = query.Where("(source = '' OR source IS NULL)")
		} else {
			query = query.Where("source = ?", filter.Source)
		}
	}
	switch filter.Status {
	case "visible":
		query = query.Where("forgotten_at IS NULL")
	case "revoked":
		query = query.Where("forgotten_at IS NOT NULL")
	}
	if !filter.From.IsZero() {
		query = query.Where("created_at >= ?", filter.From)
	}
	if !filter.Through.IsZero() {
		query = query.Where("created_at < ?", filter.Through)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []models.ChatRecord{}
	err := query.Order("created_at DESC, id DESC").Limit(filter.Limit).Offset(filter.Offset).Find(&rows).Error
	return rows, total, err
}

func (d *DAO) EvidenceByID(ctx context.Context, area string, id int64) (*models.ChatRecord, error) {
	var record models.ChatRecord
	err := d.db.WithContext(ctx).Where("chat_area_id = ? AND id = ?", area, id).First(&record).Error
	return &record, err
}

func (d *DAO) EvidenceReferences(ctx context.Context, ids []int64) (map[int64]int64, error) {
	counts := make(map[int64]int64)
	if len(ids) == 0 || !d.db.Migrator().HasTable("memory_sources") {
		return counts, nil
	}
	var rows []struct {
		RecordID int64
		Count    int64
	}
	err := d.db.WithContext(ctx).Table("memory_sources").Select("chat_record_id AS record_id, COUNT(DISTINCT memory_item_id) AS count").
		Where("chat_record_id IN ?", ids).Group("chat_record_id").Scan(&rows).Error
	for _, row := range rows {
		counts[row.RecordID] = row.Count
	}
	return counts, err
}
