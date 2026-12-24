package service

import (
	"context"
	"sort"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"JuanNiang-Neo/internal/api/dto"
	"JuanNiang-Neo/internal/memory/modules"
	"JuanNiang-Neo/internal/pluggin"
)

type pluginPolicyView struct {
	PPID        string                      `json:"plugin_ppid"`
	Name        string                      `json:"name"`
	Description string                      `json:"description"`
	Version     string                      `json:"version"`
	Active      bool                        `json:"is_active"`
	Installed   bool                        `json:"installed"`
	Manifest    pluggin.PluginMemoryConfig  `json:"manifest"`
	Override    *modules.PluginMemoryPolicy `json:"override,omitempty"`
	Current     pluggin.PluginMemoryConfig  `json:"current"`
	Source      string                      `json:"policy_source"`
}

// ListPluginMemoryCatalog 以稳定 PPID 合并插件目录与留存策略，覆盖停用和已卸载插件。
func (s *Service) ListPluginMemoryCatalog(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	overrides, err := s.MemoryV2.Service.ListPluginPolicies(ctx)
	if err != nil {
		areaResponse(c, nil, err)
		return
	}
	byID := make(map[string]pluginPolicyView)
	if s.PluginEngine != nil {
		for _, entry := range s.PluginEngine.ListMaps() {
			ppid, _ := entry["ppid"].(string)
			if ppid == "" {
				continue
			}
			manifest, _ := entry["memory"].(pluggin.PluginMemoryConfig)
			name, _ := entry["name"].(string)
			desc, _ := entry["description"].(string)
			version, _ := entry["version"].(string)
			active, _ := entry["is_active"].(bool)
			byID[ppid] = pluginPolicyView{PPID: ppid, Name: name, Description: desc, Version: version,
				Active: active, Installed: true, Manifest: manifest, Current: manifest, Source: "manifest"}
		}
	}
	for _, policy := range overrides {
		entry, ok := byID[policy.PluginPPID]
		if !ok {
			entry = pluginPolicyView{PPID: policy.PluginPPID, Name: policy.PluginPPID, Manifest: pluggin.PluginMemoryConfig{Output: "working", LongTerm: "explicit"}}
		}
		entry.Override = &policy
		entry.Source = "override"
		entry.Current = entry.Manifest
		if policy.Output == "none" {
			entry.Current.Output = "none"
		}
		if policy.LongTerm == "explicit" {
			entry.Current.LongTerm = "explicit"
		}
		byID[policy.PluginPPID] = entry
	}
	result := make([]pluginPolicyView, 0, len(byID))
	for _, entry := range byID {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].PPID < result[j].PPID
		}
		return result[i].Name < result[j].Name
	})
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, result))
}
