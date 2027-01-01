package dao

import (
	"context"

	"gorm.io/gorm"

	"JuanNiang-Neo/internal/memory/modules"
)

func (d *Dao) GetPersona(ctx context.Context, id string) (*modules.AgentPersonaItem, error) {
	var item modules.AgentPersonaItem
	err := d.db.WithContext(ctx).Where("id = ? AND layer IN ?", id, []string{"learned_style", "autobiographical"}).First(&item).Error
	return &item, err
}

func (d *Dao) DeletePersona(ctx context.Context, id string) error {
	result := d.db.WithContext(ctx).Where("id = ? AND layer IN ?", id, []string{"learned_style", "autobiographical"}).Delete(&modules.AgentPersonaItem{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (d *Dao) CountMemory(ctx context.Context) (int64, error) {
	var n int64
	err := d.db.WithContext(ctx).Model(&modules.MemoryItem{}).Count(&n).Error
	return n, err
}
