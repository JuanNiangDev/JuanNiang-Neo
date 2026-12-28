package pluggin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"JuanNiang-Neo/internal/adapter"

	lua "github.com/yuin/gopher-lua"
)

type forwardCapture struct {
	SendAdapter
	nodes []adapter.ForwardNode
}

func (f *forwardCapture) SendGroupForwardMsg(_ int64, nodes []adapter.ForwardNode) (int64, error) {
	f.nodes = nodes
	return 1, nil
}

func TestNestedForwardContent(t *testing.T) {
	capture := &forwardCapture{}
	pe := &PluginEngine{adapter: capture, basePath: t.TempDir()}
	dir := filepath.Join(pe.basePath, "test", "img")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	L := lua.NewState()
	defer L.Close()
	pe.injectOneBot11(L, "test")
	if err := L.DoString(`local segments = {
		{type="node", data={user_id=123, nickname="日报", content={
			{type="text",data={text="项目原文"}},
			{type="image",data={file="https://example.org/card.png"}}
		}}},
		{type="node", data={id=456}},
		{type="node", data={content={{type="node", data={content={
			{type="image",data={file="img/photo.png"}},
			{type="image",data={file="imgs://asset"}},
			{type="image",data={file="stk://smile"}},
			{type="image",data={file="base64://YWJj"}}
		}}}}}}
	}
	assert(onebot11.send_group_forward_msg_sync(123, {{user_id=123, nickname="日报", content=segments}}))`); err != nil {
		t.Fatal(err)
	}
	segs := capture.nodes[0].Content.([]adapter.Segment)
	inner := segs[2].Data["content"].([]adapter.Segment)[0].Data["content"].([]adapter.Segment)
	for i, want := range []string{"base64://cG5n", "imgs://asset", "stk://smile", "base64://YWJj"} {
		if got := inner[i].Data["file"]; got != want {
			t.Errorf("image %d: got %v, want %s", i, got, want)
		}
	}
	got, err := json.Marshal(segs[:2])
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"type":"node","data":{"content":[{"type":"text","data":{"text":"项目原文"}},{"type":"image","data":{"file":"https://example.org/card.png"}}],"nickname":"日报","user_id":123}},{"type":"node","data":{"id":456}}]`
	if string(got) != want {
		t.Fatalf("unexpected nested segments: %s", got)
	}
}
