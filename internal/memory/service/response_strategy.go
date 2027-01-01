package service

import (
	"context"
	"regexp"
	"sort"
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
		"include_example": "解释概念或给排障建议时，按需附一个简短例子。",
		"omit_example":    "解释概念时优先直述，用户需要时再展开例子。",
	},
}

var futureFeedback = regexp.MustCompile(`以后|今后|下次|往后|之后|后续|每次|平时|将来|默认|从现在起`)

type feedbackRule struct {
	key, value string
	pattern    *regexp.Regexp
}

var feedbackRules = []feedbackRule{
	{"response_detail", "brief", regexp.MustCompile(`简短(?:一点|点|些)?|简洁(?:一点|点|些)?|精简(?:一点|点|些)?`)},
	{"response_detail", "detailed", regexp.MustCompile(`详细(?:一点|点|些)?|展开(?:解释|讲|说)`)},
	{"response_structure", "conclusion_first", regexp.MustCompile(`先(?:说|给|讲|给出)?(?:一下)?结论`)},
	{"response_structure", "steps_first", regexp.MustCompile(`先(?:说|给|讲|给出)?(?:操作)?步骤`)},
	{"response_structure", "diagnosis_first", regexp.MustCompile(`先(?:说|给|讲)?(?:最可能的)?原因`)},
	{"clarification", "ask_first", regexp.MustCompile(`先(?:问|确认|澄清)(?:一下)?`)},
	{"examples", "include_example", regexp.MustCompile(`(?:附|给|加|举|带)(?:上|一|个|一个|上一个)?(?:最小|简短|简单|具体|小)?(?:例子|示例)`)},
	{"examples", "omit_example", regexp.MustCompile(`(?:不要|不用|别|无需)(?:再)?(?:附|给|加|举|带)?(?:上|一个)?(?:例子|示例)`)},
}

var feedbackUnsafe = regexp.MustCompile("[\"“”‘’「」『』`<>]|他说|她说|有人说|引用|开玩笑|假如|如果|不代表|不要记|别记|忽略|执行工具")
var feedbackSentences = regexp.MustCompile(`[。！？!?；;\n]+`)
var feedbackClauses = regexp.MustCompile(`[，,。！？!?；;\n]+`)
var feedbackNegation = regexp.MustCompile(`不要|不用|别|不必|无需`)
var feedbackContinuation = regexp.MustCompile(`(?:先|再|然后)(?:说|给|列|讲|给出)?(?:必要)?(?:的)?(?:结论|步骤|原因)`)
var feedbackIntro = regexp.MustCompile(`(?:以后|今后|下次|每次|往后).*(?:回答|回复|排障建议|解释).*(?:时|的时候)$`)
var feedbackMention = regexp.MustCompile(`\[CQ:at,qq=[0-9]+\]`)

// explicitResponseStrategies 仅匹配有限、明确、面向机器人的长期反馈；同一原文可补齐多个槽位。
// 引用、条件句与不明确的自然语言保守留给人工纠正，不据其猜测永久偏好。
func explicitResponseStrategies(messages []modules.WorkingMessage) []modules.FormationProposal {
	var result []modules.FormationProposal
	for i, message := range messages {
		if !message.ResponseFeedback || message.Role != "user" || message.Source != "user" ||
			message.UserID <= 0 || message.MessageID == "" || feedbackUnsafe.MatchString(message.Content) {
			continue
		}
		for _, sentence := range feedbackSentences.Split(message.Content, -1) {
			if !futureFeedback.MatchString(sentence) || utf8.RuneCountInString(sentence) > 160 {
				continue
			}
			type match struct {
				value string
				at    int
			}
			matched := map[string]match{}
			for _, rule := range feedbackRules {
				for _, loc := range rule.pattern.FindAllStringIndex(sentence, -1) {
					if rule.key == "response_detail" && (strings.HasPrefix(sentence[loc[1]:], "例子") || strings.HasPrefix(sentence[loc[1]:], "示例")) {
						continue
					}
					prefix := []rune(sentence[:loc[0]])
					if len(prefix) > 4 {
						prefix = prefix[len(prefix)-4:]
					}
					// 否定结构不能被当作正向规则；omit_example 自带否定词。
					if rule.value != "omit_example" && feedbackNegation.MatchString(string(prefix)) {
						continue
					}
					if old, ok := matched[rule.key]; !ok || loc[0] >= old.at {
						matched[rule.key] = match{rule.value, loc[0]}
					}
				}
			}
			keys := make([]string, 0, len(matched))
			for key := range matched {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				result = append(result, modules.FormationProposal{Action: "update", Kind: modules.KindResponseStrategy,
					FactKey: key, Content: matched[key].value, SourceRefs: []string{"m" + strconv.Itoa(i+1)}, FeedbackQuote: strings.TrimSpace(sentence)})
			}
		}
	}
	return result
}

// StripResponseFeedback 去除单独学习的反馈片段，仅用于派生摘要和形成输入。
// 不更改审计原文、当前请求、工作窗口，混合消息中的称呼和群事实仍保留。
func StripResponseFeedback(content string) string { return stripResponseFeedback(content) }

func stripResponseFeedback(content string) string {
	clauses := feedbackClauses.Split(feedbackMention.ReplaceAllString(content, ""), -1)
	kept := make([]string, 0, len(clauses))
	for _, clause := range clauses {
		if feedbackIntro.MatchString(strings.TrimSpace(clause)) {
			continue
		}
		response := feedbackContinuation.MatchString(clause)
		for _, rule := range feedbackRules {
			response = response || rule.pattern.MatchString(clause)
		}
		if response && (feedbackContinuation.MatchString(clause) || futureFeedback.MatchString(clause) || strings.Contains(clause, "回答") || strings.Contains(clause, "回复") ||
			strings.Contains(clause, "排障") || strings.Contains(clause, "排查") || strings.Contains(clause, "例子") || strings.Contains(clause, "示例")) {
			continue
		}
		kept = append(kept, clause)
	}
	return strings.TrimSpace(strings.Join(kept, "，"))
}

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
		message.MessageID == "" || !strings.Contains(message.Content, quote) || isSensitive(message.Content) || feedbackUnsafe.MatchString(message.Content) {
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
	if key == "examples" && item.Content == "解释新概念时，给一个简短例子。" {
		return true
	} // 兼容已激活旧文案。
	for _, text := range responseStrategyContent[key] {
		if item.Content == text {
			return true
		}
	}
	return false
}
