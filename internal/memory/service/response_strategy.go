package service

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"JuanNiang-Neo/internal/memory/modules"
)

const responseStrategyPrefix string = "response_strategy:"

var responseStrategyContent = map[string]map[string]string{
	"response_detail": {
		"brief":    "优先用简短回复，保留必要细节。",
		"detailed": "用户问到原理或操作时，说明必要的细节和理由。",
	},
	"response_structure": {
		"conclusion_first": "先给结论，再按需解释。",
		"steps_first":      "解释操作任务时，优先给可执行的步骤。",
		"diagnosis_first":  "排查问题时，先说最可能的原因，再给验证步骤。",
	},
	"clarification": {
		"ask_first": "请求确有歧义时，先简短确认影响结果的关键信息。",
	},
	"examples": {
		"include_example": "解释新概念时，给一个简短例子。",
		"omit_example":    "解释概念时优先直述，用户需要时再展开例子。",
	},
}

var futureFeedback = regexp.MustCompile(`以后|今后|下次|往后|之后|后续|每次|平时|将来|默认|从现在起`)

// ObserveResponseFeedback 在原文落库后追加用于学习的证据，独立于入口旁听快照。
func (s *Service) ObserveResponseFeedback(ctx context.Context, req modules.ObserveTurnRequest) error {
	if req.ChatRecordID == nil || *req.ChatRecordID <= 0 || req.Message.Role != "user" || req.Message.Source != "user" ||
		req.Message.UserID <= 0 || req.Message.MessageID == "" || !futureFeedback.MatchString(req.Message.Content) || isSensitive(req.Message.Content) {
		return nil
	}
	req.Message.ResponseFeedback = true
	req.AllowFormation = true
	return s.ObserveTurn(ctx, req)
}

// formResponseStrategy 校验模型选出的应答方式，从原文确定成员和待绑定的证据。
func formResponseStrategy(proposal modules.FormationProposal, messages []modules.WorkingMessage) (modules.FormationProposal, *modules.MemorySource) {
	content := responseStrategyContent[proposal.FactKey][proposal.Content]
	quote := strings.TrimSpace(proposal.FeedbackQuote)
	if content == "" || len(proposal.SourceRefs) != 1 || utf8.RuneCountInString(quote) > 160 || !futureFeedback.MatchString(quote) || isSensitive(quote) {
		return proposal, nil
	}
	ref := strings.TrimSpace(proposal.SourceRefs[0])
	number, ok := strings.CutPrefix(ref, "m")
	index, err := strconv.Atoi(number)
	if !ok || err != nil || index < 1 || index > len(messages) {
		return proposal, nil
	}
	message := messages[index-1]
	if message.Role != "user" || message.Source != "user" || !message.ResponseFeedback || message.UserID <= 0 ||
		message.MessageID == "" || !strings.Contains(message.Content, quote) || isSensitive(message.Content) {
		return proposal, nil
	}
	proposal.FactKey = responseStrategyPrefix + proposal.FactKey
	proposal.Content = content
	proposal.SubjectUserID = &message.UserID
	proposal.Layer = modules.LayerShort
	proposal.Confidence, proposal.Importance, proposal.TTLSeconds = 0.9, 0.6, 0
	source := newSource(nil, message.MessageID, "", message.Content, message.CreatedAt)
	source.SourceType = "user"
	return proposal, &source
}

func isCanonicalResponseStrategy(item modules.MemoryItem) bool {
	key, ok := strings.CutPrefix(item.FactKey, responseStrategyPrefix)
	if !ok || item.PluginPPID != "" {
		return false
	}
	for _, text := range responseStrategyContent[key] {
		if item.Content == text {
			return true
		}
	}
	return false
}
