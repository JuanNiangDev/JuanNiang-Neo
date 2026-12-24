package dao

import (
	"context"

	"JuanNiang-Neo/internal/memory/modules"
)

// PluginDerivedMemoryIDs 从证据链识别插件派生条目，兼容旧版本未填条目 PPID
// 和多个插件共同支持的记忆。调用方不能只依赖条目上的单一来源字段。
func (d *Dao) PluginDerivedMemoryIDs(ctx context.Context, area string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var result []string
	err := d.db.WithContext(ctx).Table("memory_sources ms").
		Joins("JOIN memory_items mi ON mi.id = ms.memory_item_id").
		Where("mi.scope = ? AND mi.chat_area_id = ? AND mi.deleted_at IS NULL", modules.ScopeChatArea, area).
		Where("ms.memory_item_id IN ?", ids).
		Where("ms.source_type = ? OR COALESCE(ms.plugin_ppid, '') <> '' OR ms.plugin_execution_id IS NOT NULL", "plugin").
		Distinct().Pluck("ms.memory_item_id", &result).Error
	return result, err
}
