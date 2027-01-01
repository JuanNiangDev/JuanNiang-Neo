package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/chatarea/dao"
	"JuanNiang-Neo/internal/chatarea/modules"
	coredao "JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type snapshotAdapter struct{ offline bool }

func (a *snapshotAdapter) GetGroupInfoContext(_ context.Context, id int64) (*adapter.GroupInfo, error) {
	if a.offline {
		return nil, errors.New("offline")
	}
	return &adapter.GroupInfo{GroupID: id, GroupName: "测试群", MemberCount: 12, MaxMemberCount: 100}, nil
}

func (a *snapshotAdapter) GetStrangerInfoContext(_ context.Context, id int64) (*adapter.StrangerInfo, error) {
	return &adapter.StrangerInfo{UserID: id, Nickname: "测试用户"}, nil
}

func TestCleanText(t *testing.T) {
	for _, secret := range []string{
		`{"api_key":"sk-secret-value-12345"}`, "临时验证码 123456", "Authorization: Bearer example",
		"Cookie: session=1234", "银行卡 1234 5678 9012 3456", "令牌 sk-abcdabcdabcdabcd",
	} {
		if got := CleanText(secret, 4); got != "" {
			t.Errorf("credential retained: %q", got)
		}
	}
	raw := "看看[CQ:image,file=base64://some_image] https://example.com/a"
	if got := CleanText(raw, 200); got != "看看[图片] [链接]" {
		t.Fatalf("unexpected text: %q", got)
	}
}

func TestPostgresChatAreaAuditAndStatistics(t *testing.T) {
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		t.Skip("TEST_PG_DSN is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	schema := "area_test_" + time.Now().Format("150405000000000") + "_" + uuid.NewString()[:8]
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schema + " CASCADE") })
	if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.ChatArea{}, &models.Session{}, &models.ChatRecord{}, &models.TokenUsageDaily{}); err != nil {
		t.Fatal(err)
	}
	d := dao.NewDAO(db)
	group, err := d.Areas.GetOrCreate(ctx, models.AreaTypeGroup, 12345)
	if err != nil {
		t.Fatal(err)
	}
	private, err := d.Areas.GetOrCreate(ctx, models.AreaTypePrivate, 12345)
	if err != nil {
		t.Fatal(err)
	}
	if group.ID == private.ID {
		t.Fatal("group and private share a UUID")
	}
	legacy := models.ChatRecord{ChatAreaID: group.ID, UserID: 99, Role: "user", Content: "老记录"}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	cutover, err := d.Setup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cutover.StartedAt = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	metadata := &snapshotAdapter{}
	svc, err := NewService(d, metadata, cutover)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := svc.Close(stop); err != nil {
			t.Error(err)
		}
	})

	first, err := svc.Refresh(ctx, *group)
	if err != nil || first.Metadata["group_name"] != "测试群" {
		t.Fatalf("initial snapshot: %+v %v", first, err)
	}
	metadata.offline = true
	last, err := svc.Refresh(ctx, *group)
	if err != nil || !last.RefreshFailed || last.Metadata["group_name"] != "测试群" || !last.RefreshedAt.Equal(*first.RefreshedAt) {
		t.Fatalf("retained snapshot: %+v %v", last, err)
	}

	beforeMidnight := time.Date(2026, 12, 21, 15, 59, 59, 0, time.UTC)
	afterMidnight := beforeMidnight.Add(time.Second)
	var messages []modules.Message
	for i := range 3 {
		messages = append(messages, modules.Message{
			AreaType: models.AreaTypeGroup, TargetID: group.TargetID, UserID: 100, MessageID: int64(200 + i),
			At: afterMidnight, ReceivedAt: afterMidnight, Text: "实验室实验室 [CQ:at,qq=1456] https://untrusted.invalid/路径", Name: "最新群名片",
		})
	}
	messages = append(messages, messages[0], modules.Message{
		AreaType: models.AreaTypeGroup, TargetID: group.TargetID, UserID: 101, MessageID: 300,
		At: beforeMidnight, ReceivedAt: beforeMidnight, Text: "验证码 123456 不可进入词云",
	}, modules.Message{
		AreaType: models.AreaTypePrivate, TargetID: private.TargetID, UserID: private.TargetID, MessageID: 200,
		At: afterMidnight, ReceivedAt: afterMidnight, Text: "私聊",
	})
	svc.writeMessages(messages)
	session, err := d.Sessions.GetOrCreate(ctx, group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Sessions.AddTokenUsage(ctx, session.ID, 40); err != nil {
		t.Fatal(err)
	}
	run := modules.Interaction{ID: uuid.NewString(), ChatAreaID: group.ID, Kind: modules.Agent, Status: "running", StartedAt: beforeMidnight}
	inserted, err := svc.Begin(ctx, run)
	if err != nil || !inserted {
		t.Fatalf("first begin: %v %v", inserted, err)
	}
	inserted, err = svc.Begin(ctx, run)
	if err != nil || inserted {
		t.Fatalf("duplicate begin: %v %v", inserted, err)
	}
	usage := map[string]int64{svc.Day(beforeMidnight): 12, svc.Day(afterMidnight): 15}
	for range 2 {
		if err := svc.RecordTokens(ctx, run, session.ID, usage); err != nil {
			t.Fatal(err)
		}
	}
	for date, want := range usage {
		var global models.TokenUsageDaily
		if err := db.First(&global, "date = ?", date).Error; err != nil || global.TokenCount != want {
			t.Fatalf("global ledger: %+v %v", global, err)
		}
	}
	stat, err := svc.Statistics(ctx, *group, afterMidnight.AddDate(0, 0, 1), 7)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Days[3].Messages != nil || *stat.Days[4].Messages != 1 || *stat.Days[5].Messages != 3 || *stat.Days[6].Messages != 0 || *stat.Days[5].Tokens != 15 {
		t.Fatalf("coverage, midnight or idempotency: %+v", stat.Days)
	}
	if len(stat.TopMembers) != 2 || stat.TopMembers[0].Name != "最新群名片" || stat.TopMembers[0].Messages != 3 {
		t.Fatalf("ranking: %+v", stat.TopMembers)
	}
	priv, err := svc.Statistics(ctx, *private, afterMidnight, 7)
	if err != nil || *priv.Days[6].Messages != 1 || len(priv.TopMembers) != 0 {
		t.Fatalf("private statistics: %+v %v", priv, err)
	}
	words, _, err := svc.WordCloud(ctx, group.ID, afterMidnight, 7)
	if err != nil || len(words) != 1 || words[0].Word != "实验室" || words[0].Count != 3 {
		t.Fatalf("word frequencies: %+v %v", words, err)
	}
	snapshot, err := svc.Snapshot(ctx, *group)
	if err != nil || snapshot.TokenUsage != 67 {
		t.Fatalf("lifetime ledger: %+v %v", snapshot, err)
	}

	evidence := models.ChatRecord{ChatAreaID: group.ID, UserID: 100, Role: "user", Content: "当次实际输入", Source: models.ChatSourceUser, SourceRef: "200"}
	if err := db.Create(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	for _, event := range []modules.Event{
		{Key: "input:0", Kind: "input", RecordID: &evidence.ID},
		{Key: "tool:first", Kind: "tool", Arguments: "当次实际输入", Result: "客户端结果", Status: "completed"},
		{Key: "delivery:1", Kind: "delivery", Status: "failed", TargetType: "group", TargetID: group.TargetID},
	} {
		event.ChatAreaID, event.InteractionID = group.ID, run.ID
		if err := svc.AddEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
		if err := svc.AddEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	run.Status = "partial"
	finished := time.Now()
	run.FinishedAt = &finished
	if err := svc.Finish(ctx, run); err != nil {
		t.Fatal(err)
	}
	list, total, err := svc.List(ctx, group.ID, modules.Filter{Limit: 20, Kind: modules.Agent, Status: "partial"})
	if err != nil || total != 1 || list[0].TokenCount != 27 {
		t.Fatalf("audit list: %+v %d %v", list, total, err)
	}
	detail, err := svc.Detail(ctx, group.ID, run.ID)
	if err != nil || len(detail.Events) != 3 || detail.Events[0].Content != evidence.Content {
		t.Fatalf("detail: %+v %v", detail, err)
	}
	if _, err := svc.Detail(ctx, private.ID, run.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-area detail: %v", err)
	}
	if err := coredao.NewChatRecordDAO(db).ForgetEvidence(ctx, evidence.ID, 0, "test"); err != nil {
		t.Fatal(err)
	}
	detail, err = svc.Detail(ctx, group.ID, run.ID)
	if err != nil || !detail.Events[0].Forgotten || detail.Events[0].Content != "" || detail.Events[1].Arguments != "" || detail.Events[1].Result != "" {
		t.Fatalf("revoked: %+v %v", detail, err)
	}
	archive, _, err := svc.Legacy(ctx, group.ID, "user", 20, 0)
	if err != nil || len(archive) != 1 || archive[0].ID != legacy.ID {
		t.Fatalf("cutover boundary: %+v %v", archive, err)
	}
}
