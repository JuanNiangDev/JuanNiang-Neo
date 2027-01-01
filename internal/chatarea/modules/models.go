// Package modules 定义 ChatArea 审计与统计的数据契约。
package modules

import (
	"time"

	"JuanNiang-Neo/internal/core/models"
)

const (
	Agent  string = "agent"
	Plugin string = "plugin"
)

// Interaction 是一个执行在特定 ChatArea 中的可见投影。
type Interaction struct {
	ChatAreaID    string     `json:"chat_area_id" gorm:"type:uuid;primaryKey;index:idx_interaction_list,priority:1"`
	ID            string     `json:"id" gorm:"type:uuid;primaryKey;index"`
	Kind          string     `json:"kind" gorm:"not null;index:idx_interaction_list,priority:2"`
	Status        string     `json:"status" gorm:"not null"`
	UserID        int64      `json:"user_id,omitempty"`
	Entry         string     `json:"entry,omitempty"`
	PluginName    string     `json:"plugin_name,omitempty"`
	PluginVersion string     `json:"plugin_version,omitempty"`
	PluginPPID    string     `json:"plugin_ppid,omitempty" gorm:"column:plugin_ppid"`
	TokenCount    int64      `json:"token_count"`
	UsageRecorded bool       `json:"-"`
	StartedAt     time.Time  `json:"started_at" gorm:"index:idx_interaction_list,priority:3"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}

func (Interaction) TableName() string { return "chat_area_interactions" }

// Event 保存工具、执行或投递回执。消息正文通过当前区域的证据投影读取。
type Event struct {
	ID                int64     `json:"-" gorm:"primaryKey"`
	ChatAreaID        string    `json:"-" gorm:"type:uuid;not null;uniqueIndex:idx_interaction_event,priority:1"`
	InteractionID     string    `json:"-" gorm:"type:uuid;not null;uniqueIndex:idx_interaction_event,priority:2"`
	Key               string    `json:"-" gorm:"not null;uniqueIndex:idx_interaction_event,priority:3"`
	Kind              string    `json:"kind"`
	Status            string    `json:"status,omitempty"`
	Name              string    `json:"name,omitempty"`
	CallID            string    `json:"call_id,omitempty"`
	ExecutionID       string    `json:"execution_id,omitempty"`
	ParentExecutionID string    `json:"parent_execution_id,omitempty"`
	TargetType        string    `json:"target_type,omitempty"`
	TargetID          int64     `json:"target_id,omitempty"`
	MessageID         int64     `json:"message_id,omitempty"`
	RecordID          *int64    `json:"record_id,omitempty"`
	MetadataOnly      bool      `json:"-"`
	Arguments         string    `json:"arguments,omitempty"`
	Result            string    `json:"result,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

func (Event) TableName() string { return "chat_area_interaction_events" }

type EventView struct {
	Event
	Content   string `json:"content,omitempty"`
	Forgotten bool   `json:"forgotten,omitempty"`
	Redacted  bool   `json:"redacted,omitempty"`
}

type Detail struct {
	Interaction
	Events []EventView `json:"events"`
}

type Filter struct {
	Kind, Status  string
	From, Through time.Time
	Limit, Offset int
}

// Cutover 记录统计开始时间和旧逐消息归档上界。
type Cutover struct {
	ID          int       `gorm:"primaryKey;autoIncrement:false"`
	StartedAt   time.Time `json:"started_at"`
	LegacyMaxID int64     `json:"-"`
}

func (Cutover) TableName() string { return "chat_area_cutovers" }

type Day struct {
	ChatAreaID string `json:"-" gorm:"primaryKey;type:uuid"`
	Date       string `json:"date" gorm:"primaryKey"`
	Messages   int64  `json:"messages"`
	Tokens     int64  `json:"tokens"`
}

func (Day) TableName() string { return "chat_area_daily_stats" }

type MemberDay struct {
	ChatAreaID string `gorm:"primaryKey;type:uuid"`
	Date       string `gorm:"primaryKey"`
	UserID     int64  `gorm:"primaryKey;autoIncrement:false"`
	Messages   int64
	Name       string
	LastSeenAt time.Time
}

func (MemberDay) TableName() string { return "chat_area_member_daily_stats" }

type WordDay struct {
	ChatAreaID string `gorm:"primaryKey;type:uuid"`
	Date       string `gorm:"primaryKey"`
	Word       string `gorm:"primaryKey"`
	Count      int64
}

func (WordDay) TableName() string { return "chat_area_word_daily_stats" }

// MessageReceipt 仅用于入站去重。正文和逐消息分词均不落库。
type MessageReceipt struct {
	ChatAreaID string `gorm:"type:uuid;primaryKey"`
	MessageID  int64  `gorm:"primaryKey;autoIncrement:false"`
	ReceivedAt time.Time
}

func (MessageReceipt) TableName() string { return "chat_area_message_receipts" }

type Message struct {
	AreaType                    models.AreaType
	TargetID, UserID, MessageID int64
	Name, Text                  string
	At, ReceivedAt              time.Time
}

type Sample struct {
	Area models.ChatArea
	Message
	Date  string
	Words []string
}

type Member struct {
	UserID   int64  `json:"user_id"`
	Name     string `json:"name"`
	Messages int64  `json:"messages"`
}

type Word struct {
	Word  string `json:"word"`
	Count int64  `json:"count"`
}

type Point struct {
	Date     string `json:"date"`
	Messages *int64 `json:"messages"`
	Tokens   *int64 `json:"tokens"`
}

type Statistics struct {
	StartedAt  time.Time `json:"started_at"`
	Days       []Point   `json:"days"`
	TopMembers []Member  `json:"top_members"`
}

type Snapshot struct {
	AreaID           string          `json:"chat_area_id"`
	AreaType         models.AreaType `json:"area_type"`
	TargetID         int64           `json:"target_id"`
	TokenUsage       int64           `json:"token_usage"`
	Metadata         models.JSONMap  `json:"metadata"`
	RefreshedAt      *time.Time      `json:"refreshed_at"`
	RefreshAttemptAt *time.Time      `json:"refresh_attempt_at"`
	RefreshFailed    bool            `json:"refresh_failed"`
}

// PluginRun 保存执行状态，供晚到的跨区域回执读取。
type PluginRun struct {
	ID         string `gorm:"type:uuid;primaryKey"`
	Status     string
	FinishedAt *time.Time
}

func (PluginRun) TableName() string { return "chat_area_plugin_runs" }

// EvidenceFilter 限定当前 ChatArea 内的全部原文证据。
type EvidenceFilter struct {
	Source        string
	Status        string
	From, Through time.Time
	Limit, Offset int
}

// EvidenceView 在查询时统一应用撤销与脱敏规则。
type EvidenceView struct {
	ID              int64      `json:"id"`
	ChatAreaID      string     `json:"chat_area_id"`
	UserID          int64      `json:"user_id"`
	Role            string     `json:"role"`
	Source          string     `json:"source"`
	SourceRef       string     `json:"source_ref"`
	Content         string     `json:"content"`
	ToolSummary     string     `json:"tool_summary,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ForgottenAt     *time.Time `json:"forgotten_at,omitempty"`
	ReferencedCount int64      `json:"referenced_count"`
	Redacted        bool       `json:"redacted"`
}
