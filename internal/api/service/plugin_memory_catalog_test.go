package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	memory "JuanNiang-Neo/internal/memory"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
	memservice "JuanNiang-Neo/internal/memory/service"
	"JuanNiang-Neo/internal/pluggin"
)

func TestPluginPolicyCatalogCoversDisabledAndOrphanPolicies(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	d := memdao.NewDao(db)
	if err := d.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := &Service{MemoryV2: &memory.Runtime{Service: memservice.NewService(d, nil, nil, nil, memservice.Config{})}}
	base := t.TempDir()
	for _, name := range []string{"active", "disabled"} {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		manifest := "name: " + name + "\nversion: 1.0.0\ndescription: fixture\nenabled: " + map[string]string{"active": "true", "disabled": "false"}[name] + "\nmemory:\n  output: working\n  long_term: extract\n"
		if err := os.WriteFile(filepath.Join(dir, "pluggin.yaml"), []byte(manifest), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.lua"), []byte("-- No external operations"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	pe := pluggin.NewPluginEngine(base, nil, db, nil, nil, nil, nil, nil, nil)
	if err := pe.LoadAll(); err != nil {
		t.Fatal(err)
	}
	defer pe.Unload("active")
	svc.PluginEngine = pe
	var disabledID string
	for _, row := range pe.ListMaps() {
		if row["name"] == "disabled" {
			disabledID, _ = row["ppid"].(string)
		}
	}
	if disabledID == "" {
		t.Fatal("disabled legacy plugin missing from stable policy namespace")
	}
	for _, policy := range []modules.PluginMemoryPolicy{
		{PluginPPID: disabledID, Output: "none", LongTerm: "explicit"},
		{PluginPPID: "removed-plugin", Output: "none", LongTerm: "explicit"},
	} {
		if err := svc.MemoryV2.Service.SavePluginPolicy(context.Background(), &policy); err != nil {
			t.Fatal(err)
		}
	}
	h := server.New()
	h.GET("/catalog", svc.ListPluginMemoryCatalog)
	res := ut.PerformRequest(h.Engine, "GET", "/catalog", nil)
	var result struct {
		Status int                `json:"status"`
		Data   []pluginPolicyView `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result.Status != 0 {
		t.Fatalf("invalid catalog: %s %v", res.Body.String(), err)
	}
	found := map[string]pluginPolicyView{}
	for _, row := range result.Data {
		found[row.Name] = row
	}
	if !found["active"].Active || !found["active"].Installed || found["active"].Current.LongTerm != "extract" {
		t.Fatalf("active plugin lost: %+v", found["active"])
	}
	disabled := found["disabled"]
	if disabled.Active || !disabled.Installed || disabled.PPID != disabledID || disabled.Source != "override" || disabled.Current.Output != "none" {
		t.Fatalf("disabled override lost: %+v", disabled)
	}
	orphan := found["removed-plugin"]
	if orphan.Installed || orphan.Active || orphan.Current.Output != "none" {
		t.Fatalf("orphan policy lost: %+v", orphan)
	}
}
