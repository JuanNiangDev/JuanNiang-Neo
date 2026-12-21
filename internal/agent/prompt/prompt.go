package prompt

import (
	"context"
	"crypto/rand"
	"strings"
	"sync"

	"JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/logging"
)

var log = logging.NewModule("prompt")

// PromptType 提示词类型。
type PromptType string

const (
	PromptTypeSystem      PromptType = "system"
	PromptTypePersonality PromptType = "personality"
	PromptTypeCustom      PromptType = "custom"
)

// SystemLockedPromptName 系统锁定提示词的名称（用于幂等种子）。
const SystemLockedPromptName = "__system_locked__"

// PromptManager 提示词管理器。
type PromptManager struct {
	dao *dao.PromptDAO

	// 静态提示词缓存（系统锁定 + system + personality + custom），
	// 避免每条消息都执行 4 次 DB 查询；提示词增删改时调用 Invalidate 失效。
	mu     sync.RWMutex
	cached string
	valid  bool
}

func NewPromptManager(dao *dao.PromptDAO) *PromptManager {
	return &PromptManager{dao: dao}
}

// BuildSystemPrompt 构建系统提示词，按优先级拼接：
//  1. SystemLocked (IsSystem=true)  最优先，强制拼接，不受 IsActive 影响
//  2. system 类型                    常规系统提示词
//  3. personality 类型               人格设定
//  4. custom 类型                    用户自定义补充
//
// 提示词内容直接拼接，不再进行模板渲染。
func (pm *PromptManager) BuildSystemPrompt(ctx context.Context) (string, error) {
	if pm == nil || pm.dao == nil {
		return SystemLockedPromptContent, nil
	}
	// 缓存命中直接返回
	pm.mu.RLock()
	if pm.valid {
		s := pm.cached
		pm.mu.RUnlock()
		return s, nil
	}
	pm.mu.RUnlock()

	var parts []string
	degraded := false

	// 1. 系统锁定提示词（最优先，确保始终生效）。数据库不可用、种子缺失或
	// 被误删时都回退到编译期内核，绝不能无安全基线运行。
	canonicalLockedFound := false
	locked, err := pm.dao.ListSystemLocked(ctx)
	if err != nil {
		log.Warn("加载系统锁定提示词失败，使用编译期安全内核", "err", err)
		parts = append(parts, SystemLockedPromptContent)
		degraded = true
	} else {
		for _, p := range locked {
			if strings.TrimSpace(p.Content) == "" {
				continue
			}
			parts = append(parts, p.Content)
			if p.Name == SystemLockedPromptName {
				canonicalLockedFound = true
			}
		}
		if !canonicalLockedFound {
			log.Warn("系统锁定提示词缺失，使用编译期安全内核")
			parts = append([]string{SystemLockedPromptContent}, parts...)
		}
	}

	// 2. 常规 system 提示词（跳过 IsSystem 的，避免与锁定组重复）
	systemPrompts, err := pm.dao.ListByType(ctx, models.PromptTypeSystem)
	if err != nil {
		log.Warn("加载可选 system 提示词失败，继续使用安全内核", "err", err)
		systemPrompts = nil
		degraded = true
	}
	for _, p := range systemPrompts {
		if p.IsSystem {
			continue
		}
		parts = append(parts, p.Content)
	}

	// 3. personality 提示词
	personalityPrompts, err := pm.dao.ListByType(ctx, models.PromptTypePersonality)
	if err != nil {
		log.Warn("加载人格提示词失败，继续使用安全内核", "err", err)
		personalityPrompts = nil
		degraded = true
	}
	for _, p := range personalityPrompts {
		if p.IsSystem {
			continue
		}
		parts = append(parts, p.Content)
	}

	// 4. custom 自定义提示词
	customPrompts, err := pm.dao.ListByType(ctx, models.PromptTypeCustom)
	if err != nil {
		log.Warn("加载自定义提示词失败，继续使用安全内核", "err", err)
		customPrompts = nil
		degraded = true
	}
	for _, p := range customPrompts {
		if p.IsSystem {
			continue
		}
		parts = append(parts, p.Content)
	}

	result := strings.Join(parts, "\n\n")
	// 临时数据库故障时不缓存降级结果，让下一轮有机会自动恢复可选提示词。
	if !degraded {
		pm.mu.Lock()
		pm.cached = result
		pm.valid = true
		pm.mu.Unlock()
	}
	return result, nil
}

// Invalidate 使静态提示词缓存失效（提示词增删改/启停后调用）。
func (pm *PromptManager) Invalidate() {
	if pm == nil {
		return
	}
	pm.mu.Lock()
	pm.valid = false
	pm.cached = ""
	pm.mu.Unlock()
}

// BuildFullContext 构建完整上下文 (system prompts + 长期记忆 + 技能记忆)。
// 工具感知交由 Eino ADK 的 tools 参数处理（每次模型调用自动携带工具 schema），
// 不再拼入提示词，节省 token 且避免与 tools 参数重复。
func (pm *PromptManager) BuildFullContext(ctx context.Context, longTermMemories []string, skillMemory string) (string, error) {
	systemPrompt, err := pm.BuildSystemPrompt(ctx)
	if err != nil {
		return "", err
	}

	var parts []string
	if systemPrompt != "" {
		parts = append(parts, systemPrompt)
	}

	if len(longTermMemories) > 0 {
		parts = append(parts, ReadOnlyEvidenceBlock("legacy_long_term_memory", "postgres_v1", longTermMemories))
	}

	if skillMemory != "" {
		parts = append(parts, ReadOnlyEvidenceBlock("legacy_skill_memory", "postgres_v1", []string{skillMemory}))
	}

	return strings.Join(parts, "\n\n"), nil
}

// BuildT2ICapabilityPrompt 构建当前轮次按需加载的制图说明。
func (pm *PromptManager) BuildT2ICapabilityPrompt() string {
	return injectT2IStyle(T2ICapabilityPrompt)
}

// GetByID 获取指定 Prompt。
func (pm *PromptManager) GetByID(ctx context.Context, id string) (*models.Prompt, error) {
	return pm.dao.GetByID(ctx, id)
}

// List 列出所有 Prompt。
func (pm *PromptManager) List(ctx context.Context) ([]models.Prompt, error) {
	return pm.dao.List(ctx)
}

// EnsureSystemPrompt 启动时幂等种子系统锁定提示词。若已存在则跳过。
func (pm *PromptManager) EnsureSystemPrompt(ctx context.Context) error {
	existing, err := pm.dao.GetByName(ctx, SystemLockedPromptName)
	if err == nil && existing != nil {
		// 已存在：若内容与代码中最新版本不一致，则覆盖更新（保持提示词与二进制同步）
		if existing.Content != SystemLockedPromptContent || !existing.IsSystem {
			existing.Content = SystemLockedPromptContent
			existing.IsSystem = true
			existing.IsActive = true
			existing.Type = models.PromptTypeSystem
			if err := pm.dao.Update(ctx, existing); err != nil {
				return err
			}
			pm.Invalidate()
			log.Info("系统锁定提示词已同步到最新版本", "id", existing.ID)
		}
		return nil
	}
	if err != nil && !strings.Contains(err.Error(), "not found") && !strings.Contains(err.Error(), "no rows") {
		// 其它错误才报警；record not found 走创建分支
		log.Warn("查询系统锁定提示词失败", "err", err)
	}

	p := &models.Prompt{
		ID:       newUUID(),
		Name:     SystemLockedPromptName,
		Content:  SystemLockedPromptContent,
		Type:     models.PromptTypeSystem,
		IsActive: true,
		IsSystem: true,
	}
	if err := pm.dao.Create(ctx, p); err != nil {
		return err
	}
	pm.Invalidate()
	log.Info("系统锁定提示词已创建", "id", p.ID)
	return nil
}

// newUUID 与 dao 包保持一致（避免循环依赖，本包单独生成）。
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return formatUUID(b)
}

func formatUUID(b []byte) string {
	return fmtHex(b[0:4]) + "-" + fmtHex(b[4:6]) + "-" + fmtHex(b[6:8]) + "-" + fmtHex(b[8:10]) + "-" + fmtHex(b[10:])
}

func fmtHex(b []byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hex[v>>4]
		out[i*2+1] = hex[v&0x0f]
	}
	return string(out)
}
