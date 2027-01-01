package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"JuanNiang-Neo/internal/agent/provider"
	memory "JuanNiang-Neo/internal/memory"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
	memservice "JuanNiang-Neo/internal/memory/service"
)

func TestParseFormationResultSubjectCompatibility(t *testing.T) {
	for _, subject := range []string{`610001`, `"610001"`} {
		t.Run(subject, func(t *testing.T) {
			result, err := parseFormationResult("```json\n" + `{"summary":"工作摘要","proposals":[{"action":"add","kind":"profile","content":"以后叫我阿岚","subject_user_id":` + subject + `,"source_refs":["m1"],"confidence":0.95}]}` + "\n```")
			if err != nil {
				t.Fatal(err)
			}
			if result.Summary != "工作摘要" || len(result.Proposals) != 1 {
				t.Fatalf("lost formation result: %+v", result)
			}
			p := result.Proposals[0]
			if p.SubjectUserID == nil || *p.SubjectUserID != 610001 || p.Content != "以后叫我阿岚" || len(p.SourceRefs) != 1 || p.SourceRefs[0] != "m1" {
				t.Fatalf("lost candidate evidence or subject: %+v", p)
			}
		})
	}
	result, err := parseFormationResult(`{"summary":"群内约定","proposals":[{"action":"add","kind":"group_culture","subject_user_id":null}]}`)
	if err != nil || result.Proposals[0].SubjectUserID != nil {
		t.Fatalf("group-level candidate gained a subject: %+v, %v", result, err)
	}
}

func TestParseFormationResultRejectsMalformedEnvelope(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `{"items":[{"summary":"不可误认为空结果","proposals":[]}]}`,
		`{"summary":"缺少候选"}`, `{"summary":null,"proposals":[]}`,
		`{"summary":"错误候选类型","proposals":null}`, `{"summary":"错误候选类型","proposals":{}}`,
		`{"summary":"","proposals":[{"subject_user_id":"oops"}]}`,
		`{"summary":"","proposals":[{"subject_user_id":610001.5}]}`,
		`{"summary":"","proposals":[{"subject_user_id":true}]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := parseFormationResult(raw); err == nil {
				t.Fatalf("invalid output must retry rather than advance the formation cursor: %s", raw)
			}
		})
	}
	if _, err := parseFormationResult(`{"summary":"没有新事实","proposals":[]}`); err != nil {
		t.Fatalf("valid noop was rejected: %v", err)
	}
}

func TestFormationPromptUsesCatalogAndSkipsFeedbackOnly(t *testing.T) {
	h, db := newDedupTestHago(t)
	pool, _ := db.DB()
	defer pool.Close()
	ctx := context.Background()
	d := memdao.NewDao(db)
	if err := d.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	svc := memservice.NewService(d, nil, nil, nil, memservice.Config{})
	h.MemoryV2 = &memory.Runtime{Service: svc}
	for _, area := range []string{"a", "b"} {
		item := modules.MemoryItem{Scope: modules.ScopeChatArea, ChatAreaID: area, Kind: modules.KindGroupCulture, FactKey: "meeting_time", Content: area + "例会十点"}
		if err := svc.AddMemory(ctx, true, item); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req provider.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		text := req.Messages[len(req.Messages)-1].Content
		if !strings.Contains(text, "existing_fact_slots") || !strings.Contains(text, "meeting_time") || !strings.Contains(text, "a例会十点") || strings.Contains(text, "b例会十点") {
			t.Errorf("catalog missing or crossed area: %s", text)
		}
		if strings.Contains(text, "先给结论") || strings.Contains(text, "最小例子") {
			t.Errorf("feedback polluted formation prompt: %s", text)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"summary":"例会改到十一点","proposals":[]}`}}}})
	}))
	defer srv.Close()
	h.Providers = provider.NewProviderGroup()
	h.Providers.AddProvider(provider.NewProvider(provider.ProviderConfig{ID: "test", Type: provider.ModelTypeText, Endpoint: srv.URL, Model: "test"}))
	feedback := "[CQ:at,qq=90001] 以后给我排障建议时，先给结论，再给必要步骤，最好附一个最小例子。"
	messages := []modules.WorkingMessage{{Role: "user", Source: "user", UserID: 1, Content: feedback, CreatedAt: time.Now()}, {Role: "user", Source: "user", UserID: 1, Content: feedback, ResponseFeedback: true}}
	if _, _, err := h.formMemoryV2(ctx, "a", "", messages); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("feedback-only evidence need not invoke LLM")
	}
	messages = append(messages, modules.WorkingMessage{Role: "user", Source: "user", UserID: 1, Content: "例会改到十一点"})
	if _, _, err := h.formMemoryV2(ctx, "a", "先给结论，再附最小例子", messages); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected exactly one real formation request: %d", calls)
	}
}
