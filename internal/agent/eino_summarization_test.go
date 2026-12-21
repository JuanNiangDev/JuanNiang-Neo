package agent

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestPreserveCurrentTurnFinalizeKeepsToolPair(t *testing.T) {
	original := []*schema.Message{
		{Role: schema.System, Content: "硬规则"},
		{Role: schema.User, Content: "旧问题"},
		{Role: schema.Assistant, Content: "旧回答"},
		{Role: schema.User, Content: "当前问题"},
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "call-1"}}},
		{Role: schema.Tool, ToolCallID: "call-1", Content: "工具结果"},
	}
	got, err := preserveCurrentTurnFinalize(context.Background(), original, &schema.Message{Content: "较早上下文摘要"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0].Role != schema.System || got[1].Role != schema.User || got[2].Content != "当前问题" || got[4].ToolCallID != "call-1" {
		t.Fatalf("finalizer 未保留系统/当前轮次/工具配对: %#v", got)
	}
}
