package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"JuanNiang-Neo/internal/groupactivity"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestGroupActivityConfigAndFilters(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/activity.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	rt, err := groupactivity.CreateRuntime(context.Background(), groupactivity.WithDB(db), groupactivity.WithAutoStart(false), groupactivity.WithDependencies(groupactivity.Dependencies{Run: func(context.Context, groupactivity.Request) groupactivity.Result {
		return groupactivity.Result{Status: "silent"}
	}}))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Release()
	svc := &Service{GroupActivity: rt.Service}
	h := server.New()
	h.GET("/config", svc.GetGroupActivityConfig)
	h.PUT("/config", svc.UpdateGroupActivityConfig)
	h.GET("/records", svc.ListGroupActivityRecords)
	h.GET("/records/:id", svc.GetGroupActivityRecord)
	h.GET("/actions", svc.ListGroupManagementActions)
	request := func(method, path string, body any) (int, json.RawMessage) {
		t.Helper()
		data, _ := json.Marshal(body)
		r := ut.PerformRequest(h.Engine, method, path, &ut.Body{Body: strings.NewReader(string(data)), Len: len(data)}, ut.Header{Key: "Content-Type", Value: "application/json"})
		var envelope struct {
			Status int             `json:"status"`
			Data   json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Status, envelope.Data
	}
	status, data := request("GET", "/config", nil)
	if status != 0 {
		t.Fatal(string(data))
	}
	var c groupactivity.Config
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if c.Enabled || c.IdleMinutes != 120 || !c.QuietEnabled || c.QuietStart != "23:00" || c.QuietEnd != "09:00" {
		t.Fatalf("unsafe defaults: %+v", c)
	}
	c.Enabled = true
	c.ExcludedGroups = []int64{123, 123, 456}
	if status, _ := request("PUT", "/config", c); status != 0 {
		t.Fatal("save failed")
	}
	saved, err := rt.Service.Config(context.Background())
	if err != nil || len(saved.ExcludedGroups) != 2 {
		t.Fatal("dedupe failed")
	}
	c.IdleMinutes = 0
	if status, _ := request("PUT", "/config", c); status == 0 {
		t.Fatal("invalid config accepted")
	}
	after, _ := rt.Service.Config(context.Background())
	if after.IdleMinutes != 120 || !after.Enabled {
		t.Fatal("invalid save replaced working config")
	}
	for _, path := range []string{"/records?group_id=abc", "/records?status=banana", "/records?from=invalid", "/records?from=2026-12-25T00:00:00Z&through=2026-12-24T00:00:00Z", "/records/not-a-uuid", "/actions?user_id=-1"} {
		if status, _ := request("GET", path, nil); status == 0 {
			t.Errorf("accepted invalid query %s", path)
		}
	}
	if status, data := request("GET", "/records?limit=20&offset=0", nil); status != 0 || !strings.Contains(string(data), `"total":0`) {
		t.Fatalf("empty records %s", data)
	}
}
