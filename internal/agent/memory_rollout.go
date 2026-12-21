package agent

import (
	"context"
	"hash/fnv"
	"os"
	"strconv"
	"strings"
	"time"

	"JuanNiang-Neo/internal/memory/modules"
)

// memoryRolloutConfig 控制 V1/V2 双写、shadow recall 与 ChatArea 灰度。
// allowlist 始终优先于百分比；百分比使用稳定哈希，重启不会重新洗牌。
type memoryRolloutConfig struct {
	enabled        bool
	shadow         bool
	v1WriteEnabled bool
	percent        uint32
	allowlist      map[string]struct{}
}

func defaultMemoryRolloutConfig() memoryRolloutConfig {
	return memoryRolloutConfig{
		enabled:        true,
		v1WriteEnabled: true,
		percent:        100,
		allowlist:      make(map[string]struct{}),
	}
}

func loadMemoryRolloutConfig() memoryRolloutConfig {
	return parseMemoryRolloutConfig(os.Getenv)
}

func parseMemoryRolloutConfig(getenv func(string) string) memoryRolloutConfig {
	conf := defaultMemoryRolloutConfig()
	conf.enabled = envBool(getenv("MEMORY_V2_ENABLED"), conf.enabled)
	conf.shadow = envBool(getenv("MEMORY_V2_SHADOW"), false)
	conf.v1WriteEnabled = envBool(getenv("MEMORY_V1_WRITE_ENABLED"), conf.v1WriteEnabled)
	if raw := strings.TrimSpace(getenv("MEMORY_V2_PERCENT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			if n < 0 {
				n = 0
			}
			if n > 100 {
				n = 100
			}
			conf.percent = uint32(n)
		}
	}
	for _, areaID := range strings.Split(getenv("MEMORY_V2_ALLOWLIST"), ",") {
		if areaID = strings.TrimSpace(areaID); areaID != "" {
			conf.allowlist[areaID] = struct{}{}
		}
	}
	return conf
}

func envBool(raw string, fallback bool) bool {
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	value, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return value
}

func (c memoryRolloutConfig) active(areaID string) bool {
	if !c.enabled || areaID == "" {
		return false
	}
	if _, ok := c.allowlist[areaID]; ok {
		return true
	}
	if c.percent >= 100 {
		return true
	}
	if c.percent == 0 {
		return false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(areaID))
	return h.Sum32()%100 < c.percent
}

func (c memoryRolloutConfig) observe(areaID string) bool {
	return c.enabled && (c.shadow || c.active(areaID))
}

func (h *HagoCenter) memoryV2Active(areaID string) bool {
	return h != nil && h.MemoryV2 != nil && h.memoryRollout.active(areaID)
}

func (h *HagoCenter) memoryV2Observe(areaID string) bool {
	return h != nil && h.MemoryV2 != nil && h.memoryRollout.observe(areaID)
}

func (h *HagoCenter) legacyMemoryWritesEnabled() bool {
	return h != nil && h.memoryRollout.v1WriteEnabled
}

// shadowMemoryRecall 对未灰度 ChatArea 执行只读 V2 recall，并记录与 V1 的内容差异。
// 它不向任何 LLM 注入 V2 结果，也不影响正常回复降级链。
func (h *HagoCenter) shadowMemoryRecall(ctx context.Context, areaID, query string, legacy []string) {
	if h == nil || h.MemoryV2 == nil || !h.memoryRollout.shadow || h.memoryRollout.active(areaID) {
		return
	}
	shadowCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	bundle, err := h.MemoryV2.Service.Recall(shadowCtx, modules.RecallRequest{
		ChatAreaID:  areaID,
		Query:       query,
		Consumer:    modules.ConsumerAgent,
		TokenBudget: 800,
		Timeout:     700 * time.Millisecond,
	})
	if err != nil {
		log.Warn("Memory V2 shadow recall 失败", "area_id", areaID, "err", err)
		return
	}
	v2 := make(map[string]struct{}, len(bundle.Items))
	for _, item := range bundle.Items {
		v2[strings.TrimSpace(item.Content)] = struct{}{}
	}
	v1 := make(map[string]struct{}, len(legacy))
	for _, content := range legacy {
		v1[strings.TrimSpace(content)] = struct{}{}
	}
	onlyV1, onlyV2 := 0, 0
	for content := range v1 {
		if _, ok := v2[content]; !ok {
			onlyV1++
		}
	}
	for content := range v2 {
		if _, ok := v1[content]; !ok {
			onlyV2++
		}
	}
	log.Info("Memory V2 shadow recall 差异", "area_id", areaID, "v1_hits", len(v1), "v2_hits", len(v2), "only_v1", onlyV1, "only_v2", onlyV2)
}
