package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"JuanNiang-Neo/internal/agent/prompt"
	"JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
	memory "JuanNiang-Neo/internal/memory"
	memdao "JuanNiang-Neo/internal/memory/dao"
	memmodels "JuanNiang-Neo/internal/memory/modules"
	memservice "JuanNiang-Neo/internal/memory/service"
)

func TestPromptAndPersonaCRUDInvalidateContext(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.Prompt{}); err != nil {
		t.Fatal(err)
	}
	d := memdao.NewDao(db)
	if err := d.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DAO: dao.NewBundle(db), PromptMgr: prompt.NewPromptManager(dao.NewPromptDAO(db)), MemoryV2: &memory.Runtime{Service: memservice.NewService(d, nil, nil, nil, memservice.Config{})}}
	h := server.New()
	h.POST("/prompts", svc.AddPrompt)
	h.PUT("/prompts/:id", svc.UpdatePrompt)
	h.PUT("/prompts/:id/toggle", svc.TogglePrompt)
	h.DELETE("/prompts/:id", svc.DeletePrompt)
	h.POST("/persona", svc.SaveMemoryV2Persona)
	h.GET("/persona/:id", svc.GetMemoryV2Persona)
	h.PUT("/persona/:id", svc.UpdateMemoryV2Persona)
	h.PUT("/persona/:id/toggle", svc.ToggleMemoryV2Persona)
	h.DELETE("/persona/:id", svc.DeleteMemoryV2Persona)
	request := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		encoded, _ := json.Marshal(body)
		res := ut.PerformRequest(h.Engine, method, path, &ut.Body{Body: strings.NewReader(string(encoded)), Len: len(encoded)}, ut.Header{Key: "Content-Type", Value: "application/json"})
		var data struct {
			Status int            `json:"status"`
			Data   map[string]any `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &data); err != nil {
			t.Fatalf("invalid response: %s %v", res.Body.String(), err)
		}
		return data.Status, data.Data
	}
	status, result := request("POST", "/prompts", map[string]any{"name": "核心", "content": "PERSONA-UNIQUE", "type": "personality", "is_active": false})
	if status != 0 {
		t.Fatalf("create prompt: %v", result)
	}
	id := result["id"].(string)
	check := func(want string, n int) {
		t.Helper()
		content, err := svc.PromptMgr.BuildSystemPrompt(context.Background())
		if err != nil || strings.Count(content, want) != n {
			t.Fatalf("cache mismatch %q count=%d err=%v", want, strings.Count(content, want), err)
		}
	}
	check("PERSONA-UNIQUE", 0)
	if status, _ := request("PUT", "/prompts/"+id+"/toggle", map[string]bool{"is_active": true}); status != 0 {
		t.Fatal("enable failed")
	}
	check("PERSONA-UNIQUE", 1)
	if status, _ := request("PUT", "/prompts/"+id, map[string]any{"name": "改后核心", "content": "PERSONA-UPDATED", "type": "personality", "is_active": true}); status != 0 {
		t.Fatal("update failed")
	}
	check("PERSONA-UNIQUE", 0)
	check("PERSONA-UPDATED", 1)
	if status, _ := request("DELETE", "/prompts/"+id, nil); status != 0 {
		t.Fatal("delete failed")
	}
	check("PERSONA-UPDATED", 0)
	var row models.Prompt
	if err := db.Unscoped().First(&row, "id = ?", id).Error; err != nil || !row.DeletedAt.Valid {
		t.Fatalf("not soft-deleted: %+v %v", row, err)
	}
	// 升级前的普通 System 继续可见、生效；编辑后转为 Custom，不能创建新 System。
	legacy := models.Prompt{Name: "旧 System", Type: models.PromptTypeSystem, Content: "LEGACY-SYSTEM", IsActive: true}
	if err := svc.DAO.Prompt.Create(context.Background(), &legacy); err != nil {
		t.Fatal(err)
	}
	svc.PromptMgr.Invalidate()
	check("LEGACY-SYSTEM", 1)
	if status, _ := request("POST", "/prompts", map[string]any{"name": "illegal", "content": "new system", "type": "system"}); status == 0 {
		t.Fatal("created nonlocked system")
	}
	if status, _ := request("PUT", "/prompts/"+legacy.ID, map[string]any{"name": "已管理的规则", "content": "UPDATED-LEGACY-SYSTEM", "type": "system", "is_active": true}); status != 0 {
		t.Fatal("legacy system edit failed")
	}
	updated, err := svc.DAO.Prompt.GetByID(context.Background(), legacy.ID)
	if err != nil || updated.Type != models.PromptTypeCustom || updated.IsSystem {
		t.Fatalf("legacy normalization failed: %+v err=%v", updated, err)
	}
	check("UPDATED-LEGACY-SYSTEM", 1)
	status, _ = request("POST", "/persona", map[string]any{"layer": "core", "content": "cannot inject core"})
	if status == 0 {
		t.Fatal("core accepted via memory")
	}
	status, _ = request("POST", "/persona", map[string]any{"id": "forged", "layer": "learned_style", "content": "候选表达风格", "source": "forged"})
	if status != 0 {
		t.Fatal("create style failed")
	}
	var style memmodels.AgentPersonaItem
	if err := db.Where("layer = ?", "learned_style").First(&style).Error; err != nil {
		t.Fatal(err)
	}
	if style.ID == "forged" || style.Source != "admin" || style.Status != memmodels.StatusCandidate {
		t.Fatalf("unsafe creation: %+v", style)
	}
	status, _ = request("PUT", "/persona/"+style.ID, map[string]any{"layer": "core", "source": "forged", "content": "已编辑风格", "status": "candidate", "confidence": .6})
	if status != 0 {
		t.Fatal("update style failed")
	}
	status, result = request("GET", "/persona/"+style.ID, nil)
	if status != 0 || result["source"] != "admin" || result["layer"] != "learned_style" {
		t.Fatalf("source/layer changed: %+v", result)
	}
	if status, _ = request("PUT", "/persona/"+style.ID+"/toggle", map[string]bool{"is_active": true}); status != 0 {
		t.Fatal("style activation failed")
	}
	got, err := svc.MemoryV2.Service.Recall(context.Background(), memmodels.RecallRequest{ChatAreaID: "area", Consumer: memmodels.ConsumerAgent})
	if err != nil || len(got.Persona) != 1 {
		t.Fatalf("activated style absent: %+v %v", got, err)
	}
	if status, _ = request("DELETE", "/persona/"+style.ID, nil); status != 0 {
		t.Fatal("style delete failed")
	}
	if status, _ = request("GET", "/persona/"+style.ID, nil); status == 0 {
		t.Fatal("deleted style visible")
	}
}
