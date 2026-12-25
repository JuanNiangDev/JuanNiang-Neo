package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"JuanNiang-Neo/internal/groupactivity/dao"
	"JuanNiang-Neo/internal/groupactivity/modules"
)

func testService(t *testing.T, deps Dependencies) (*Service, *dao.DAO) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/activity.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	d := dao.NewDAO(db)
	if err := d.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if deps.Groups == nil {
		deps.Groups = func(context.Context) ([]modules.Group, string, error) {
			return []modules.Group{{ID: 100, AreaID: "area-a", Name: "A群"}}, "connection-1", nil
		}
	}
	if deps.Ready == nil {
		deps.Ready = func() bool { return true }
	}
	s := NewService(d, deps)
	s.connection = "connection-1"
	t.Cleanup(func() { _ = s.Close() })
	return s, d
}
func wait(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if cond() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatal("condition timed out")
		case <-ticker.C:
		}
	}
}
func prepare(t *testing.T, d *dao.DAO) modules.Config {
	t.Helper()
	ctx := context.Background()
	now := time.Now().Add(-3 * time.Hour)
	c, _ := d.Config(ctx)
	c.Enabled = true
	c.QuietEnabled = false
	if err := d.SaveConfig(ctx, &c, now); err != nil {
		t.Fatal(err)
	}
	if err := d.SyncGroups(ctx, []modules.Group{{ID: 100, AreaID: "area-a", Name: "A群"}}, now, false); err != nil {
		t.Fatal(err)
	}
	return c
}
func TestQuietShanghaiCrossMidnight(t *testing.T) {
	c := modules.Config{QuietEnabled: true, QuietStart: "23:00", QuietEnd: "09:00"}
	for _, tc := range []struct {
		clock string
		want  bool
	}{{"22:59", false}, {"23:00", true}, {"00:00", true}, {"08:59", true}, {"09:00", false}} {
		at, _ := time.Parse(time.RFC3339, "2026-12-24T"+tc.clock+":00+08:00")
		if got := InQuiet(at, c); got != tc.want {
			t.Errorf("%s: %v", tc.clock, got)
		}
	}
	c.QuietStart, c.QuietEnd = "13:00", "14:00"
	at, _ := time.Parse(time.RFC3339, "2026-12-24T13:30:00+08:00")
	if !InQuiet(at, c) {
		t.Fatal("daytime quiet")
	}
	c.QuietEnabled = false
	if InQuiet(at, c) {
		t.Fatal("disabled quiet")
	}
}
func TestOneCycleReplayAndReconnect(t *testing.T) {
	var calls atomic.Int32
	s, d := testService(t, Dependencies{Run: func(context.Context, modules.Request) modules.Result {
		calls.Add(1)
		return modules.Result{Status: "silent"}
	}})
	c := prepare(t, d)
	ctx := context.Background()
	now := time.Now()
	// 阈值前不执行。
	s.tick(now.Add(-2 * time.Hour))
	if calls.Load() != 0 {
		t.Fatal("early trigger")
	}
	s.tick(now)
	wait(t, func() bool {
		rows, _, _ := d.Records(ctx, modules.Filter{Limit: 20})
		return len(rows) == 1 && rows[0].Status == "silent"
	})
	s.tick(now)
	if calls.Load() != 1 {
		t.Fatal("same cycle retriggered")
	}
	// 重启/重连保留已处理轮次。
	s.connection = ""
	s.tick(now.Add(time.Hour))
	s.tick(now.Add(4 * time.Hour))
	if calls.Load() != 1 {
		t.Fatal("reconnect retriggered")
	}
	// 重放过期消息与重复平台 ID 不重置周期。
	g := modules.Group{ID: 100, AreaID: "area-a"}
	if changed, err := d.Observe(ctx, g, 1, now.Add(-time.Hour), now); err != nil || changed {
		t.Fatalf("replay %v %v", changed, err)
	}
	changed, err := d.Observe(ctx, g, 2, now, now)
	if err != nil || !changed {
		t.Fatal(err)
	}
	if changed, err := d.Observe(ctx, g, 2, now, now); err != nil || changed {
		t.Fatal("duplicate reset")
	}
	state, _ := d.State(ctx, 100)
	if state.Cycle == state.TriggeredCycle {
		t.Fatal("new message did not open cycle")
	}
	// 使用真实数据库原子 claim，同轮只能领取一次。
	c, _ = d.Config(ctx)
	r, err := d.Claim(ctx, state, c, now.Add(10*time.Hour))
	if err != nil || r == nil {
		t.Fatal(err)
	}
	again, err := d.Claim(ctx, state, c, now.Add(10*time.Hour))
	if err != nil || again != nil {
		t.Fatal("duplicate claim")
	}
}
func TestActiveCancellationAndBusyPriority(t *testing.T) {
	started := make(chan struct{}, 1)
	finished := make(chan struct{}, 1)
	var busy atomic.Bool
	busy.Store(true)
	s, d := testService(t, Dependencies{Busy: func(string) bool { return busy.Load() }, Run: func(ctx context.Context, r modules.Request) modules.Result {
		started <- struct{}{}
		<-ctx.Done()
		finished <- struct{}{}
		return modules.Result{Status: "canceled"}
	}})
	prepare(t, d)
	s.tick(time.Now())
	select {
	case <-started:
		t.Fatal("ordinary message lost priority")
	default:
	}
	busy.Store(false)
	s.tick(time.Now())
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	if err := s.Observe(context.Background(), modules.Group{ID: 100, AreaID: "area-a"}, 99, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("new member message did not cancel")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
func TestConfigCancelAndValidation(t *testing.T) {
	started := make(chan struct{}, 1)
	s, d := testService(t, Dependencies{Run: func(ctx context.Context, r modules.Request) modules.Result {
		started <- struct{}{}
		<-ctx.Done()
		return modules.Result{Status: "canceled"}
	}})
	c := prepare(t, d)
	s.tick(time.Now())
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	c.ExcludedGroups = modules.GroupIDs{100, 100}
	if err := s.SaveConfig(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool {
		r, _, _ := d.Records(context.Background(), modules.Filter{Limit: 20})
		return len(r) == 1 && r[0].Status == "canceled"
	})
	c.IdleMinutes = 0
	if err := s.SaveConfig(context.Background(), c); err == nil {
		t.Fatal("accepted invalid threshold")
	}
	c.IdleMinutes = 120
	c.QuietEnabled = true
	c.QuietStart = c.QuietEnd
	if err := s.SaveConfig(context.Background(), c); err == nil {
		t.Fatal("accepted full-day quiet")
	}
}

func TestEnableObserveWindowAndUnknownCycle(t *testing.T) {
	var calls atomic.Int32
	s, d := testService(t, Dependencies{Run: func(context.Context, modules.Request) modules.Result {
		calls.Add(1)
		return modules.Result{Status: "unknown"}
	}})
	ctx := context.Background()
	old := time.Now().Add(-24 * time.Hour)
	if err := d.SyncGroups(ctx, []modules.Group{{ID: 100, AreaID: "area-a"}}, old, false); err != nil {
		t.Fatal(err)
	}
	c, _ := d.Config(ctx)
	c.Enabled = true
	c.QuietEnabled = false
	now := time.Now()
	if err := d.SaveConfig(ctx, &c, now); err != nil {
		t.Fatal(err)
	}
	s.tick(now.Add(119 * time.Minute))
	if calls.Load() != 0 {
		t.Fatal("enabled without full observation threshold")
	}
	s.tick(now.Add(121 * time.Minute))
	wait(t, func() bool {
		rows, _, _ := d.Records(ctx, modules.Filter{Limit: 20})
		return len(rows) == 1 && rows[0].Status == "unknown"
	})
	s.tick(now.Add(6 * time.Hour))
	if calls.Load() != 1 {
		t.Fatal("unknown delivery retriggered")
	}
}

func TestActionProjectionRetriesWithoutReexecutingQQ(t *testing.T) {
	var projections atomic.Int32
	var runs atomic.Int32
	s, d := testService(t, Dependencies{Run: func(context.Context, modules.Request) modules.Result {
		runs.Add(1)
		return modules.Result{Status: "silent"}
	}, ProjectAction: func(context.Context, modules.Action) error {
		if projections.Add(1) == 1 {
			return ErrStale
		}
		return nil
	}})
	ctx := context.Background()
	now := time.Now()
	a := modules.Action{ID: "11111111-1111-4111-8111-111111111111", GroupID: 100, ChatAreaID: "area-a", Kind: "mute", Status: "succeeded", Summary: "禁言成员 1 60 秒"}
	if err := s.RecordAction(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, a); err != nil {
		t.Fatal(err)
	}
	s.project(ctx, now.Add(time.Second))
	s.project(ctx, now.Add(2*time.Minute))
	s.project(ctx, now.Add(3*time.Minute))
	rows, err := d.Actions(ctx, 100, 0)
	if err != nil || len(rows) != 1 || rows[0].ProjectionStatus != "done" || projections.Load() != 2 || runs.Load() != 0 {
		t.Fatalf("projection %+v %v calls=%d", rows, err, projections.Load())
	}
}

func TestSensitiveActionKeepsOnlyMetadata(t *testing.T) {
	s, d := testService(t, Dependencies{})
	ctx := context.Background()
	if err := s.RecordAction(ctx, modules.Action{GroupID: 100, ChatAreaID: "area-a", Kind: "warning", Status: "succeeded", Summary: "Token: test-only-secret"}); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Actions(ctx, 100, 0)
	if err != nil || len(rows) != 1 || rows[0].Summary != "" || rows[0].ProjectionStatus != "done" {
		t.Fatalf("sensitive action %+v %v", rows, err)
	}
}
