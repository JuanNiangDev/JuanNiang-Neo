// Package modules 定义 Memory V2 的纯数据模型与边界 DTO。
package modules

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

type Scope string

const (
	ScopeChatArea    Scope = "chat_area"
	ScopeAgentGlobal Scope = "agent_global"
)

type MemoryKind string

const (
	KindFact             MemoryKind = "fact"
	KindProfile          MemoryKind = "profile"
	KindEpisode          MemoryKind = "episode"
	KindRelationship     MemoryKind = "relationship"
	KindState            MemoryKind = "state"
	KindGroupCulture     MemoryKind = "group_culture"
	KindLegacySummary    MemoryKind = "legacy_summary"
	KindResponseStrategy MemoryKind = "response_strategy"
)

type MemoryLayer string

const (
	LayerShort MemoryLayer = "short"
	LayerLong  MemoryLayer = "long"
)

type MemoryStatus string

const (
	StatusCandidate  MemoryStatus = "candidate"
	StatusActive     MemoryStatus = "active"
	StatusSuperseded MemoryStatus = "superseded"
	StatusDisabled   MemoryStatus = "disabled"
	StatusDormant    MemoryStatus = "dormant"
	StatusExpired    MemoryStatus = "expired"
)

type Consumer string

const (
	ConsumerAgent      Consumer = "agent"
	ConsumerRelevance  Consumer = "relevance"
	ConsumerModeration Consumer = "moderation"
)

type JSONMap map[string]any

func (m JSONMap) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	return string(b), err
}

func (m *JSONMap) Scan(value any) error {
	if value == nil {
		*m = JSONMap{}
		return nil
	}
	var b []byte
	switch v := value.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return nil
	}
	return json.Unmarshal(b, m)
}

// MemoryItem 是可召回的原子事实、事件或有时效状态。
type MemoryItem struct {
	ID                 string         `gorm:"primaryKey;type:uuid" json:"id"`
	Scope              Scope          `gorm:"not null;index:idx_memory_scope_status" json:"scope"`
	ChatAreaID         string         `gorm:"index" json:"chat_area_id,omitempty"`
	SubjectUserID      *int64         `gorm:"index" json:"subject_user_id,omitempty"`
	Kind               MemoryKind     `gorm:"not null;index" json:"kind"`
	Layer              MemoryLayer    `gorm:"not null;default:'long';index" json:"layer"`
	FactKey            string         `gorm:"index" json:"fact_key,omitempty"`
	Content            string         `gorm:"type:text;not null" json:"content"`
	Status             MemoryStatus   `gorm:"not null;index:idx_memory_scope_status" json:"status"`
	EffectiveStatus    MemoryStatus   `gorm:"-" json:"effective_status"`
	Confidence         float64        `gorm:"not null;default:0.5" json:"confidence"`
	Importance         float64        `gorm:"not null;default:0.5;index" json:"importance"`
	Version            int            `gorm:"not null;default:1" json:"version"`
	SupersedesID       *string        `gorm:"type:uuid;index" json:"supersedes_id,omitempty"`
	PluginPPID         string         `gorm:"column:plugin_ppid;index" json:"plugin_ppid,omitempty"`
	PluginExecutionID  *string        `gorm:"type:uuid;index" json:"plugin_execution_id,omitempty"`
	IdempotencyKey     string         `gorm:"index" json:"idempotency_key,omitempty"`
	Metadata           JSONMap        `gorm:"type:jsonb;default:'{}'" json:"metadata,omitempty"`
	Strength           float64        `gorm:"not null;default:1;index" json:"strength"`
	EffectiveStrength  float64        `gorm:"-" json:"effective_strength"`
	StrengthUpdatedAt  time.Time      `gorm:"index" json:"strength_updated_at"`
	DecayDays          int            `gorm:"not null;default:200" json:"decay_days"`
	Protection         float64        `gorm:"not null;default:0" json:"protection"`
	ReinforcementCount int            `gorm:"not null;default:0" json:"reinforcement_count"`
	PinnedAt           *time.Time     `gorm:"index" json:"pinned_at,omitempty"`
	DormantAt          *time.Time     `gorm:"index" json:"dormant_at,omitempty"`
	GraceExpiresAt     *time.Time     `gorm:"index" json:"grace_expires_at,omitempty"`
	ValidFrom          *time.Time     `json:"valid_from,omitempty"`
	ExpiresAt          *time.Time     `gorm:"index" json:"expires_at,omitempty"`
	LastRecalledAt     *time.Time     `gorm:"index" json:"last_recalled_at,omitempty"`
	CreatedAt          time.Time      `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          gorm.DeletedAt `gorm:"index" json:"-"`
}

func (MemoryItem) TableName() string { return "memory_items" }

// MemorySource 保存原子记忆的可审计来源，不复制插件完整输出。
type MemorySource struct {
	ID                string     `gorm:"primaryKey;type:uuid" json:"id"`
	MemoryItemID      string     `gorm:"type:uuid;not null;index" json:"memory_item_id"`
	ChatRecordID      *int64     `gorm:"index" json:"chat_record_id,omitempty"`
	OneBotMessageID   string     `gorm:"index" json:"onebot_message_id,omitempty"`
	PluginExecutionID *string    `gorm:"type:uuid;index" json:"plugin_execution_id,omitempty"`
	PluginPPID        string     `gorm:"column:plugin_ppid;index" json:"plugin_ppid,omitempty"`
	SourceType        string     `gorm:"not null;default:'conversation';index" json:"source_type"`
	SourceTime        time.Time  `gorm:"index" json:"source_time"`
	ContentHash       string     `gorm:"not null;index" json:"content_hash"`
	RevokedAt         *time.Time `gorm:"index" json:"revoked_at,omitempty"`
	RevokedByUserID   *int64     `gorm:"index" json:"revoked_by_user_id,omitempty"`
	RevokeReason      string     `json:"revoke_reason,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

func (MemorySource) TableName() string { return "memory_sources" }

// MemoryWorkingState 保存 ChatArea 工作摘要及其覆盖游标。
type MemoryWorkingState struct {
	ID                  string   `gorm:"primaryKey;type:uuid"`
	ChatAreaID          string   `gorm:"not null;uniqueIndex"`
	Summary             string   `gorm:"type:text"`
	CoveredChatRecordID int64    `gorm:"not null;default:0"`
	CoveredObservations []string `gorm:"type:jsonb;serializer:json" json:"-"`
	MessageCount        int      `gorm:"not null;default:0"`
	UpdatedAt           time.Time
}

func (MemoryWorkingState) TableName() string { return "memory_working_states" }

type JobStatus string

const (
	JobPending JobStatus = "pending"
	JobRunning JobStatus = "running"
	JobDone    JobStatus = "done"
	JobFailed  JobStatus = "failed"
)

// MemoryFormationJob 是带租约、可重试的每 ChatArea 形成任务。
type MemoryFormationJob struct {
	ID             string     `gorm:"primaryKey;type:uuid"`
	ChatAreaID     string     `gorm:"not null;index"`
	Status         JobStatus  `gorm:"not null;index"`
	IdempotencyKey string     `gorm:"not null;uniqueIndex"`
	Attempts       int        `gorm:"not null;default:0"`
	AvailableAt    time.Time  `gorm:"not null;index"`
	LeaseUntil     *time.Time `gorm:"index"`
	LastError      string     `gorm:"type:text"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (MemoryFormationJob) TableName() string { return "memory_formation_jobs" }

type OutboxOperation string

const (
	OutboxUpsert OutboxOperation = "upsert"
	OutboxDelete OutboxOperation = "delete"
)

// MemoryIndexOutbox 可靠地把 PG 真相同步到可重建的 RAG 索引。
type MemoryIndexOutbox struct {
	ID           string          `gorm:"primaryKey;type:uuid" json:"id"`
	MemoryItemID string          `gorm:"type:uuid;not null;index" json:"memory_item_id"`
	Operation    OutboxOperation `gorm:"not null" json:"operation"`
	Namespace    string          `gorm:"not null;index" json:"namespace"`
	Content      string          `gorm:"type:text" json:"content"`
	Status       JobStatus       `gorm:"not null;index" json:"status"`
	Attempts     int             `gorm:"not null;default:0" json:"attempts"`
	AvailableAt  time.Time       `gorm:"not null;index" json:"available_at"`
	LeaseUntil   *time.Time      `gorm:"index" json:"lease_until"`
	LastError    string          `gorm:"type:text" json:"last_error"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

func (MemoryIndexOutbox) TableName() string { return "memory_index_outbox" }

// AgentPersonaItem 保存经管理员管理的表达风格与自传记忆。核心人格属于 Prompt。
type AgentPersonaItem struct {
	ID         string         `gorm:"primaryKey;type:uuid" json:"id"`
	Layer      string         `gorm:"not null;index" json:"layer"`
	Content    string         `gorm:"type:text;not null" json:"content"`
	Status     MemoryStatus   `gorm:"not null;index" json:"status"`
	Confidence float64        `gorm:"not null;default:1" json:"confidence"`
	Source     string         `gorm:"index" json:"source"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
	DeletedAt  gorm.DeletedAt `gorm:"index" json:"-"`
}

func (AgentPersonaItem) TableName() string { return "agent_persona_items" }

// MemoryPolicy 保存全局默认或单 ChatArea 覆盖策略。
type MemoryPolicy struct {
	WorkingResetAt       *time.Time `json:"-"`
	ID                   string     `gorm:"primaryKey;type:uuid" json:"id"`
	ScopeKey             string     `gorm:"not null;uniqueIndex" json:"scope_key"`
	ChatAreaID           string     `gorm:"index" json:"chat_area_id,omitempty"`
	WorkingTTLSeconds    int64      `gorm:"not null;default:604800" json:"working_ttl_seconds"`
	WorkingWindow        int        `gorm:"not null;default:100" json:"working_window"`
	FormationThreshold   int        `gorm:"not null;default:20" json:"formation_threshold"`
	IdleFormationSeconds int64      `gorm:"not null;default:120" json:"idle_formation_seconds"`
	PluginOutput         string     `gorm:"not null;default:'working'" json:"plugin_output"`
	PluginLongTerm       string     `gorm:"not null;default:'explicit'" json:"plugin_long_term"`
	ShortDecayDays       int        `gorm:"not null;default:30" json:"short_decay_days"`
	LongDecayDays        int        `gorm:"not null;default:200" json:"long_decay_days"`
	ProtectionLine       float64    `gorm:"not null;default:0.5" json:"protection_line"`
	DormantThreshold     float64    `gorm:"not null;default:0.1" json:"dormant_threshold"`
	DormantGraceDays     int        `gorm:"not null;default:30" json:"dormant_grace_days"`
	Enabled              bool       `gorm:"not null;default:true" json:"enabled"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

func (MemoryPolicy) TableName() string { return "memory_policies" }

// PluginMemoryPolicy 保存管理员对单个插件的记忆策略覆盖。插件 manifest 仍是
// 默认声明；这里的 none/explicit 可以进一步收紧，不能绕过单次 memory=none。
type PluginMemoryPolicy struct {
	ID         string    `gorm:"primaryKey;type:uuid" json:"id"`
	PluginPPID string    `gorm:"column:plugin_ppid;not null;uniqueIndex" json:"plugin_ppid"`
	Output     string    `gorm:"not null;default:'working'" json:"output"`
	LongTerm   string    `gorm:"not null;default:'explicit'" json:"long_term"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (PluginMemoryPolicy) TableName() string { return "plugin_memory_policies" }

// PluginExecution 记录插件调用链与归属，不复制完整插件输出。
type PluginExecution struct {
	ID                string     `gorm:"primaryKey;type:uuid" json:"id"`
	PluginPPID        string     `gorm:"column:plugin_ppid;not null;index" json:"plugin_ppid"`
	PluginName        string     `gorm:"not null;index" json:"plugin_name"`
	PluginVersion     string     `json:"plugin_version"`
	TriggerChatAreaID string     `gorm:"index" json:"trigger_chat_area_id,omitempty"`
	TriggerUserID     *int64     `gorm:"index" json:"trigger_user_id,omitempty"`
	TriggerMessageID  string     `gorm:"index" json:"trigger_message_id,omitempty"`
	Entry             string     `gorm:"not null;index" json:"entry"`
	ParentExecutionID *string    `gorm:"type:uuid;index" json:"parent_execution_id,omitempty"`
	Status            string     `gorm:"not null;index" json:"status"`
	StartedAt         time.Time  `gorm:"not null" json:"started_at"`
	FinishedAt        *time.Time `json:"finished_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (PluginExecution) TableName() string { return "plugin_executions" }

// WorkingMessage 是 Redis 中可丢失的按 ChatArea 工作窗口消息。
type WorkingMessage struct {
	ObservationID    string    `json:"observation_id,omitempty"`
	ResponseFeedback bool      `json:"response_feedback,omitempty"`
	Role             string    `json:"role"`
	Content          string    `json:"content"`
	Source           string    `json:"source"`
	SourceRef        string    `json:"source_ref,omitempty"`
	Name             string    `json:"name,omitempty"`
	UserID           int64     `json:"user_id,omitempty"`
	MessageID        string    `json:"message_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	Metadata         JSONMap   `json:"metadata,omitempty"`
}

// ObserveTurnRequest 描述已持久化消息或群聊短期旁听。
type ObserveTurnRequest struct {
	ChatAreaID     string
	ChatRecordID   *int64
	Message        WorkingMessage
	AllowFormation bool
}

// PluginMemoryProposal 是插件显式提交的结构化长期记忆候选。
type PluginMemoryProposal struct {
	ExecutionID   string
	ChatAreaID    string
	PluginPPID    string
	Kind          MemoryKind
	Content       string
	DedupeKey     string
	TTL           time.Duration
	SubjectUserID *int64
	Importance    float64
}

// RecallRequest 强制消费者提供作用域、预算和截止时间。
type RecallRequest struct {
	ChatAreaID               string
	CurrentUserID            int64
	ParticipantUserIDs       []int64
	ExcludeWorkingMessageIDs []string // 已在本轮输入中的消息，在计入预算前排除副本
	Query                    string
	Consumer                 Consumer
	AllowedKinds             []MemoryKind
	TokenBudget              int
	Timeout                  time.Duration
}

type RecallEntry struct {
	ID         string
	Kind       MemoryKind
	Content    string
	Source     string
	Confidence float64
	Importance float64
	Strength   float64
	Protected  bool
	Pinned     bool
	Score      float64
	ExpiresAt  *time.Time
}

type RecallBundle struct {
	Persona            []RecallEntry
	ResponseStrategies []RecallEntry
	Items              []RecallEntry
	Working            []WorkingMessage
	Tokens             int
}

// MigrationStatus 汇总 V1 导入结果与 V2 后台队列状态，供管理面判断迁移
// 是否收敛。旧表是否存在仅表示仍可回滚，不代表迁移失败。
type MigrationStatus struct {
	LastRun                 *MemoryMigrationRun `json:"last_run,omitempty"`
	ImportedLegacySummaries int64               `json:"imported_legacy_summaries"`
	ImportedStyleCandidates int64               `json:"imported_style_candidates"`
	PendingFormation        int64               `json:"pending_formation"`
	RunningFormation        int64               `json:"running_formation"`
	PendingOutbox           int64               `json:"pending_outbox"`
	RunningOutbox           int64               `json:"running_outbox"`
	FailedOutbox            int64               `json:"failed_outbox"`
}

type FormationProposal struct {
	Action        string      `json:"action"`
	Kind          MemoryKind  `json:"kind"`
	Layer         MemoryLayer `json:"layer,omitempty"`
	FactKey       string      `json:"fact_key"`
	Content       string      `json:"content"`
	SourceRefs    []string    `json:"source_refs,omitempty"`
	FeedbackQuote string      `json:"feedback_quote,omitempty"`
	SubjectUserID *int64      `json:"subject_user_id,omitempty"`
	Confidence    float64     `json:"confidence"`
	Importance    float64     `json:"importance"`
	TTLSeconds    int64       `json:"ttl_seconds,omitempty"`
}

// MemoryMigrationRecord 保存来源去重与配置转换结果，旧表保持只读。
type MemoryMigrationRecord struct {
	SourceKey string    `gorm:"primaryKey" json:"source_key"`
	TargetID  string    `json:"target_id"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
	Metadata  JSONMap   `gorm:"type:jsonb" json:"metadata,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func (MemoryMigrationRecord) TableName() string { return "memory_migration_records" }

// MemoryMigrationRun 保存 CLI 迁移的可观测结果。
type MemoryMigrationRun struct {
	ID         string     `gorm:"primaryKey;type:uuid" json:"id"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Status     string     `json:"status"`
	Added      int        `json:"added"`
	Reused     int        `json:"reused"`
	Skipped    int        `json:"skipped"`
	Failed     int        `json:"failed"`
}

func (MemoryMigrationRun) TableName() string { return "memory_migration_runs" }

// ManagementEvent 仅由可信群管理执行边界提交，失败操作不能调用。
type ManagementEvent struct {
	ID, ChatAreaID, Kind, Content string
	RecordID, UserID              int64
	Duration                      int
	At                            time.Time
}
