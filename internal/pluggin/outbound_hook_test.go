package pluggin

import (
	"testing"

	"JuanNiang-Neo/internal/adapter"

	lua "github.com/yuin/gopher-lua"
)

func TestOutboundMessageHookAndAntiLoop(t *testing.T) {
	pe, adp := newMiniTestEngine(t, nil)

	srcL := loadMiniPlugin(t, pe, "repo-intro", `
local jn = require("jn")
self_hits = 0
function on_outbound_message(ev)
    self_hits = self_hits + 1
end
function on_message(event)
    jn.onebot11.send_group_msg(903124989, {
        { type = "text", data = { text = "repo summary" } },
        { type = "image", data = { file = "https://example.com/card.png" } },
    }, 555666)
    jn.onebot11.send_group_forward_msg_sync(903124989, {
        { user_id = 1000, nickname = "Bot", content = { { type = "text", data = { text = "node-1" } } } },
    })
    return false, nil
end
`)

	relayL := loadMiniPlugin(t, pe, "group-relay", `
local jn = require("jn")
captured_count = 0
kinds = {}
function on_outbound_message(ev)
    captured_count = captured_count + 1
    kinds[ev.send_kind] = ev
    if ev.source_plugin == "repo-intro" and ev.send_kind == "msg" then
        jn.onebot11.send_group_msg(1092057405, ev.raw_message)
    end
end
`)

	srcP := pe.pluginByName("repo-intro")
	relayP := pe.pluginByName("group-relay")
	srcP.Manifest.Permissions = []string{"onebot11"}
	relayP.Manifest.Permissions = []string{"onebot11"}

	runOnMessage(t, pe, srcL, 903124989, 2001, "https://github.com/a/b", "9001")

	waitFor(t, func() bool {
		adp.mu.Lock()
		gLen := len(adp.groups)
		adp.mu.Unlock()
		relayP.stateMu.Lock()
		cnt := int(lua.LVAsNumber(relayL.GetGlobal("captured_count")))
		relayP.stateMu.Unlock()
		return gLen == 3 && cnt == 2
	})

	relayP.stateMu.Lock()
	kindsTbl := relayL.GetGlobal("kinds").(*lua.LTable)
	msgEv, okMsg := kindsTbl.RawGetString("msg").(*lua.LTable)
	fwdEv, okFwd := kindsTbl.RawGetString("forward").(*lua.LTable)
	if !okMsg || !okFwd {
		relayP.stateMu.Unlock()
		t.Fatalf("应同时捕获 msg(%v) 与 forward(%v)", okMsg, okFwd)
	}
	gotSrc := lua.LVAsString(msgEv.RawGetString("source_plugin"))
	gotReply := lua.LVAsBool(msgEv.RawGetString("is_reply"))
	gotReplyTo := lua.LVAsString(msgEv.RawGetString("reply_to"))
	gotSegLen := msgEv.RawGetString("message").(*lua.LTable).Len()
	gotNodesLen := fwdEv.RawGetString("nodes").(*lua.LTable).Len()
	relayP.stateMu.Unlock()

	if gotSrc != "repo-intro" {
		t.Fatalf("source_plugin 应为 repo-intro，实际 %q", gotSrc)
	}
	if !gotReply || gotReplyTo != "555666" || gotSegLen != 3 {
		t.Fatalf("msg 事件字段不符: is_reply=%v reply_to=%q segLen=%d", gotReply, gotReplyTo, gotSegLen)
	}
	if gotNodesLen != 1 {
		t.Fatalf("forward 事件 nodes 长度应为 1，实际 %d", gotNodesLen)
	}

	// 验证不会产生跨插件死循环（总共仅发出 3 条群消息），且 repo-intro 绝不会收到自身发出的 2 条消息。
	waitFor(t, func() bool {
		srcP.stateMu.Lock()
		defer srcP.stateMu.Unlock()
		return int(lua.LVAsNumber(srcL.GetGlobal("self_hits"))) == 1
	})
	adp.mu.Lock()
	finalGroups := len(adp.groups)
	adp.mu.Unlock()
	if finalGroups != 3 {
		t.Fatalf("总群发送次数应保持 3（不能自循环），实际 %d", finalGroups)
	}
}

func TestOutboundHookFieldsAndCommandReply(t *testing.T) {
	pe, _ := newMiniTestEngine(t, nil)

	loadMiniPlugin(t, pe, "cmdsrc", `
local jn = require("jn")
jn.command.register("pinghook", function(args, ev)
    return true, "pong-from-cmd"
end, { description = "test outbound hook on command reply" })
`)
	pe.pluginByName("cmdsrc").Manifest.Permissions = []string{"onebot11"}

	obsL := loadMiniPlugin(t, pe, "observer", `
saw = {}
function on_outbound_message(ev)
    saw[#saw + 1] = ev
end
`)
	obsP := pe.pluginByName("observer")
	obsP.Manifest.Permissions = []string{"onebot11"}

	// 无 onebot11 权限的插件不应收到 on_outbound_message
	noPermP := &LoadedPlugin{
		Manifest: Manifest{Name: "noperm", Permissions: []string{"cache"}},
		State:    lua.NewState(),
	}
	if err := noPermP.State.DoString(`hits = 0; function on_outbound_message(ev) hits = hits + 1 end`); err != nil {
		t.Fatal(err)
	}
	pe.mu.Lock()
	pe.plugins["noperm"] = noPermP
	pe.mu.Unlock()
	t.Cleanup(func() {
		pe.mu.Lock()
		delete(pe.plugins, "noperm")
		pe.mu.Unlock()
		noPermP.close()
	})

	// 触发命令回复
	pe.Dispatch(adapter.Event{
		PostType: "message",
		Message: &adapter.MessageEvent{
			MessageType: "group",
			GroupID:     903124989,
			UserID:      2001,
			MessageID:   8801,
			RawMessage:  "/pinghook",
		},
	})

	// 再同步触发一次带 reply_to 的 send_group_msg_sync，验证精确字段
	srcP := pe.pluginByName("cmdsrc")
	srcP.stateMu.Lock()
	err := srcP.State.DoString(`require("jn").onebot11.send_group_msg_sync(903124989, "hi reply", 777888)`)
	srcP.stateMu.Unlock()
	if err != nil {
		t.Fatalf("send_group_msg_sync 失败: %v", err)
	}

	waitFor(t, func() bool {
		obsP.stateMu.Lock()
		defer obsP.stateMu.Unlock()
		tbl := obsL.GetGlobal("saw").(*lua.LTable)
		return tbl.Len() == 2
	})

	obsP.stateMu.Lock()
	sawTbl := obsL.GetGlobal("saw").(*lua.LTable)
	var foundCmd, foundReply bool
	for i := 1; i <= sawTbl.Len(); i++ {
		ev := sawTbl.RawGetInt(i).(*lua.LTable)
		raw := lua.LVAsString(ev.RawGetString("raw_message"))
		isReply := lua.LVAsBool(ev.RawGetString("is_reply"))
		replyTo := lua.LVAsString(ev.RawGetString("reply_to"))
		if raw == "pong-from-cmd" {
			foundCmd = true
		}
		if isReply && replyTo == "777888" {
			foundReply = true
		}
	}
	obsP.stateMu.Unlock()

	if !foundCmd {
		t.Fatal("未捕获命令回复 pong-from-cmd")
	}
	if !foundReply {
		t.Fatal("未捕获 reply_to=777888 的出站回复")
	}

	noPermP.stateMu.Lock()
	noPermHits := int(lua.LVAsNumber(noPermP.State.GetGlobal("hits")))
	noPermP.stateMu.Unlock()
	if noPermHits != 0 {
		t.Fatalf("无 onebot11 权限的插件不应收到 on_outbound_message，实际 %d", noPermHits)
	}
}

func TestForwardNodesAcceptStringAndNumberID(t *testing.T) {
	pe, _ := newMiniTestEngine(t, nil)

	srcL := loadMiniPlugin(t, pe, "fwdsrc", `
local jn = require("jn")
function send_both()
    return jn.onebot11.send_group_forward_msg_sync(903124989, {
        { id = "9223372036854775001" },
        { id = 42 },
        { id = "not-a-number", user_id = 1000, nickname = "Bot", content = "fallback" },
    })
end
`)
	obsL := loadMiniPlugin(t, pe, "fwdobs", `
got_nodes = nil
function on_outbound_message(ev)
    if ev.send_kind == "forward" then
        got_nodes = ev.nodes
    end
end
`)
	pe.pluginByName("fwdsrc").Manifest.Permissions = []string{"onebot11"}
	pe.pluginByName("fwdobs").Manifest.Permissions = []string{"onebot11"}

	srcP := pe.pluginByName("fwdsrc")
	obsP := pe.pluginByName("fwdobs")

	srcP.stateMu.Lock()
	err := srcL.DoString(`assert(send_both())`)
	srcP.stateMu.Unlock()
	if err != nil {
		t.Fatalf("send_both 失败: %v", err)
	}

	waitFor(t, func() bool {
		obsP.stateMu.Lock()
		defer obsP.stateMu.Unlock()
		return obsL.GetGlobal("got_nodes") != lua.LNil
	})

	obsP.stateMu.Lock()
	nodesTbl := obsL.GetGlobal("got_nodes").(*lua.LTable)
	id1 := lua.LVAsString(nodesTbl.RawGetInt(1).(*lua.LTable).RawGetString("id"))
	id2 := lua.LVAsString(nodesTbl.RawGetInt(2).(*lua.LTable).RawGetString("id"))
	id3 := nodesTbl.RawGetInt(3).(*lua.LTable).RawGetString("id")
	obsP.stateMu.Unlock()

	if id1 != "9223372036854775001" {
		t.Fatalf("19位字符串引用 ID 精度应完整保留，实际 %q", id1)
	}
	if id2 != "42" {
		t.Fatalf("数字引用 ID 应解析为 42，实际 %q", id2)
	}
	if id3 != lua.LNil {
		t.Fatalf("非法引用 ID 应被忽略，实际 %v", id3)
	}
}

func TestNoticeGroupRecallPassesStringMessageID(t *testing.T) {
	pe, _ := newMiniTestEngine(t, nil)
	L := loadMiniPlugin(t, pe, "recallwatch", `
got_notice = ""
got_gid = 0
got_mid = ""
function on_notice(ev)
    got_notice = ev.notice_type or ""
    got_gid = ev.group_id or 0
    got_mid = ev.message_id or ""
    return false
end
`)
	p := pe.pluginByName("recallwatch")

	res := pe.Dispatch(adapter.Event{
		PostType: "notice",
		Notice: &adapter.NoticeEvent{
			NoticeType: "group_recall",
			GroupID:    903124989,
			UserID:     2001,
			OperatorID: 2002,
			MessageID:  9223372036854775123,
		},
	})
	if res.Consumed {
		t.Fatal("on_notice 返回 false 时不应消费事件")
	}

	p.stateMu.Lock()
	gotNotice := lua.LVAsString(L.GetGlobal("got_notice"))
	gotGID := int64(lua.LVAsNumber(L.GetGlobal("got_gid")))
	gotMID := lua.LVAsString(L.GetGlobal("got_mid"))
	p.stateMu.Unlock()

	if gotNotice != "group_recall" || gotGID != 903124989 || gotMID != "9223372036854775123" {
		t.Fatalf("group_recall 字段透传异常: notice=%q gid=%d mid=%q", gotNotice, gotGID, gotMID)
	}
}
