package agent

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// preserveCurrentTurnFinalize 保留系统规则和最后一段用户轮次。最后一个 user
// 之后的 assistant tool-call / tool-result 会成对原样保留，较早上下文只留下
// 运行摘要；该摘要不会写入 Memory V2。
func preserveCurrentTurnFinalize(_ context.Context, original []*schema.Message, summary *schema.Message) ([]*schema.Message, error) {
	result := make([]*schema.Message, 0, len(original)+1)
	for _, message := range original {
		if message != nil && message.Role == schema.System {
			result = append(result, message)
		}
	}
	if summary != nil && strings.TrimSpace(summary.Content) != "" {
		result = append(result, &schema.Message{
			Role:    schema.User,
			Content: "<RUNTIME_SUMMARY read_only=\"true\">\n" + strings.TrimSpace(summary.Content) + "\n</RUNTIME_SUMMARY>",
		})
	}
	start := -1
	for i := len(original) - 1; i >= 0; i-- {
		if original[i] != nil && original[i].Role == schema.User {
			start = i
			break
		}
	}
	if start < 0 {
		start = len(original) - 8
		if start < 0 {
			start = 0
		}
	}
	for _, message := range original[start:] {
		if message != nil && message.Role != schema.System {
			result = append(result, message)
		}
	}
	return result, nil
}
