package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"JuanNiang-Neo/internal/memory/modules"
)

// FormationCatalog 提供区域内已存在的有限槽位目录，不跨区域、成员或插件取值。
func (s *Service) FormationCatalog(ctx context.Context, area string, messages []modules.WorkingMessage) ([]modules.MemoryItem, error) {
	users := make([]int64, 0)
	for _, message := range messages {
		if message.UserID > 0 && !slices.Contains(users, message.UserID) {
			users = append(users, message.UserID)
		}
	}
	return s.dao.FormationCatalog(ctx, area, users)
}

// formationSupport 使用真实观察身份计数；assistant 回声和同一消息重放不能强化群文化。
// 一次直接交互或显式允许提取的插件按原策略处理；纯旁听要求两名成员两条消息，
// 或同一成员至少三条不同消息，且仅允许群文化。
func formationSupport(proposal modules.FormationProposal, messages []modules.WorkingMessage) bool {
	if proposal.Kind == modules.KindProfile && (proposal.SubjectUserID == nil || *proposal.SubjectUserID <= 0) {
		return false
	}
	if cleaned := stripResponseFeedback(proposal.Content); cleaned != strings.TrimSpace(proposal.Content) && cleaned == "" {
		return false
	}
	selected := proposalMessages(proposal, messages)
	if len(selected) == 0 {
		return false
	}
	users, identities := map[int64]bool{}, map[string]bool{}
	for _, message := range selected {
		if message.Source == "plugin" {
			if allowed, _ := message.Metadata["allow_extract"].(bool); allowed {
				return true
			}
		}
		if message.Source != "user" || message.Role != "user" || message.ResponseFeedback {
			continue
		}
		if proposal.SubjectUserID != nil && *proposal.SubjectUserID != message.UserID {
			continue
		}
		if workingChatRecordID(message) > 0 {
			return true
		}
		if message.UserID <= 0 || message.MessageID == "" {
			continue
		}
		identities[fmt.Sprintf("%d:%s", message.UserID, message.MessageID)] = true
		users[message.UserID] = true
	}
	return proposal.Kind == modules.KindGroupCulture && proposal.SubjectUserID == nil &&
		((len(identities) >= 2 && len(users) >= 2) || len(identities) >= 3)
}

func proposalMessages(p modules.FormationProposal, messages []modules.WorkingMessage) []modules.WorkingMessage {
	var result []modules.WorkingMessage
	for i, message := range messages {
		if slices.Contains(p.SourceRefs, fmt.Sprintf("m%d", i+1)) && !message.ResponseFeedback {
			result = append(result, message)
		}
	}
	return result
}

func normalizeFormationKey(p modules.FormationProposal, catalog []modules.MemoryItem) string {
	key := modules.CanonicalFactKey(p.FactKey)
	contentKey := func(content string) string {
		content = strings.TrimRight(strings.TrimSpace(content), "。！？.!?")
		return strings.Map(func(r rune) rune {
			// 数字中的小数点、时间冒号、路径等标点可能改变事实，不能抹平。
			if unicode.IsSpace(r) || strings.ContainsRune("“”‘’「」『』", r) {
				return -1
			}
			return unicode.ToLower(r)
		}, content)
	}
	// 仅逐字事实的标点/空格差异可复用键；不按向量相似度覆盖不同事实。
	for _, item := range catalog {
		sameSubject := item.SubjectUserID == nil && p.SubjectUserID == nil ||
			item.SubjectUserID != nil && p.SubjectUserID != nil && *item.SubjectUserID == *p.SubjectUserID
		if sameSubject && item.Kind == p.Kind && contentKey(item.Content) == contentKey(p.Content) {
			return modules.CanonicalFactKey(item.FactKey)
		}
	}
	return key
}

// formationHasUserEvidence 避免仅有 assistant 回声、系统插件命令时仍调用模型。
func formationHasUserEvidence(messages []modules.WorkingMessage) bool {
	for _, message := range messages {
		if message.ResponseFeedback {
			return true
		}
		if message.Source == "plugin" {
			if allowed, _ := message.Metadata["allow_extract"].(bool); allowed {
				return true
			}
		}
		if message.Role == "user" && message.Source == "user" && !strings.HasPrefix(strings.TrimSpace(message.Content), "/") {
			return true
		}
	}
	return false
}

func appendFormationSupport(pending, window []modules.WorkingMessage) []modules.WorkingMessage {
	// 仅当本批包含旁听时补支持；普通直接交互不带额外历史形成开销。
	if !slices.ContainsFunc(pending, func(m modules.WorkingMessage) bool {
		return m.Role == "user" && m.Source == "user" && workingChatRecordID(m) == 0 && !m.ResponseFeedback
	}) {
		return pending
	}
	result := append([]modules.WorkingMessage(nil), pending...)
	seen := make(map[string]bool)
	for _, m := range pending {
		seen[observationID(m)] = true
	}
	for i, count := len(window)-1, 0; i >= 0 && count < 20; i-- {
		m := window[i]
		if m.Role != "user" || m.Source != "user" || m.ResponseFeedback || m.UserID <= 0 || m.MessageID == "" ||
			workingChatRecordID(m) > 0 || seen[observationID(m)] {
			continue
		}
		if allowed, ok := m.Metadata["allow_extract"].(bool); ok && !allowed {
			continue
		}
		result = append(result, m)
		seen[observationID(m)] = true
		count++
	}
	return result
}
