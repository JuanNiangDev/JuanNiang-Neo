package service

import (
	"regexp"
	"strings"

	"JuanNiang-Neo/internal/adapter"
)

// secretText 在截断前检查整段内容，避免泄露敏感字段周围的文字。
var secretText = regexp.MustCompile(`(?i)(password|passwd|密码|token|cookie|authorization|secret|api[_ -]?key|access[_ -]?key|验证码|动态码|口令|otp|银行卡|身份证|支付密码|经纬度|精确位置)["'：:\s=]+\S+|\bbearer\s+\S+|\bsk-[a-z0-9_-]{12,}|\beyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]+\b|-----BEGIN [A-Z ]*PRIVATE KEY-----|(?:\d[ -]?){16,19}`)
var links = regexp.MustCompile(`(?i)(?:https?://|base64://|file://|imgs://|stk://|data:)[^\s"<>,，。\]]+`)
var pathText = regexp.MustCompile(`(?:[A-Za-z]:[\\/]|/(?:home|tmp|var|mnt|Users|root|data|app|storage|sdcard)/)[^\s"<>,，。\]]+`)

// SensitiveText 判断文本是否只应保留审计元数据。
func SensitiveText(raw string) bool { return secretText.MatchString(raw) }

// CleanText 清理审计文本。空正文表示仅保留元数据。
func CleanText(raw string, limit int) string {
	if SensitiveText(raw) {
		return ""
	}
	if adapter.HasCQCode(raw) {
		raw = MessageText(adapter.ParseCQCodes(raw))
	}
	raw = links.ReplaceAllString(raw, "[链接]")
	raw = pathText.ReplaceAllString(raw, "[路径]")
	return truncate(strings.TrimSpace(raw), limit)
}

// MessageText 只读取可见文字和白名单媒体类型。
func MessageText(message any) string {
	switch msg := message.(type) {
	case string:
		return msg
	case []adapter.Segment:
		var out strings.Builder
		for _, segment := range msg {
			switch segment.Type {
			case "text":
				if value, ok := segment.Data["text"].(string); ok {
					out.WriteString(value)
				}
			case "image":
				out.WriteString("[图片]")
			case "face", "mface":
				out.WriteString("[表情]")
			case "forward":
				out.WriteString("[合并转发]")
			case "record":
				out.WriteString("[语音]")
			case "video":
				out.WriteString("[视频]")
			case "file":
				out.WriteString("[文件]")
			case "at":
				out.WriteString("[提及]")
			case "reply":
				out.WriteString("[引用]")
			}
		}
		return out.String()
	default:
		return ""
	}
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
