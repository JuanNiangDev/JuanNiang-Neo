package pluggin

import (
	"encoding/json"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

func TestNestedForwardContent(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	if err := L.DoString(`segments = {
		{type="node", data={user_id=123, nickname="日报", content={
			{type="text",data={text="项目原文"}},
			{type="image",data={file="https://example.org/card.png"}}
		}}},
		{type="node", data={id=456}}
	}`); err != nil {
		t.Fatal(err)
	}
	segs := luaTableToSegments(L, L.GetGlobal("segments").(*lua.LTable))
	got, err := json.Marshal(segs)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"type":"node","data":{"content":[{"type":"text","data":{"text":"项目原文"}},{"type":"image","data":{"file":"https://example.org/card.png"}}],"nickname":"日报","user_id":123}},{"type":"node","data":{"id":456}}]`
	if string(got) != want {
		t.Fatalf("unexpected nested segments: %s", got)
	}
}
