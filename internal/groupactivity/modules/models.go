// Package modules 定义主动群聊的数据契约。
package modules

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

type GroupIDs []int64

func (v GroupIDs) Value() (driver.Value, error) {
	if v == nil {
		return "[]", nil
	}
	b, e := json.Marshal(v)
	return string(b), e
}
func (v *GroupIDs) Scan(x any) error {
	var b []byte
	switch t := x.(type) {
	case string:
		b = []byte(t)
	case []byte:
		b = t
	case nil:
		*v = GroupIDs{}
		return nil
	default:
		return fmt.Errorf("invalid group IDs %T", x)
	}
	return json.Unmarshal(b, v)
}

type Config struct {
	ID             int       `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Enabled        bool      `json:"enabled"`
	IdleMinutes    int       `json:"idle_minutes"`
	QuietEnabled   bool      `json:"quiet_enabled"`
	QuietStart     string    `json:"quiet_start"`
	QuietEnd       string    `json:"quiet_end"`
	ExcludedGroups GroupIDs  `gorm:"type:jsonb" json:"excluded_groups"`
	ExtraPrompt    string    `gorm:"type:text" json:"extra_prompt"`
	EnabledAt      time.Time `json:"-"`
	Version        int64     `json:"-"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (Config) TableName() string { return "group_activity_configs" }

type State struct {
	GroupID        int64      `gorm:"primaryKey;autoIncrement:false" json:"group_id"`
	ChatAreaID     string     `gorm:"not null;index" json:"chat_area_id"`
	GroupName      string     `json:"group_name"`
	Cycle          string     `gorm:"not null" json:"-"`
	TriggeredCycle string     `json:"-"`
	ObservedFrom   time.Time  `json:"observed_from"`
	LastMemberAt   *time.Time `json:"last_member_at,omitempty"`
	LastPlatformAt *time.Time `json:"-"`
	Present        bool       `json:"present"`
	UpdatedAt      time.Time  `json:"-"`
	Status         string     `gorm:"-" json:"status"`
}

func (State) TableName() string { return "group_activity_states" }

type Receipt struct {
	GroupID   int64     `gorm:"primaryKey;autoIncrement:false"`
	MessageID int64     `gorm:"primaryKey;autoIncrement:false"`
	At        time.Time `gorm:"index"`
}

func (Receipt) TableName() string { return "group_activity_receipts" }

type Record struct {
	ID            string     `gorm:"primaryKey;type:uuid" json:"id"`
	GroupID       int64      `gorm:"uniqueIndex:idx_activity_cycle;index" json:"group_id"`
	Cycle         string     `gorm:"uniqueIndex:idx_activity_cycle" json:"-"`
	ChatAreaID    string     `gorm:"index" json:"chat_area_id"`
	GroupName     string     `json:"group_name"`
	LastMemberAt  *time.Time `json:"last_member_at,omitempty"`
	ConfigVersion int64      `json:"-"`
	Status        string     `gorm:"index" json:"status"`
	StartedAt     time.Time  `gorm:"index" json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	InteractionID string     `json:"interaction_id,omitempty"`
	Error         string     `json:"error,omitempty"`
	TokenCount    int64      `json:"token_count"`
	// 正文只引用 chat_records，列表和详情按撤销状态投影。
	EvidenceID *int64 `json:"-"`
	MessageID  int64  `json:"message_id,omitempty"`
	Content    string `gorm:"-" json:"content,omitempty"`
	Forgotten  bool   `gorm:"-" json:"forgotten"`
}

func (Record) TableName() string { return "group_activity_records" }

type Request struct {
	Record      Record
	ExtraPrompt string
	Guard       func(context.Context) error
}
type Result struct {
	Status, InteractionID, Error string
	Tokens                       int64
	EvidenceID                   *int64
	MessageID                    int64
}
type Filter struct {
	GroupID       int64
	Status        string
	From, Through time.Time
	Limit, Offset int
}
type Group struct {
	ID           int64
	Name, AreaID string
}

// Action 是可信执行边界的回执，不包含被处理消息的原文。
type Action struct {
	ViolationID   *uint  `gorm:"index" json:"violation_id,omitempty"`
	ToolCallID    string `json:"tool_call_id,omitempty"`
	ID            string `gorm:"primaryKey;type:uuid" json:"id"`
	GroupID       int64  `gorm:"index" json:"group_id"`
	ChatAreaID    string `gorm:"index" json:"chat_area_id"`
	UserID        int64  `json:"user_id"`
	MessageID     int64  `json:"message_id,omitempty"`
	Duration      int    `json:"duration,omitempty"`
	Kind          string `json:"kind"`
	Source        string `json:"source"`
	InteractionID string `gorm:"index" json:"interaction_id,omitempty"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
	// Summary 是已脱敏的操作说明；公开消息正文仍从 EvidenceID 读取。
	Summary            string    `gorm:"type:text" json:"summary"`
	EvidenceID         *int64    `json:"-"`
	CreatedAt          time.Time `json:"created_at"`
	ProjectionStatus   string    `gorm:"index" json:"projection_status"`
	ProjectionAttempts int       `json:"-"`
	NextProjectionAt   time.Time `json:"-"`
}

func (Action) TableName() string { return "group_management_actions" }
