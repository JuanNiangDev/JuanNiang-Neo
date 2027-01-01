package groupmgr

import (
	"context"
	"errors"
	"strings"
	"testing"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/groupactivity"
)

type receiptAdapter struct {
	moderationAdapter
	deleteErr, banErr, sendErr error
	sent                       []string
}

func (a *receiptAdapter) DeleteMsg(int64) error                  { return a.deleteErr }
func (a *receiptAdapter) BanGroupMember(int64, int64, int) error { return a.banErr }
func (a *receiptAdapter) SendGroupMsg(_ int64, message any) (int64, error) {
	if a.sendErr != nil {
		return 0, a.sendErr
	}
	segments, _ := message.([]adapter.Segment)
	var text string
	for _, s := range segments {
		if s.Type == "text" {
			text += s.Data["text"].(string)
		}
	}
	a.sent = append(a.sent, text)
	return 999, nil
}
func TestManagementPartialSuccessAndActualDuration(t *testing.T) {
	m, d := newTestManager(t, nil)
	ctx := context.Background()
	cfg, _ := d.GetConfig(ctx)
	cfg.ViolationMuteSeconds = 75
	if err := d.UpdateConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := m.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	a := &receiptAdapter{moderationAdapter: m.adp, deleteErr: errors.New("recall expired")}
	m.adp = a
	var rows []groupactivity.Action
	m.SetActionRecorder(func(_ context.Context, a groupactivity.Action) { rows = append(rows, a) })
	_ = d.ViolationSet(ctx, 100, 200, 1, dao.ViolationMeta{})
	m.punish(ctx, groupEv(100, 200, "被处理内容不应出现在回执"), "广告违规", "ad", "keyword")
	if len(rows) != 3 || rows[0].Kind != "recall" || rows[0].Status != "failed" || rows[1].Status != "succeeded" || rows[1].Duration != 75 || rows[1].ViolationID == nil || rows[2].MessageID != 999 {
		t.Fatalf("partial receipts: %+v", rows)
	}
	if len(a.sent) != 1 || !strings.Contains(a.sent[0], "75 秒") || strings.Contains(a.sent[0], "30 分钟") {
		t.Fatalf("reply: %v", a.sent)
	}
	for _, r := range rows {
		if strings.Contains(r.Summary, "被处理内容") {
			t.Fatal("stored original content")
		}
	}
}
func TestManagementFailureDoesNotCountOrClaimSuccess(t *testing.T) {
	m, d := newTestManager(t, nil)
	ctx := context.Background()
	a := &receiptAdapter{moderationAdapter: m.adp, banErr: errors.New("permission denied"), sendErr: errors.New("offline")}
	m.adp = a
	var rows []groupactivity.Action
	m.SetActionRecorder(func(_ context.Context, a groupactivity.Action) { rows = append(rows, a) })
	_ = d.ViolationSet(ctx, 100, 200, 1, dao.ViolationMeta{})
	m.punish(ctx, groupEv(100, 200, "违规内容"), "违规", "ad", "keyword")
	if v, _ := d.StatGet(ctx, gkey(100, "stats:mute")); v != "" && v != "0" {
		t.Fatalf("failed mute counted: %s", v)
	}
	if len(rows) != 3 || rows[1].Status != "failed" || rows[2].Status != "failed" {
		t.Fatalf("failed receipts: %+v", rows)
	}
	if got := m.CommandPardon(100, 200); !strings.Contains(got, "失败") {
		t.Fatal(got)
	}
	if n, _ := d.ViolationGet(ctx, 100, 200); n != 2 {
		t.Fatal("failed pardon cleared record")
	}
}

func TestFailedWarningDoesNotAdvancePunishment(t *testing.T) {
	m, d := newTestManager(t, nil)
	ctx := context.Background()
	a := &receiptAdapter{moderationAdapter: m.adp, sendErr: errors.New("offline")}
	m.adp = a
	ev := groupEv(100, 200, "[CQ:image,file=test]")
	for range 4 {
		m.checkImageSpam(ctx, ev, m.getCfg(ctx))
	}
	m.imgMu.Lock()
	warned := m.imgWarn[gkey(100, "ims:200")]
	m.imgMu.Unlock()
	if warned {
		t.Fatal("failed warning marked delivered")
	}
	if n, _ := d.StatGet(ctx, gkey(100, "stats:mute")); n != "" && n != "0" {
		t.Fatal("muted despite warning failure")
	}
}
