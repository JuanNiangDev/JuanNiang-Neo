package modules

import "strings"

// CanonicalFactKey 仅归一已知同义槽位，不凭内容相似度合并不同活动或插件业务键。
func CanonicalFactKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	switch key {
	case "regular_meeting_time", "recurring_meeting_time":
		return "meeting_time"
	case "robot_nickname", "bot_alias", "robot_alias":
		return "bot_nickname"
	case "preferred_nickname", "preferred_address":
		return "preferred_name"
	}
	return key
}

// FactKeyAliases 返回相同语义的有限键集，用于惰性收敛旧形成条目。
func FactKeyAliases(key string) []string {
	key = CanonicalFactKey(key)
	switch key {
	case "meeting_time":
		return []string{key, "regular_meeting_time", "recurring_meeting_time"}
	case "bot_nickname":
		return []string{key, "robot_nickname", "bot_alias", "robot_alias"}
	case "preferred_name":
		return []string{key, "preferred_nickname", "preferred_address"}
	}
	return []string{key}
}
