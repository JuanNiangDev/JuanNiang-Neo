package agent

import "testing"

func TestParseMemoryRolloutConfig(t *testing.T) {
	values := map[string]string{
		"MEMORY_V2_ENABLED":       "true",
		"MEMORY_V2_SHADOW":        "true",
		"MEMORY_V2_PERCENT":       "0",
		"MEMORY_V2_ALLOWLIST":     " area-a,area-b ",
		"MEMORY_V1_WRITE_ENABLED": "false",
	}
	conf := parseMemoryRolloutConfig(func(key string) string { return values[key] })
	if !conf.shadow || conf.v1WriteEnabled || conf.percent != 0 {
		t.Fatalf("unexpected config: %+v", conf)
	}
	if !conf.active("area-a") || conf.active("area-c") {
		t.Fatal("allowlist must override a zero percent rollout")
	}
	if !conf.observe("area-c") {
		t.Fatal("shadow mode must observe non-rollout areas")
	}
}

func TestMemoryRolloutStablePercent(t *testing.T) {
	conf := defaultMemoryRolloutConfig()
	conf.percent = 37
	first := conf.active("chat-area-stable")
	for i := 0; i < 100; i++ {
		if conf.active("chat-area-stable") != first {
			t.Fatal("rollout assignment changed for the same ChatArea")
		}
	}
}
