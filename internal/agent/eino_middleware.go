package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/adk"
	einotool "github.com/cloudwego/eino/components/tool"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/agent/tool"
	"JuanNiang-Neo/internal/groupactivity"
	"JuanNiang-Neo/internal/memory/modules"
)

// JuanNiangMiddleware 是 Eino ChatModelAgent 的自定义中间件，
// 实现动态指令注入、AgentLite 工具过滤、高危工具管理员校验和工具调用日志。
// DynamicInstruction 和 AgentLite 通过 context (MsgSessionCtx) 传递，
// 在 BeforeAgent 钩子中读取。
// 注：ACL 现仅管理聊天黑名单（在 handleMessage 阶段过滤消息），不再对工具调用做
// ACL 检查；但高危工具（群管理/请求处理/撤回）在 WrapInvokableToolCall 中强制
// 校验调用者为 Admins 列表内，防止 Agent 被提示词注入诱导执行敏感操作。
// 例外：机器人自主决策调用用户定向的 admin_only 工具时，若目标就是当前消息
// 发送者本人（自防御/自处理，如禁言骂它的人），同样放行——见 isAdminToolCallAllowed。
type JuanNiangMiddleware struct {
	*adk.BaseChatModelAgentMiddleware

	h   *HagoCenter
	msg *adapter.MessageEvent
}

// BeforeAgent 在 Agent 运行前注入动态 Instruction 和按需过滤工具列表（AgentLite）。
// DynamicInstruction 和 AgentLite 从 context 中读取（由 handleMessage 注入）。
// AgentLite 与正常模式一致（保留 ReAct 循环），仅过滤掉 MCP、沙箱与文生图工具。
func (m *JuanNiangMiddleware) BeforeAgent(
	ctx context.Context,
	runCtx *adk.ChatModelAgentContext,
) (context.Context, *adk.ChatModelAgentContext, error) {
	// 从 context 读取 per-message 指令（由 handleMessage 通过 WithMsgSessionCtx 注入）
	if sc := GetMsgSessionCtx(ctx); sc != nil {
		if sc.Activity != nil {
			if err := sc.Activity.Guard(ctx); err != nil {
				return ctx, runCtx, err
			}
		}
		if sc.DynamicInstruction != "" {
			runCtx.Instruction = sc.DynamicInstruction
		}
		if sc.AgentLite {
			runCtx.Tools = filterAgentLiteTools(ctx, m.h, runCtx.Tools)
		}
	}
	return ctx, runCtx, nil
}

// agentLiteDisabledToolNames 是 AgentLite 模式下禁用的内置工具名
// （沙箱相关 + 文生图）。MCP 工具通过 HagoCenter.MCP.HasTool 判定，全部禁用。
var agentLiteDisabledToolNames = map[string]bool{
	"create_sandbox": true,
	"list_sandboxes": true,
	"browser_search": true,
	"command_exec":   true,
	"code_exec":      true,
	"text_to_image":  true,
}

// filterAgentLiteTools 过滤 AgentLite 模式下不允许使用的工具：
// 保留 ReAct 循环与其余工具，仅禁用所有 MCP 工具、沙箱工具与文生图工具。
func filterAgentLiteTools(ctx context.Context, h *HagoCenter, tools []einotool.BaseTool) []einotool.BaseTool {
	kept := make([]einotool.BaseTool, 0, len(tools))
	for _, t := range tools {
		info, err := t.Info(ctx)
		if err != nil || info == nil {
			kept = append(kept, t) // 无法获取元数据时保守保留
			continue
		}
		if agentLiteDisabledToolNames[info.Name] {
			continue
		}
		if h.MCP != nil && h.MCP.HasTool(ctx, info.Name) {
			continue
		}
		kept = append(kept, t)
	}
	return kept
}

// MsgSessionCtx 携带单条消息的 per-goroutine 状态。
// 通过 context 传递，避免 HagoCenter 共享字段导致的数据竞争。
// 注意：Eino ReAct 循环在单个 goroutine 内同步执行，工具调用与 handleMessage
// 共享同一个 *MsgSessionCtx 指针，字段读写无竞争。
type MsgSessionCtx struct {
	Msg                *adapter.MessageEvent
	Admins             []string // 当前消息透传的管理员 QQ 列表（高危工具权限校验用）
	SessionCtxStr      string   // buildSessionContext 的输出
	RecentMsgsFn       func(ctx context.Context, msgType string, targetID int64, limit int) ([]string, error)
	DynamicInstruction string   // 注入给 Eino Agent 的系统指令
	AgentLite          bool     // 精简模式：禁用所有工具
	StripMarkdown      bool     // 去除 Markdown 格式
	DisableSplit       bool     // 禁用分段回复
	LoopID             string   // 当前消息对应的 Agent 循环 ID（LoopTracker 用）
	ChatAreaID         string   // Memory V2 namespace 所属 ChatArea
	MemoryQuery        string   // 当前批次归一化查询
	CurrentMessageIDs  []string // 当前输入已包含的消息，避免工作窗口重复注入

	permissionDenied atomic.Bool
	Activity         *groupactivity.Request
	Audit            *agentInteraction
}

// MemoryContextMiddleware 在 JuanNiangMiddleware 完成基础指令和工具权限装配后，
// 统一注入当前 ChatArea 记忆；召回故障只降级，不阻断主 Agent。
type MemoryContextMiddleware struct {
	*adk.BaseChatModelAgentMiddleware
	h *HagoCenter
}

func (m *MemoryContextMiddleware) BeforeAgent(ctx context.Context, runCtx *adk.ChatModelAgentContext) (context.Context, *adk.ChatModelAgentContext, error) {
	sc := GetMsgSessionCtx(ctx)
	if sc == nil {
		return ctx, runCtx, nil
	}
	memoryContext := ""
	if m != nil && m.h != nil && m.h.MemoryV2 != nil && sc.ChatAreaID != "" && m.h.memoryV2Active(sc.ChatAreaID) {
		bundle, err := m.h.MemoryV2.Service.Recall(ctx, modules.RecallRequest{
			ChatAreaID: sc.ChatAreaID, CurrentUserID: msgUserID(ctx), Query: sc.MemoryQuery,
			Consumer: modules.ConsumerAgent, TokenBudget: 1400, Timeout: 1500 * time.Millisecond,
			ExcludeWorkingMessageIDs: sc.CurrentMessageIDs,
		})
		if err == nil {
			memoryContext = recallBundleText(bundle)
		}
	}
	if strings.Contains(runCtx.Instruction, memoryContextMarker) {
		runCtx.Instruction = strings.Replace(runCtx.Instruction, memoryContextMarker, memoryContext, 1)
	} else if memoryContext != "" {
		runCtx.Instruction += "\n\n" + memoryContext
	}
	return ctx, runCtx, nil
}

func (m *MemoryContextMiddleware) AfterAgent(ctx context.Context, _ *adk.ChatModelAgentState) (context.Context, error) {
	if sc := GetMsgSessionCtx(ctx); m != nil && m.h != nil && m.h.MemoryV2 != nil && sc != nil && sc.ChatAreaID != "" && m.h.memoryV2Observe(sc.ChatAreaID) {
		queueCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = m.h.MemoryV2.Service.QueueFormation(queueCtx, sc.ChatAreaID)
	}
	return ctx, nil
}

type msgSessionKey struct{}

// WithMsgSessionCtx 将消息级状态注入 context。
func WithMsgSessionCtx(ctx context.Context, s *MsgSessionCtx) context.Context {
	return context.WithValue(ctx, msgSessionKey{}, s)
}

// GetMsgSessionCtx 从 context 中读取消息级状态。
func GetMsgSessionCtx(ctx context.Context) *MsgSessionCtx {
	v, _ := ctx.Value(msgSessionKey{}).(*MsgSessionCtx)
	return v
}

// adminOnlyToolNames 内置工具默认"仅管理员"名单：启动时 seed 到 ToolConfig 表
// （首次创建时生效），Web Tools 页可对任意工具单独开关。
// 这些工具对应 OneBot11 群管理/请求处理/撤回等敏感 API，一旦被提示词注入
// 诱导调用会引发严重后果（踢人/禁言/全员禁言/改群名片/通过加群等）。
// 注意：ban/kick/set_group_card 三个"用户定向"工具支持自目标例外
// （非管理员调用时目标=本人可放行），见 adminToolSelfTarget。
var adminOnlyToolNames = map[string]bool{
	"kick_group_member":     true, // 踢出群成员
	"ban_group_member":      true, // 禁言群成员
	"set_group_whole_ban":   true, // 全员禁言
	"set_group_card":        true, // 修改群名片
	"handle_friend_request": true, // 处理好友申请
	"handle_group_request":  true, // 处理加群/邀请请求
	"delete_msg":            true, // 撤回消息（含他人消息）
}

// adminToolSelfTarget 解析 admin_only 工具参数中的目标用户 QQ（user_id 字段）。
// 仅覆盖"用户定向"的高危工具（禁言/踢人/改群名片）；无 user_id 目标的工具
// （全员禁言/处理请求/撤回）返回 ok=false，不适用自目标放行。
func adminToolSelfTarget(toolName, argsJSON string) (int64, bool) {
	switch toolName {
	case "ban_group_member", "kick_group_member", "set_group_card":
		var args struct {
			UserID int64 `json:"user_id"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return 0, false
		}
		return args.UserID, args.UserID != 0
	default:
		return 0, false
	}
}

// isAdminToolCallAllowed 工具管理员校验判定：
//   - adminOnly=false：一律放行
//   - adminOnly=true 且调用者是管理员：放行
//   - adminOnly=true 且调用者非管理员：仅当工具目标是调用者本人（自防御/自处理，
//     如机器人禁言正在骂它的人）时放行；对第三方目标或无用户目标的工具（全员禁言、
//     处理申请、撤回）一律拒绝，防止提示词注入诱导执行敏感操作。
func isAdminToolCallAllowed(adminOnly bool, toolName, argsJSON string, userID int64, admins []string) bool {
	if !adminOnly {
		return true
	}
	if isAdmin(userID, admins) {
		return true
	}
	// 非管理员自目标放行：目标必须是调用者本人（且非 0，规避无发送者上下文）
	target, hasTarget := adminToolSelfTarget(toolName, argsJSON)
	return hasTarget && target != 0 && target == userID
}

// WrapInvokableToolCall 包装每个工具的同步调用：
//   - 标记为"仅管理员"的工具（ToolConfig.admin_only，DB 可配）执行前校验调用者
//     是否为管理员；非管理员仅当工具目标是其本人（自防御/自处理）时放行，
//     其余直接拒绝
//   - 更新活跃循环的当前工具（供 Web 监控页展示）
//   - 所有工具前台同步执行并记录日志
//
// 注：ACL 只管理聊天黑名单，工具调用不再受 ACL 限制；"仅管理员"工具的权限由
// 本处基于当前消息发送者 + Admins 列表做强制校验（防提示词注入诱导对第三方
// 执行敏感操作；机器人自主禁言/踢出当前对话者本人属于自防御，予以放行）。
const permissionDeniedReply = "该操作仅限管理员执行，已被系统拒绝，未执行任何操作。请如实告知用户没有权限。"

func (m *JuanNiangMiddleware) WrapInvokableToolCall(
	ctx context.Context,
	endpoint adk.InvokableToolCallEndpoint,
	tCtx *adk.ToolContext,
) (adk.InvokableToolCallEndpoint, error) {
	toolName := tCtx.Name

	wrapped := func(ctx context.Context, argsJSON string, opts ...einotool.Option) (string, error) {
		log.Info("Eino tool call", "tool", toolName, "call_id", tCtx.CallID, "args_len", len(argsJSON))

		sc := GetMsgSessionCtx(ctx)
		status, summary := "completed", ""
		if sc != nil && sc.Audit != nil {
			defer func() {
				auditArgs, auditResult := toolAuditText(sc.Msg, toolName, argsJSON, summary)
				sc.Audit.captureTool(tCtx.CallID, toolName, auditArgs, status, auditResult)
			}()
		}

		if sc != nil && sc.Activity != nil {
			if err := sc.Activity.Guard(ctx); err != nil {
				status = "canceled"
				summary = "本轮已取消"
				return summary, err
			}
		}

		// 本轮已有工具被权限拒绝：短路所有后续工具调用，
		// 防止 LLM 改用其它工具（如 send_group_msg）补发"已执行"的假消息
		if sc != nil && sc.permissionDenied.Load() {
			status = "denied"
			log.Info("权限已拒绝，短路后续工具调用", "tool", toolName)
			return "操作已被系统拒绝，无需继续调用工具。", nil
		}

		// 仅管理员工具权限校验：admin_only 开启的工具只允许管理员调用；
		// 非管理员例外：工具目标是调用者本人（自防御/自处理，如机器人禁言骂它的人）时放行
		if !isAdminToolCallAllowed(m.h.isToolAdminOnly(toolName), toolName, argsJSON, msgUserID(ctx), msgAdmins(ctx)) {
			status = "denied"
			if sc != nil {
				sc.permissionDenied.Store(true)
			}
			log.Warn("仅管理员工具被非管理员调用，已拒绝", "tool", toolName, "user_id", msgUserID(ctx))
			return permissionDeniedReply, nil
		}

		// 更新活跃循环的当前工具（供 Web 监控页展示）
		if sc != nil && m.h.Loops != nil {
			m.h.Loops.UpdateTool(sc.LoopID, toolName)
		}

		// --- 直接执行（所有工具前台同步执行）---
		action := m.h.prepareManagementAction(ctx, sc, toolName, argsJSON, tCtx.CallID)
		result, err := endpoint(tool.WithSendToolCall(ctx, tCtx.CallID), argsJSON, opts...)
		if action != nil {
			action.Status = "succeeded"
			if err != nil {
				action.Status = "failed"
				action.Error = err.Error()
			}
			m.h.RecordGroupAction(ctx, *action)
		}
		if err != nil {
			status = "failed"
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				status = "timeout"
			}
			log.Error("工具执行失败", "tool", toolName, "err", err)
			return fmt.Sprintf("工具执行失败: %s", err.Error()), nil
		}

		summary = result
		log.Info("工具执行完成", "tool", toolName, "result_len", len(result))
		return result, nil
	}

	return wrapped, nil
}

// msgUserID 从 context 中读取当前消息发送者 QQ（无则 0）。
func msgUserID(ctx context.Context) int64 {
	if sc := GetMsgSessionCtx(ctx); sc != nil && sc.Msg != nil {
		return sc.Msg.UserID
	}
	return 0
}

// msgAdmins 从 context 中读取当前消息透传的管理员列表。
func msgAdmins(ctx context.Context) []string {
	if sc := GetMsgSessionCtx(ctx); sc != nil {
		return sc.Admins
	}
	return nil
}

// 发送工具的正文只以实际投递回执和证据呈现，避免在来源会话重复保存。
func toolAuditText(msg *adapter.MessageEvent, name, args, result string) (string, string) {
	if strings.HasPrefix(name, "send_") || name == "text_to_image" {
		return "", ""
	}
	if msg == nil {
		return "", ""
	}
	var target struct {
		GroupID tool.FlexInt64 `json:"group_id"`
		UserID  tool.FlexInt64 `json:"user_id"`
	}
	if json.Unmarshal([]byte(args), &target) != nil {
		return "", ""
	}
	if (target.GroupID != 0 && (msg.MessageType != "group" || int64(target.GroupID) != msg.GroupID)) ||
		(target.UserID != 0 && int64(target.UserID) != msg.UserID) {
		return "", ""
	}
	return args, result
}
