// Package dao 保存主动轮次、活动状态及管理回执。
package dao

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"JuanNiang-Neo/internal/groupactivity/modules"
)

type DAO struct{ db *gorm.DB }

func NewDAO(db *gorm.DB) *DAO { return &DAO{db: db} }
func (d *DAO) Setup(ctx context.Context) error {
	if e := d.db.WithContext(ctx).AutoMigrate(&modules.Config{}, &modules.State{}, &modules.Receipt{}, &modules.Record{}, &modules.Action{}); e != nil {
		return e
	}
	c := modules.Config{ID: 1, IdleMinutes: 120, QuietEnabled: true, QuietStart: "23:00", QuietEnd: "09:00", ExcludedGroups: modules.GroupIDs{}, Version: 1}
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error
}
func (d *DAO) Config(ctx context.Context) (modules.Config, error) {
	var c modules.Config
	e := d.db.WithContext(ctx).First(&c, 1).Error
	return c, e
}
func (d *DAO) SaveConfig(ctx context.Context, c *modules.Config, now time.Time) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old modules.Config
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, 1).Error; e != nil {
			return e
		}
		c.ID = 1
		c.Version = old.Version + 1
		c.EnabledAt = old.EnabledAt
		c.UpdatedAt = now
		if c.Enabled && !old.Enabled {
			c.EnabledAt = now
		}
		return tx.Save(c).Error
	})
}
func (d *DAO) SyncGroups(ctx context.Context, groups []modules.Group, now time.Time, reconnected bool) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		previous := map[int64]modules.State{}
		var old []modules.State
		if e := tx.Find(&old).Error; e != nil {
			return e
		}
		for _, state := range old {
			previous[state.GroupID] = state
		}
		if e := tx.Model(&modules.State{}).Where("present = ?", true).Update("present", false).Error; e != nil {
			return e
		}
		for _, g := range groups {
			prev, had := previous[g.ID]
			s := modules.State{GroupID: g.ID, ChatAreaID: g.AreaID, GroupName: g.Name, Cycle: uuid.NewString(), ObservedFrom: now, Present: true, UpdatedAt: now}
			updates := map[string]any{"present": true, "group_name": g.Name, "chat_area_id": g.AreaID, "updated_at": now}
			if reconnected || !had || !prev.Present {
				updates["observed_from"] = now
				// 重连只重新观察，不改已处理周期；重启不能重复主动发言。
			}
			if e := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "group_id"}}, DoUpdates: clause.Assignments(updates)}).Create(&s).Error; e != nil {
				return e
			}
		}
		return nil
	})
}

// Observe 同时去重平台 ID、拒绝旧平台时间，避免重放重置沉默周期。
func (d *DAO) Observe(ctx context.Context, g modules.Group, messageID int64, platformAt, receivedAt time.Time) (bool, error) {
	changed := false
	e := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		initial := modules.State{GroupID: g.ID, ChatAreaID: g.AreaID, Cycle: uuid.NewString(), ObservedFrom: receivedAt, UpdatedAt: receivedAt}
		if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&initial).Error; e != nil {
			return e
		}
		var s modules.State
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, "group_id = ?", g.ID).Error; e != nil {
			return e
		}
		if messageID != 0 {
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&modules.Receipt{GroupID: g.ID, MessageID: messageID, At: receivedAt})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return nil
			}
		}
		if receivedAt.Sub(platformAt) > 2*time.Minute || platformAt.After(receivedAt.Add(time.Minute)) {
			return nil
		}
		if s.LastPlatformAt != nil && platformAt.Before(*s.LastPlatformAt) {
			return nil
		}
		changed = true
		return tx.Model(&s).Updates(map[string]any{"last_member_at": receivedAt, "last_platform_at": platformAt, "cycle": uuid.NewString(), "updated_at": receivedAt}).Error
	})
	return changed, e
}
func (d *DAO) States(ctx context.Context) ([]modules.State, error) {
	v := []modules.State{}
	e := d.db.WithContext(ctx).Order("group_id").Find(&v).Error
	return v, e
}
func (d *DAO) State(ctx context.Context, id int64) (modules.State, error) {
	var s modules.State
	e := d.db.WithContext(ctx).First(&s, "group_id = ?", id).Error
	return s, e
}
func (d *DAO) Claim(ctx context.Context, s modules.State, c modules.Config, now time.Time) (*modules.Record, error) {
	var rec *modules.Record
	e := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current modules.Config
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, 1).Error; err != nil {
			return err
		}
		if !current.Enabled || current.Version != c.Version {
			return nil
		}
		var inFlight int64
		if err := tx.Model(&modules.Record{}).Where("status = ?", "running").Count(&inFlight).Error; err != nil {
			return err
		}
		if inFlight >= 2 {
			return nil
		}
		cutoff := now.Add(-time.Duration(current.IdleMinutes) * time.Minute)
		if current.EnabledAt.After(cutoff) {
			return nil
		}
		res := tx.Model(&modules.State{}).Where("group_id = ? AND cycle = ? AND triggered_cycle <> ? AND present = ? AND observed_from <= ? AND (last_member_at IS NULL OR last_member_at <= ?)", s.GroupID, s.Cycle, s.Cycle, true, cutoff, cutoff).Update("triggered_cycle", s.Cycle)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		id := uuid.NewString()
		r := modules.Record{ID: id, InteractionID: id, GroupID: s.GroupID, ChatAreaID: s.ChatAreaID, GroupName: s.GroupName, Cycle: s.Cycle, ConfigVersion: c.Version, Status: "running", StartedAt: now, LastMemberAt: s.LastMemberAt}
		if e := tx.Create(&r).Error; e != nil {
			return e
		}
		rec = &r
		return nil
	})
	return rec, e
}
func (d *DAO) Finish(ctx context.Context, id string, res modules.Result, now time.Time) error {
	return d.db.WithContext(ctx).Model(&modules.Record{}).Where("id = ? AND status = 'running'", id).Updates(map[string]any{"status": res.Status, "finished_at": now, "interaction_id": res.InteractionID, "error": res.Error, "token_count": res.Tokens, "evidence_id": res.EvidenceID, "message_id": res.MessageID}).Error
}
func (d *DAO) Recover(ctx context.Context) error {
	if err := d.db.WithContext(ctx).Where("at < ?", time.Now().Add(-7*24*time.Hour)).Delete(&modules.Receipt{}).Error; err != nil {
		return err
	}
	return d.db.WithContext(ctx).Model(&modules.Record{}).Where("status = 'running' AND started_at < ?", time.Now().Add(-10*time.Minute)).Updates(map[string]any{"status": "unknown", "error": "进程中断或执行超时，未自动重发", "finished_at": time.Now()}).Error
}
func (d *DAO) Records(ctx context.Context, f modules.Filter) ([]modules.Record, int64, error) {
	q := d.db.WithContext(ctx).Model(&modules.Record{})
	if f.GroupID > 0 {
		q = q.Where("group_id = ?", f.GroupID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if !f.From.IsZero() {
		q = q.Where("started_at >= ?", f.From)
	}
	if !f.Through.IsZero() {
		q = q.Where("started_at < ?", f.Through)
	}
	var n int64
	if e := q.Count(&n).Error; e != nil {
		return nil, 0, e
	}
	v := []modules.Record{}
	e := q.Order("started_at DESC, id DESC").Limit(f.Limit).Offset(f.Offset).Find(&v).Error
	return v, n, e
}
func (d *DAO) Record(ctx context.Context, id string) (modules.Record, error) {
	var r modules.Record
	e := d.db.WithContext(ctx).First(&r, "id = ?", id).Error
	return r, e
}
func (d *DAO) Evidence(ctx context.Context, area string, id int64) (string, bool, error) {
	var r struct {
		Content     string
		ForgottenAt *time.Time
	}
	e := d.db.WithContext(ctx).Table("chat_records").Select("content, forgotten_at").Where("chat_area_id = ? AND id = ? AND deleted_at IS NULL", area, id).Take(&r).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return "", true, nil
	}
	return r.Content, r.ForgottenAt != nil, e
}
func (d *DAO) SaveAction(ctx context.Context, a *modules.Action) error {
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(a).Error
}
func (d *DAO) PendingActions(ctx context.Context, now time.Time) ([]modules.Action, error) {
	var rows []modules.Action
	e := d.db.WithContext(ctx).Where("projection_status = 'pending' AND next_projection_at <= ?", now).Order("created_at ASC").Limit(50).Find(&rows).Error
	return rows, e
}
func (d *DAO) FinishAction(ctx context.Context, a modules.Action, err error) error {
	updates := map[string]any{"projection_status": "done"}
	if err != nil {
		updates = map[string]any{"projection_attempts": a.ProjectionAttempts + 1, "next_projection_at": time.Now().Add(time.Minute)}
	}
	return d.db.WithContext(ctx).Model(&modules.Action{}).Where("id = ?", a.ID).Updates(updates).Error
}
func (d *DAO) Actions(ctx context.Context, groupID, userID int64) ([]modules.Action, error) {
	rows := []modules.Action{}
	q := d.db.WithContext(ctx)
	if groupID > 0 {
		q = q.Where("group_id = ?", groupID)
	}
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	e := q.Order("created_at DESC").Limit(100).Find(&rows).Error
	return rows, e
}

// AttachActionEvidence 为可重试投影绑定原文证据。
func (d *DAO) AttachActionEvidence(ctx context.Context, id string, record int64) error {
	if record <= 0 {
		return errors.New("management evidence ID must be positive")
	}
	return d.db.WithContext(ctx).Model(&modules.Action{}).Where("id = ? AND (evidence_id IS NULL OR evidence_id <= 0)", id).Update("evidence_id", record).Error
}
