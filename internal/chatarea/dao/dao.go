// Package dao 持久化交互投影、区域统计与 Session 快照。
package dao

import (
	"context"
	"time"

	"JuanNiang-Neo/internal/chatarea/modules"
	coredao "JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DAO 持有共享数据库连接。
type DAO struct {
	db       *gorm.DB
	Areas    *coredao.ChatAreaDAO
	Sessions *coredao.SessionDAO
}

func NewDAO(db *gorm.DB) *DAO {
	return &DAO{db: db, Areas: coredao.NewChatAreaDAO(db), Sessions: coredao.NewSessionDAO(db)}
}

// Setup 增量初始化表和唯一切换点。
func (d *DAO) Setup(ctx context.Context) (modules.Cutover, error) {
	db := d.db.WithContext(ctx)
	var cutover modules.Cutover
	if err := db.AutoMigrate(&modules.Interaction{}, &modules.Event{}, &modules.PluginRun{}, &modules.Cutover{}, &modules.Day{}, &modules.MemberDay{}, &modules.WordDay{}, &modules.MessageReceipt{}); err != nil {
		return cutover, err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		seed := modules.Cutover{ID: 1, StartedAt: time.Now()}
		if err := tx.Unscoped().Model(&models.ChatRecord{}).Select("COALESCE(MAX(id), 0)").Scan(&seed.LegacyMaxID).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&seed).Error; err != nil {
			return err
		}
		return tx.First(&cutover, 1).Error
	})
	return cutover, err
}

func (d *DAO) Begin(ctx context.Context, interaction modules.Interaction) (bool, error) {
	res := d.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&interaction)
	return res.RowsAffected > 0, res.Error
}

func (d *DAO) PutEvent(ctx context.Context, event modules.Event) error {
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_area_id"}, {Name: "interaction_id"}, {Name: "key"}},
		DoNothing: true,
	}).Create(&event).Error
}

func (d *DAO) Finish(ctx context.Context, interaction modules.Interaction) error {
	return d.db.WithContext(ctx).Model(&modules.Interaction{}).Where("chat_area_id = ? AND id = ? AND kind = ?", interaction.ChatAreaID, interaction.ID, interaction.Kind).Updates(map[string]any{"status": interaction.Status, "finished_at": interaction.FinishedAt}).Error
}

// PutPluginRun 允许回执、开始和结束乱序到达，运行事件不会覆盖终态。
func (d *DAO) PutPluginRun(ctx context.Context, run modules.PluginRun) error {
	conflict := clause.OnConflict{DoNothing: true}
	if run.FinishedAt != nil {
		conflict = clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"status", "finished_at"})}
	}
	return d.db.WithContext(ctx).Clauses(conflict).Create(&run).Error
}

const withPluginRun = "LEFT JOIN chat_area_plugin_runs AS run ON run.id = i.id AND i.kind = 'plugin'"
const interactionStatus = "COALESCE(run.status, i.status)"
const interactionColumns = "i.chat_area_id, i.id, i.kind, i.user_id, i.entry, i.plugin_name, i.plugin_version, i.plugin_ppid, i.token_count, i.started_at, " +
	interactionStatus + " AS status, COALESCE(run.finished_at, i.finished_at) AS finished_at"

func (d *DAO) List(ctx context.Context, area string, filter modules.Filter) ([]modules.Interaction, int64, error) {
	list := []modules.Interaction{}
	var total int64
	q := d.db.WithContext(ctx).Table("chat_area_interactions AS i").Joins(withPluginRun).Where("i.chat_area_id = ?", area)
	if filter.Kind != "" {
		q = q.Where("kind = ?", filter.Kind)
	}
	if filter.Status != "" {
		q = q.Where(interactionStatus+" = ?", filter.Status)
	}
	if !filter.From.IsZero() {
		q = q.Where("started_at >= ?", filter.From)
	}
	if !filter.Through.IsZero() {
		q = q.Where("started_at < ?", filter.Through)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Select(interactionColumns).Order("i.started_at DESC, i.id DESC").Limit(filter.Limit).Offset(filter.Offset).Find(&list).Error
	return list, total, err
}

func (d *DAO) Detail(ctx context.Context, area, id string) (modules.Interaction, []modules.Event, map[int64]models.ChatRecord, error) {
	var row modules.Interaction
	events := []modules.Event{}
	records := make(map[int64]models.ChatRecord)
	q := d.db.WithContext(ctx)
	if err := q.Table("chat_area_interactions AS i").Joins(withPluginRun).Select(interactionColumns).Where("i.chat_area_id = ? AND i.id = ?", area, id).Take(&row).Error; err != nil {
		return row, nil, nil, err
	}
	if err := q.Where("chat_area_id = ? AND interaction_id = ?", area, id).Order("id ASC").Find(&events).Error; err != nil {
		return row, nil, nil, err
	}
	ids := make([]int64, 0, len(events))
	for _, event := range events {
		if event.RecordID != nil {
			ids = append(ids, *event.RecordID)
		}
	}
	if len(ids) > 0 {
		var matches []models.ChatRecord
		if err := q.Where("chat_area_id = ? AND id IN ?", area, ids).Find(&matches).Error; err != nil {
			return row, nil, nil, err
		}
		for _, match := range matches {
			records[match.ID] = match
		}
	}
	return row, events, records, nil
}

func (d *DAO) Legacy(ctx context.Context, area, role string, maxID int64, limit, offset int) ([]models.ChatRecord, int64, error) {
	list := []models.ChatRecord{}
	var total int64
	q := d.db.WithContext(ctx).Model(&models.ChatRecord{}).Where("chat_area_id = ? AND id <= ?", area, maxID)
	if role != "" {
		q = q.Where("role = ?", role)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&list).Error
	return list, total, err
}

// FindEvidence 只查找当前会话内的证据，含遗忘的 tombstone。
func (d *DAO) FindEvidence(ctx context.Context, area, source, ref, role string) (*models.ChatRecord, error) {
	var record models.ChatRecord
	err := d.db.WithContext(ctx).Where("chat_area_id = ? AND source = ? AND source_ref = ? AND role = ?", area, source, ref, role).First(&record).Error
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (d *DAO) SaveSnapshot(ctx context.Context, sessionID string, at time.Time, metadata models.JSONMap) error {
	fields := map[string]any{"metadata_attempt_at": at, "metadata_refresh_failed": metadata == nil}
	if metadata != nil {
		fields["meta_data"] = metadata
		fields["metadata_refreshed_at"] = at
	}
	return d.db.WithContext(ctx).Model(&models.Session{}).
		Where("id = ? AND (metadata_attempt_at IS NULL OR metadata_attempt_at <= ?)", sessionID, at).
		Updates(fields).Error
}

// CountUnfinished 统计超过给定时间仍无终态的独立交互。
func (d *DAO) CountUnfinished(ctx context.Context, before time.Time) (int64, error) {
	var count int64
	err := d.db.WithContext(ctx).Table("chat_area_interactions AS i").Joins(withPluginRun).
		Where(interactionStatus+" = ? AND i.started_at < ?", "running", before).
		Distinct("i.id").Count(&count).Error
	return count, err
}
