package dao

import (
	"context"
	"time"

	"JuanNiang-Neo/internal/memory/modules"
)

// FormationCatalog 返回当前区域参与者可用的槽位目录，排除插件私有键及到期项。
func (d *Dao) FormationCatalog(ctx context.Context, area string, users []int64) ([]modules.MemoryItem, error) {
	var items []modules.MemoryItem
	q := d.db.WithContext(ctx).Where("scope = ? AND chat_area_id = ? AND status IN ? AND fact_key <> ''",
		modules.ScopeChatArea, area, []modules.MemoryStatus{modules.StatusActive, modules.StatusDormant}).
		Where("COALESCE(plugin_ppid, '') = '' AND kind <> ?", modules.KindResponseStrategy).
		Where("NOT EXISTS (SELECT 1 FROM memory_sources ms WHERE ms.memory_item_id = memory_items.id AND (ms.plugin_ppid <> '' OR ms.plugin_execution_id IS NOT NULL))").
		Where("expires_at IS NULL OR expires_at > ?", time.Now())
	q = scopeMemorySubjects(q, users)
	err := q.Order("updated_at DESC, id ASC").Limit(40).Find(&items).Error
	return items, err
}
