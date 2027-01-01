package dao

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"JuanNiang-Neo/internal/memory/modules"
)

func (d *Dao) GetMigrationStatus(ctx context.Context) (modules.MigrationStatus, error) {
	status := modules.MigrationStatus{}
	var last modules.MemoryMigrationRun
	if err := d.db.WithContext(ctx).Order("started_at DESC").First(&last).Error; err == nil {
		status.LastRun = &last
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return status, err
	}
	counts := []struct {
		query *gorm.DB
		dest  *int64
	}{
		{d.db.WithContext(ctx).Model(&modules.MemoryItem{}).Where("kind = ?", modules.KindLegacySummary), &status.ImportedLegacySummaries},
		{d.db.WithContext(ctx).Model(&modules.AgentPersonaItem{}).Where("source LIKE ?", "legacy:%"), &status.ImportedStyleCandidates},
		{d.db.WithContext(ctx).Model(&modules.MemoryFormationJob{}).Where("status = ?", modules.JobPending), &status.PendingFormation},
		{d.db.WithContext(ctx).Model(&modules.MemoryFormationJob{}).Where("status = ?", modules.JobRunning), &status.RunningFormation},
		{d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("status = ?", modules.JobPending), &status.PendingOutbox},
		{d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("status = ?", modules.JobRunning), &status.RunningOutbox},
		{d.db.WithContext(ctx).Model(&modules.MemoryIndexOutbox{}).Where("status = ?", modules.JobFailed), &status.FailedOutbox},
	}
	for _, count := range counts {
		if err := count.query.Count(count.dest).Error; err != nil {
			return status, err
		}
	}
	return status, nil
}
