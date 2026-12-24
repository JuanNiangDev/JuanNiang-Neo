package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
)

// SessionManager 管理会话元数据、原文证据和 Token 统计。
// 同时维护两份数据：
//   - Postgres: Session 表 (会话元数据 + token 计数)
//   - Postgres: ChatRecord 表 (原始聊天记录，作为持久化存档)
type SessionManager struct {
	dao       *dao.SessionDAO
	recordDAO *dao.ChatRecordDAO
	dailyDAO  *dao.TokenUsageDailyDAO
}

func NewSessionManager(dao *dao.SessionDAO, recordDAO *dao.ChatRecordDAO, dailyDAO *dao.TokenUsageDailyDAO) *SessionManager {
	return &SessionManager{dao: dao, recordDAO: recordDAO, dailyDAO: dailyDAO}
}

func (sm *SessionManager) GetOrCreate(ctx context.Context, chatAreaID string) (*models.Session, error) {
	return sm.dao.GetOrCreate(ctx, chatAreaID)
}

func (sm *SessionManager) GetByID(ctx context.Context, id string) (*models.Session, error) {
	return sm.dao.GetByID(ctx, id)
}

// RecordTokenUsage 累加 Token 用量，同时写入两份账本：
//   - 会话总账：Session.TokenUsage（该会话的历史总开销）
//   - 每日统计：TokenUsageDaily（按自然日 YYYY-MM-DD 聚合，跨全部会话）
func (sm *SessionManager) RecordTokenUsage(ctx context.Context, sessionID string, tokens int64) error {
	if tokens <= 0 {
		return nil
	}
	if err := sm.dao.AddTokenUsage(ctx, sessionID, tokens); err != nil {
		return err
	}
	if sm.dailyDAO != nil {
		return sm.dailyDAO.AddTokenUsage(ctx, time.Now().Format("2006-01-02"), tokens)
	}
	return nil
}

// ListSessions 列出所有会话。
func (sm *SessionManager) ListSessions(ctx context.Context) ([]models.Session, error) {
	return sm.dao.List(ctx)
}

// DeleteSession 删除会话。
func (sm *SessionManager) DeleteSession(ctx context.Context, id string) error {
	return sm.dao.Delete(ctx, id)
}

// AppendRecord 将原始聊天记录持久化到 DB (chat_records 表)。
// Session 仅保存会话元数据与累计用量；Agent 上下文由 Memory V2 管理，
// 本方法写入 Postgres 作为持久化存档, 即便 Redis 重启或 Compact 摘要后, 仍可回溯原始对话。
func (sm *SessionManager) AppendRecord(ctx context.Context, chatAreaID string, userID int64, role, content string, tokenCount int, toolCalls models.JSONMap) error {
	_, err := sm.AppendRecordWithSource(ctx, chatAreaID, userID, role, content, tokenCount, toolCalls, "", "", nil)
	return err
}

// AppendRecordWithSource 持久化带来源的聊天记录并返回实际记录。
// source 为空时按 role 推断 user/agent；sourceRef 非空时启用幂等写入。
func (sm *SessionManager) AppendRecordWithSource(
	ctx context.Context,
	chatAreaID string,
	userID int64,
	role, content string,
	tokenCount int,
	toolCalls models.JSONMap,
	source, sourceRef string,
	metadata models.JSONMap,
) (*models.ChatRecord, error) {
	if sm.recordDAO == nil {
		return nil, nil
	}
	if source == "" {
		if role == "user" {
			source = models.ChatSourceUser
		} else {
			source = models.ChatSourceAgent
		}
	}
	record := &models.ChatRecord{
		ChatAreaID:  chatAreaID,
		UserID:      userID,
		Role:        role,
		Content:     content,
		ContentHash: chatRecordContentHash(content),
		TokenCount:  tokenCount,
		ToolCalls:   toolCalls,
		Source:      source,
		SourceRef:   sourceRef,
		Metadata:    metadata,
	}
	written, err := sm.recordDAO.CreateIfSourceAbsent(ctx, record)
	if err != nil {
		return nil, err
	}
	if !written {
		return nil, nil
	}
	return record, nil
}

func chatRecordContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}
