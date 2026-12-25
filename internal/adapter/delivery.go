package adapter

import (
	"context"
	"errors"
	"strings"
)

// DeliveryStatus 区分明确失败与可能已写入 QQ 但未收到回执的发送，调用方不得重发 unknown。
func DeliveryStatus(messageID int64, err error) string {
	if err == nil {
		if messageID != 0 {
			return "sent"
		}
		return "unknown"
	}
	text := err.Error()
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || strings.Contains(text, "timeout") || strings.Contains(text, "write api request") || strings.Contains(text, "while waiting for api") || strings.Contains(text, "parse send_msg response") {
		return "unknown"
	}
	return "failed"
}
