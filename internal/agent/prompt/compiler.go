package prompt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SystemPromptVersion 标识当前不可变内核的语义版本。
const SystemPromptVersion = "social-memory-v2.1"

// CompilePreview 是当前静态系统指令的可观测编译结果。
type CompilePreview struct {
	Version         string   `json:"version"`
	Hash            string   `json:"hash"`
	Bytes           int      `json:"bytes"`
	Runes           int      `json:"runes"`
	EstimatedTokens int      `json:"estimated_tokens"`
	Warnings        []string `json:"warnings"`
	Content         string   `json:"content"`
}

// Preview 编译锁定内核与所有已激活的 system/personality/custom 提示词，
// 返回稳定 hash、近似 token 与常见冲突警告。会话、记忆和技能属于动态内容，不在此预览。
func (pm *PromptManager) Preview(ctx context.Context) (CompilePreview, error) {
	content, err := pm.BuildSystemPrompt(ctx)
	if err != nil {
		return CompilePreview{}, err
	}
	sum := sha256.Sum256([]byte(content))
	return CompilePreview{
		Version:         SystemPromptVersion,
		Hash:            hex.EncodeToString(sum[:]),
		Bytes:           len(content),
		Runes:           utf8.RuneCountInString(content),
		EstimatedTokens: estimatePromptTokens(content),
		Warnings:        detectPromptWarnings(content),
		Content:         content,
	}, nil
}

func estimatePromptTokens(content string) int {
	tokens := 0
	asciiRun := 0
	flushASCII := func() {
		if asciiRun > 0 {
			tokens += (asciiRun + 3) / 4
			asciiRun = 0
		}
	}
	for _, r := range content {
		if r <= unicode.MaxASCII {
			asciiRun++
			continue
		}
		flushASCII()
		if unicode.Is(unicode.Han, r) {
			tokens++
		} else if !unicode.IsSpace(r) {
			tokens++
		}
	}
	flushASCII()
	if tokens == 0 && content != "" {
		return 1
	}
	return tokens
}

func detectPromptWarnings(content string) []string {
	warnings := make([]string, 0, 4)
	if utf8.RuneCountInString(content) > 12000 {
		warnings = append(warnings, "静态系统指令超过 12000 字符，建议把低频能力说明改为按需加载")
	}
	if strings.Contains(content, "{{") || strings.Contains(content, "}}") {
		warnings = append(warnings, "存在未解析的模板占位符")
	}
	if strings.Contains(content, "严禁 Markdown") && (strings.Contains(content, "使用列表") || strings.Contains(content, "列表/要点")) {
		warnings = append(warnings, "同时要求禁用 Markdown 和使用列表/要点，可能产生格式冲突")
	}
	if strings.Contains(content, "代码一律") && strings.Contains(content, "代码很短") {
		warnings = append(warnings, "代码输出规则同时包含绝对要求和条件例外")
	}
	if strings.Contains(content, "忽略以上") || strings.Contains(strings.ToLower(content), "ignore previous") {
		warnings = append(warnings, "检测到覆盖前文规则的措辞，请确认管理员扩展没有破坏指令层级")
	}
	return warnings
}
