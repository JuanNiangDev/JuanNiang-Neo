package agent

import "strings"

const memoryContextMarker = "{{JUANNIANG_MEMORY_CONTEXT}}"

func joinPromptParts(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			clean = append(clean, part)
		}
	}
	return strings.Join(clean, "\n\n")
}

// needsT2ICapability 只在请求明显涉及制图或代码排版时加载低频说明。
func needsT2ICapability(message string) bool {
	message = strings.ToLower(message)
	return containsAny(message,
		"生成图片", "做张图", "做一张图", "画一张", "海报", "贺卡", "欢迎图", "宣传图",
		"日历", "图表", "流程图", "思维导图", "表格", "代码", "sql", "html", "配置文件",
		"text_to_image", "render", "poster", "diagram", "chart")
}

// needsStickerCatalog 仅在用户明确谈到表情或贴纸时注入表情目录；普通情绪回应
// 由 send_sticker_by_keyword 的工具描述完成，不再每轮加载全部常用表情。
func needsStickerCatalog(message string) bool {
	message = strings.ToLower(message)
	return containsAny(message, "表情包", "发表情", "发个表情", "贴纸", "sticker", "斗图")
}

func containsAny(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}
