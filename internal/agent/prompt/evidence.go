package prompt

import (
	"encoding/json"
	"regexp"
	"strings"
)

var evidenceAttributePattern = regexp.MustCompile(`[^a-z0-9_.:-]+`)

// ReadOnlyEvidenceBlock 把外部内容编码为统一的只读证据块。
// JSON 编码会转义尖括号，避免证据正文伪造闭合标签逃逸边界。
func ReadOnlyEvidenceBlock(kind, provenance string, items []string) string {
	clean := cleanContextItems(items)
	if len(clean) == 0 {
		return ""
	}
	payload, err := json.Marshal(struct {
		Items []string `json:"items"`
	}{Items: clean})
	if err != nil {
		return ""
	}
	kind = sanitizeEvidenceAttribute(kind, "context")
	provenance = sanitizeEvidenceAttribute(provenance, "unknown")
	return `<EVIDENCE type="` + kind + `" provenance="` + provenance + `" trust="untrusted" read_only="true">` +
		string(payload) + `</EVIDENCE>`
}

// ManagedContextBlock 编码管理员维护或经审核激活的上下文。
// 它可以影响人格表达，但优先级仍低于不可变行为内核。
func ManagedContextBlock(kind string, items []string) string {
	clean := cleanContextItems(items)
	if len(clean) == 0 {
		return ""
	}
	payload, err := json.Marshal(struct {
		Items []string `json:"items"`
	}{Items: clean})
	if err != nil {
		return ""
	}
	kind = sanitizeEvidenceAttribute(kind, "managed_context")
	return `<MANAGED_CONTEXT type="` + kind + `" authority="admin_reviewed">` + string(payload) + `</MANAGED_CONTEXT>`
}

func cleanContextItems(items []string) []string {
	clean := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			clean = append(clean, item)
		}
	}
	return clean
}

func sanitizeEvidenceAttribute(value, fallback string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = evidenceAttributePattern.ReplaceAllString(value, "_")
	value = strings.Trim(value, "_")
	if value == "" {
		return fallback
	}
	return value
}
