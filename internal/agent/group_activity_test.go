package agent

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RomiChan/websocket"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/agent/prompt"
	"JuanNiang-Neo/internal/agent/session"
	"JuanNiang-Neo/internal/chatarea"
	audit "JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core"
	corecache "JuanNiang-Neo/internal/core/cache"
	"JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/groupactivity"
	memory "JuanNiang-Neo/internal/memory"
	memcache "JuanNiang-Neo/internal/memory/cache"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
	memservice "JuanNiang-Neo/internal/memory/service"
)

type activityModel struct {
	content, input string
	block          bool
}

func (m *activityModel) Generate(ctx context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	for _, msg := range msgs {
		m.input += msg.Content + "\n"
	}
	observeAgentUsage(ctx, 37)
	if m.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &schema.Message{Role: schema.Assistant, Content: m.content}, nil
}
func (m *activityModel) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.Generate(ctx, msgs, opts...)
	return schema.StreamReaderFromArray([]*schema.Message{msg}), err
}
func (m *activityModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

func activityHago(t *testing.T, infrastructure bool) (*HagoCenter, *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	var h *HagoCenter
	var db *gorm.DB
	if !infrastructure {
		h, db = newDedupTestHago(t)
	} else {
		dsn := os.Getenv("TEST_PG_DSN")
		if dsn == "" || os.Getenv("TEST_REDIS_ADDR") == "" {
			t.Skip("TEST_PG_DSN and TEST_REDIS_ADDR are required")
		}
		root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		ns := "activity_e2e_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		if err := root.Exec("CREATE EXTENSION IF NOT EXISTS pg_trgm").Error; err != nil {
			t.Fatal(err)
		}
		if err := root.Exec("CREATE SCHEMA " + ns).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { root.Exec("DROP SCHEMA " + ns + " CASCADE"); pool, _ := root.DB(); _ = pool.Close() })
		scoped := dsn + " search_path=" + ns + ",public"
		if strings.Contains(dsn, "://") {
			u, _ := url.Parse(dsn)
			q := u.Query()
			q.Set("search_path", ns+",public")
			u.RawQuery = q.Encode()
			scoped = u.String()
		}
		db, err = gorm.Open(postgres.Open(scoped), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		if err := core.AutoMigrate(db); err != nil {
			t.Fatal(err)
		}
		b := dao.NewBundle(db)
		h = NewHagoCenter()
		h.DAO = b
		h.Session = session.NewSessionManager(b.Session, b.ChatRecord, b.TokenUsageDaily)
		h.Prompt = prompt.NewPromptManager(b.Prompt)
	}
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = pool.Close() })
	rt, err := chatarea.CreateRuntime(ctx, chatarea.WithDB(db))
	if err != nil {
		t.Fatal(err)
	}
	h.ChatAreas = rt.Service
	t.Cleanup(func() { _ = rt.Release(context.Background()) })
	d := memdao.NewDao(db)
	if err := d.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	var working memservice.WorkingStore = &contextWorkingStore{}
	if infrastructure {
		r := redis.NewClient(&redis.Options{Addr: os.Getenv("TEST_REDIS_ADDR"), Password: os.Getenv("TEST_REDIS_PASSWORD")})
		t.Cleanup(func() { _ = r.Close() })
		c := corecache.NewCache(r, "activity-test:"+uuid.NewString()+":")
		working = memcache.NewStore(c)
	}
	h.MemoryV2 = &memory.Runtime{Service: memservice.NewService(d, working, nil, nil, memservice.Config{CheckWorkingEvidence: true})}
	h.Loops = NewLoopTracker()
	return h, db
}
func activityOneBot(t *testing.T, h *HagoCenter, sends *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	h.Adapter = adapter.New(adapter.Config{Addr: addr, Enable: true})
	if err := h.Adapter.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Adapter.Stop(context.Background()) })
	conn, _, err := websocket.DefaultDialer.Dial("ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{"self_id": 999}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var req struct {
				Action string `json:"action"`
				Echo   any    `json:"echo"`
			}
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			if req.Action == "send_msg" {
				sends.Add(1)
			}
			if err := conn.WriteJSON(map[string]any{"echo": req.Echo, "status": "ok", "retcode": 0, "data": map[string]any{"message_id": 98765}}); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("mock OneBot did not exit")
		}
	})
	limit := time.Now().Add(time.Second)
	for h.Adapter.Status().ConnCount == 0 && time.Now().Before(limit) {
		time.Sleep(time.Millisecond)
	}
	if h.Adapter.Status().ConnCount == 0 {
		t.Fatal("mock OneBot not connected")
	}
}
func runActivityExecution(t *testing.T, infrastructure bool) {
	h, db := activityHago(t, infrastructure)
	ctx := context.Background()
	var sends atomic.Int32
	activityOneBot(t, h, &sends)
	area, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaTypeGroup, 123456)
	if err != nil {
		t.Fatal(err)
	}
	// 相同号码的私聊不能参与主动群上下文。
	private, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaTypePrivate, 123456)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []modules.MemoryItem{
		{ID: uuid.NewString(), ChatAreaID: area.ID, Scope: modules.ScopeChatArea, Kind: modules.KindGroupCulture, Content: "PUBLIC_GROUP_CULTURE", Status: modules.StatusActive},
		{ID: uuid.NewString(), ChatAreaID: area.ID, Scope: modules.ScopeChatArea, Kind: modules.KindProfile, SubjectUserID: func() *int64 { n := int64(42); return &n }(), Content: "PERSONAL_PROFILE_MUST_NOT_APPEAR", Status: modules.StatusActive},
		{ID: uuid.NewString(), ChatAreaID: private.ID, Scope: modules.ScopeChatArea, Kind: modules.KindGroupCulture, Content: "PRIVATE_MUST_NOT_APPEAR", Status: modules.StatusActive},
	} {
		if err := memdao.NewDao(db).UpsertMemory(ctx, &item, nil, "chat_area:"+item.ChatAreaID); err != nil {
			t.Fatal(err)
		}
	}
	m := &activityModel{content: "刚才那道题好像还有另一种解法。\n\n[CQ:face,id=66]"}
	h.EinoAgent, err = adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{Name: "activity-e2e", Model: m, Handlers: []adk.ChatModelAgentMiddleware{&JuanNiangMiddleware{h: h}, &MemoryContextMiddleware{h: h}}})
	if err != nil {
		t.Fatal(err)
	}
	rec := groupactivity.Record{ID: uuid.NewString(), ChatAreaID: area.ID, GroupID: 123456, GroupName: "测试群", Cycle: uuid.NewString()}
	req := groupactivity.Request{Record: rec, Guard: func(context.Context) error { return nil }}
	result := h.RunGroupActivity(ctx, req)
	if result.Status != "sent" || result.InteractionID != rec.ID || result.Tokens != 37 || result.EvidenceID == nil || result.MessageID != 98765 || sends.Load() != 1 {
		t.Fatalf("result %+v, sends %d", result, sends.Load())
	}
	if !strings.Contains(m.input, "PUBLIC_GROUP_CULTURE") || strings.Contains(m.input, "PERSONAL_PROFILE_MUST_NOT_APPEAR") || strings.Contains(m.input, "PRIVATE_MUST_NOT_APPEAR") {
		t.Fatalf("context boundaries: %s", m.input)
	}
	canceledCtx, cancelSend := context.WithCancel(ctx)
	cancelSend()
	if _, err := h.Adapter.SendGroupMsgContext(canceledCtx, rec.GroupID, "取消后不得投递"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled send error: %v", err)
	}
	if sends.Load() != 1 {
		t.Fatal("canceled context sent an extra message")
	}

	if countUserRecords(t, db) != 0 {
		t.Fatal("synthetic user record created")
	}
	var row models.Session
	if err := db.Where("chat_area_id = ?", area.ID).First(&row).Error; err != nil || row.TokenUsage != 37 {
		t.Fatalf("usage %d %v", row.TokenUsage, err)
	}
	if infrastructure {
		detail, err := h.ChatAreas.Detail(ctx, area.ID, result.InteractionID)
		if err != nil || detail.Entry != "group_activity" || len(detail.Events) < 2 {
			t.Fatalf("audit %+v %v", detail, err)
		}
	} else {
		// SQLite 的 COALESCE(datetime) 是文本；持久化身份另用模型查询验证。
		var row audit.Interaction
		if err := db.Where("chat_area_id = ? AND id = ?", area.ID, result.InteractionID).First(&row).Error; err != nil || row.Entry != "group_activity" {
			t.Fatalf("audit %+v %v", row, err)
		}
	}
	working, err := h.MemoryV2.Service.RecentWorking(ctx, area.ID)
	if err != nil || len(working) != 1 || working[0].Role != "assistant" || !strings.Contains(working[0].Content, "[表情]") {
		t.Fatalf("working %+v %v", working, err)
	}
	if _, err := h.MemoryV2.Service.ForgetEvidence(ctx, *result.EvidenceID, 1, "test"); err != nil {
		t.Fatal(err)
	}
	working, err = h.MemoryV2.Service.RecentWorking(ctx, area.ID)
	if err != nil || len(working) != 0 {
		t.Fatal("revoked reply still recalled")
	}
	req.Record.ID = uuid.NewString()
	req.Guard = func(context.Context) error { return errors.New("resumed") }
	if got := h.RunGroupActivity(ctx, req); got.Status != "canceled" || sends.Load() != 1 {
		t.Fatalf("canceled: %+v", got)
	}
	// 主动循环自身不应被视为普通占用，否则所有工具/投递会自我取消。
	loop := h.Loops.Register(&AgentLoop{ChatAreaID: area.ID, Entry: "group_activity"})
	if h.IsChatAreaBusy(area.ID) {
		t.Fatal("activity blocked itself")
	}
	h.Loops.Unregister(loop)
	loop = h.Loops.Register(&AgentLoop{ChatAreaID: area.ID, Entry: "react"})
	if !h.IsChatAreaBusy(area.ID) {
		t.Fatal("normal loop not given priority")
	}
	h.Loops.Unregister(loop)
	if isAdminToolCallAllowed(true, "ban_group_member", `{"user_id":42,"group_id":123456}`, 0, nil) {
		t.Fatal("synthetic actor acquired admin")
	}
}
func TestGroupActivityExecution(t *testing.T)           { runActivityExecution(t, false) }
func TestGroupActivityPostgresRedisOneBot(t *testing.T) { runActivityExecution(t, true) }

func TestActivityAuditDeliveryStatus(t *testing.T) {
	for _, status := range []string{"unknown", "canceled", "failed"} {
		want := status
		if status == "failed" {
			want = "delivery_failed"
		}
		if got := interactionStatus("ok", false, false, []deliveryReceipt{{Status: status}}); got != want {
			t.Errorf("%s recorded as %s", status, got)
		}
	}
	if got := interactionStatus("ok", false, false, []deliveryReceipt{{Status: "sent"}, {Status: "unknown"}}); got != "partial" {
		t.Fatal(got)
	}
}

func runManagementActionProjection(t *testing.T, infrastructure bool) {
	h, db := activityHago(t, infrastructure)
	ctx := context.Background()
	rt, err := groupactivity.CreateRuntime(ctx, groupactivity.WithDB(db),
		groupactivity.WithAutoStart(false), groupactivity.WithDependencies(groupactivity.Dependencies{Run: h.RunGroupActivity}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Release() })
	h.GroupActivity = rt.Service
	area, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaTypeGroup, 731001)
	if err != nil {
		t.Fatal(err)
	}
	for _, staleZero := range []bool{false, true} {
		action := groupactivity.Action{ID: uuid.NewString(), ChatAreaID: area.ID, GroupID: area.TargetID,
			UserID: 610003, Kind: "mute", Duration: 75, Summary: "禁言成员 610003 75 秒",
			Status: "succeeded", Source: "automatic", CreatedAt: time.Now()}
		if staleZero {
			action.EvidenceID = new(int64)
		}
		if err := h.GroupActivity.RecordAction(ctx, action); err != nil {
			t.Fatal(err)
		}
		// 没有历史原文时必须先创建真实证据，不能把 GORM 的零值行当成命中。
		if err := h.ProjectGroupAction(ctx, action); err != nil {
			t.Fatalf("first projection, staleZero=%t: %v", staleZero, err)
		}
		actions, err := h.GroupActivity.Actions(ctx, area.TargetID, 610003)
		if err != nil {
			t.Fatal(err)
		}
		var stored groupactivity.Action
		for _, row := range actions {
			if row.ID == action.ID {
				stored = row
			}
		}
		if stored.EvidenceID == nil || *stored.EvidenceID <= 0 {
			t.Fatalf("missing positive evidence ID: %+v", stored)
		}
		if err := h.ProjectGroupAction(ctx, stored); err != nil {
			t.Fatalf("retry projection: %v", err)
		}
		var records, events int64
		db.Model(&models.ChatRecord{}).Where("chat_area_id = ? AND source_ref = ?", area.ID, action.ID).Count(&records)
		db.Model(&modules.MemoryItem{}).Where("idempotency_key = ?", "management:"+action.ID).Count(&events)
		if records != 1 || events != 1 {
			t.Fatalf("projection retry duplicated or lost evidence: records=%d events=%d", records, events)
		}
	}
}

func TestManagementActionProjection(t *testing.T)         { runManagementActionProjection(t, false) }
func TestManagementActionPostgresProjection(t *testing.T) { runManagementActionProjection(t, true) }
