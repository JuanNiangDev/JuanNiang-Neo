package dao

import (
	"context"
	"fmt"

	"JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RecordTokens 对一次 ReAct 运行记账，与两份日账和会话累计值一起提交。
func (d *DAO) RecordTokens(ctx context.Context, row modules.Interaction, sessionID string, usage map[string]int64) error {
	var total int64
	for _, count := range usage {
		total += count
	}
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		res := tx.Model(&modules.Interaction{}).Where("chat_area_id = ? AND id = ? AND kind = ? AND usage_recorded = false", row.ChatAreaID, row.ID, modules.Agent).
			Updates(map[string]any{"usage_recorded": true, "token_count": total})
		if res.Error != nil || res.RowsAffected == 0 || total == 0 {
			return res.Error
		}
		session := tx.Model(&models.Session{}).Where("id = ? AND chat_area_id = ?", sessionID, row.ChatAreaID).
			Update("token_usage", gorm.Expr("token_usage + ?", total))
		if session.Error != nil {
			return session.Error
		}
		if session.RowsAffected != 1 {
			return fmt.Errorf("record token usage: %w", gorm.ErrRecordNotFound)
		}
		// 固定写入顺序，避免跨午夜运行的日账竞争发生死锁。
		for _, date := range sortedKeys(usage) {
			count := usage[date]
			if err := incrementDays(tx, []modules.Day{{ChatAreaID: row.ChatAreaID, Date: date, Tokens: count}}); err != nil {
				return err
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "date"}},
				DoUpdates: clause.Assignments(map[string]any{"token_count": gorm.Expr("token_usage_dailies.token_count + excluded.token_count")}),
			}).Create(&models.TokenUsageDaily{Date: date, TokenCount: count}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func incrementDays(tx *gorm.DB, rows []modules.Day) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "chat_area_id"}, {Name: "date"}},
		DoUpdates: clause.Assignments(map[string]any{
			"messages": gorm.Expr("chat_area_daily_stats.messages + excluded.messages"),
			"tokens":   gorm.Expr("chat_area_daily_stats.tokens + excluded.tokens"),
		}),
	}).CreateInBatches(rows, 300).Error
}

// WriteSamples 原子去重后按区域/日期聚合，一批消息共同提交。
func (d *DAO) WriteSamples(ctx context.Context, samples []modules.Sample) error {
	type dayKey struct{ area, date string }
	type memberKey struct {
		dayKey
		user int64
	}
	type wordKey struct {
		dayKey
		word string
	}
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		days := make(map[dayKey]modules.Day)
		members := make(map[memberKey]modules.MemberDay)
		words := make(map[wordKey]modules.WordDay)
		for _, sample := range samples {
			if sample.MessageID != 0 {
				res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&modules.MessageReceipt{
					ChatAreaID: sample.Area.ID, MessageID: sample.MessageID, ReceivedAt: sample.ReceivedAt,
				})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected == 0 {
					continue
				}
			}
			key := dayKey{sample.Area.ID, sample.Date}
			day := days[key]
			day.ChatAreaID, day.Date = key.area, key.date
			day.Messages++
			days[key] = day
			if sample.Area.AreaType == models.AreaTypeGroup {
				memberKey := memberKey{key, sample.UserID}
				member := members[memberKey]
				member.ChatAreaID, member.Date, member.UserID = key.area, key.date, sample.UserID
				member.Messages++
				if sample.Name != "" && !sample.At.Before(member.LastSeenAt) {
					member.Name, member.LastSeenAt = sample.Name, sample.At
				}
				members[memberKey] = member
			}
			for _, term := range sample.Words {
				wordKey := wordKey{key, term}
				word := words[wordKey]
				word.ChatAreaID, word.Date, word.Word = key.area, key.date, term
				word.Count++
				words[wordKey] = word
			}
		}
		dayRows := values(days)
		sortDays(dayRows)
		if len(dayRows) > 0 {
			if err := incrementDays(tx, dayRows); err != nil {
				return err
			}
		}
		memberRows := values(members)
		sortMembers(memberRows)
		if len(memberRows) > 0 {
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "chat_area_id"}, {Name: "date"}, {Name: "user_id"}},
				DoUpdates: clause.Assignments(map[string]any{
					"messages":     gorm.Expr("chat_area_member_daily_stats.messages + excluded.messages"),
					"name":         gorm.Expr("CASE WHEN excluded.name <> '' AND excluded.last_seen_at >= chat_area_member_daily_stats.last_seen_at THEN excluded.name ELSE chat_area_member_daily_stats.name END"),
					"last_seen_at": gorm.Expr("CASE WHEN excluded.last_seen_at >= chat_area_member_daily_stats.last_seen_at THEN excluded.last_seen_at ELSE chat_area_member_daily_stats.last_seen_at END"),
				}),
			}).CreateInBatches(memberRows, 300).Error; err != nil {
				return err
			}
		}
		wordRows := values(words)
		sortWords(wordRows)
		if len(wordRows) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "chat_area_id"}, {Name: "date"}, {Name: "word"}},
			DoUpdates: clause.Assignments(map[string]any{"count": gorm.Expr("chat_area_word_daily_stats.count + excluded.count")}),
		}).CreateInBatches(wordRows, 300).Error
	})
}

func (d *DAO) Days(ctx context.Context, area, start, end string) ([]modules.Day, error) {
	rows := []modules.Day{}
	err := d.db.WithContext(ctx).Where("chat_area_id = ? AND date BETWEEN ? AND ?", area, start, end).Find(&rows).Error
	return rows, err
}

func (d *DAO) Members(ctx context.Context, area, start, end string) ([]modules.Member, error) {
	rows := []modules.Member{}
	err := d.db.WithContext(ctx).Raw(`
		SELECT ranked.user_id, ranked.messages, COALESCE((
			SELECT name FROM chat_area_member_daily_stats AS names
			WHERE names.chat_area_id = ? AND names.user_id = ranked.user_id AND names.name <> ''
			ORDER BY names.last_seen_at DESC LIMIT 1
		), '') AS name
		FROM (
			SELECT user_id, SUM(messages) AS messages FROM chat_area_member_daily_stats
			WHERE chat_area_id = ? AND date BETWEEN ? AND ?
			GROUP BY user_id ORDER BY messages DESC, user_id ASC LIMIT 10
		) AS ranked ORDER BY ranked.messages DESC, ranked.user_id ASC`, area, area, start, end).Scan(&rows).Error
	return rows, err
}

func (d *DAO) Words(ctx context.Context, area, start, end string) ([]modules.Word, error) {
	rows := []modules.Word{}
	err := d.db.WithContext(ctx).Model(&modules.WordDay{}).
		Select("word, SUM(count) AS count").Where("chat_area_id = ? AND date BETWEEN ? AND ?", area, start, end).
		Group("word").Having("SUM(count) >= 3").Order("count DESC, word ASC").Limit(80).Scan(&rows).Error
	return rows, err
}
