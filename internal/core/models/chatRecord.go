package models

import (
	"time"

	"gorm.io/gorm"
)

// ---------- Chat Record ----------

type ChatRecord struct {
	ID          int64    `gorm:"primaryKey;autoIncrement"`
	ChatAreaID  string   `gorm:"not null;index;uniqueIndex:idx_chat_records_source_ref,priority:1,where:source_ref <> ''"`
	ChatArea    ChatArea `gorm:"foreignKey:ChatAreaID"`
	UserID      int64    `gorm:"not null;index"`
	Role        string   `gorm:"not null;uniqueIndex:idx_chat_records_source_ref,priority:4"`
	Content     string   `gorm:"type:text"`
	ContentHash string   `gorm:"not null;default:'';index" json:"content_hash"`
	TokenCount  int      `gorm:"default:0"`
	ToolCalls   JSONMap  `gorm:"type:jsonb;default:'{}'"`
	// Source 标识消息由用户、主 Agent、插件或群管理模块产生。
	Source            string     `gorm:"not null;default:'agent';index;uniqueIndex:idx_chat_records_source_ref,priority:2"`
	SourceRef         string     `gorm:"index;uniqueIndex:idx_chat_records_source_ref,priority:3"`
	Metadata          JSONMap    `gorm:"type:jsonb;default:'{}'"`
	ForgottenAt       *time.Time `gorm:"index" json:"forgotten_at,omitempty"`
	ForgottenByUserID *int64     `gorm:"index" json:"forgotten_by_user_id,omitempty"`
	ForgetReason      string     `json:"forget_reason,omitempty"`
	CreatedAt         time.Time  `gorm:"index"`
	UpdatedAt         time.Time
	DeletedAt         gorm.DeletedAt `gorm:"index"`
}

const (
	ChatSourceUser     = "user"
	ChatSourceAgent    = "agent"
	ChatSourcePlugin   = "plugin"
	ChatSourceGroupMgr = "groupmgr"
	ChatSourceAudit    = "audit"
)

func (ChatRecord) TableName() string {
	return "chat_records"
}
