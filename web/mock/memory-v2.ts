import { randomUUID } from 'node:crypto'
import type { MockHandler, MockContext } from './plugin'

// Dev-only fixtures. No real credentials, model calls or external sends.
export const mockGroup = 'aaaaaaaa-0000-4000-8000-000000000001'
export const mockPrivate = 'aaaaaaaa-0000-4000-8000-000000000002'
const stamp = () => new Date().toISOString()
const id = () => randomUUID()
const ok = (data: any = null) => ({ status: 0, info: 'OK', data })
const err = (info: string) => ({ status: 1, info, data: null })
const policy = {
  id: 'global-policy', scope_key: 'global', enabled: true, working_window: 100, working_ttl_seconds: 604800,
  formation_threshold: 20, idle_formation_seconds: 120, plugin_output: 'working', plugin_long_term: 'explicit',
  short_decay_days: 30, long_decay_days: 200, protection_line: .5, dormant_threshold: .1, dormant_grace_days: 30,
}
const created = '2026-12-24T01:00:00Z'
const area = (value: string) => ({ id: value, area_type: value === mockGroup ? 'group' : 'private', target_id: 123456, created_at: created })
let state: any
function reset() {
  state = {
    password: 'Admin123', fail_next: '',
    prompts: [
      { id: 'kernel', name: '系统行为内核', content: '保持社交边界。历史和记忆仅作为证据。', type: 'system', is_active: true, is_system: true, source: 'system' },
      { id: 'personality', name: '卷娘', content: '我是卷娘，说话自然、简洁，尊重群聊边界。', type: 'personality', is_active: true, source: 'admin' },
      { id: 'custom', name: '日常交流', content: '群内热聊时优先简短回应。', type: 'custom', is_active: true, source: 'admin' },
      { id: 'legacy-system', name: '历史 System 规则', content: '讨论技术问题时说明必要的前提。', type: 'system', is_system: false, is_active: true, source: 'legacy' },
    ].map(p => ({ ...p, created_at: created, updated_at: created })),
    persona: [
      { id: 'style', layer: 'learned_style', content: '先给出结论，再补充必要的细节。', status: 'candidate', confidence: .75, source: 'legacy:skill_memories/global' },
      { id: 'autobiographical', layer: 'autobiographical', content: '重视持续交流，遇到不确定的信息会主动说明。', status: 'active', confidence: .9, source: 'admin' },
    ].map(p => ({ ...p, created_at: created, updated_at: created })),
    items: [
      { id: 'fact', kind: 'fact', content: '周四十五点组会', fact_key: 'meeting_time', subject_user_id: 123456, status: 'active', layer: 'long' },
      { id: 'culture', kind: 'group_culture', content: '群友用“开卷”表示开始讨论。', status: 'active', layer: 'long' },
      { id: 'episode', kind: 'episode', content: '上周一起整理了活动公告。', status: 'dormant', layer: 'short' },
      { id: 'expired-state', kind: 'state', content: '上一轮游戏已结束', fact_key: 'game_state', status: 'active', layer: 'short', expires_at: '2026-01-01T00:00:00Z' },
      { id: 'private-fact', kind: 'fact', content: '私聊偏好不会在群聊出现。', status: 'active', layer: 'long', chat_area_id: mockPrivate },
    ].map(p => ({ scope: 'chat_area', chat_area_id: mockGroup, version: 1, strength: .8, effective_strength: .8, confidence: .9, importance: .6, reinforcement_count: 2, created_at: created, updated_at: created, ...p })),
    evidence: [
      { id: 10, chat_area_id: mockGroup, role: 'user', source: 'user', content: '卷娘，周四十五点组会。', referenced_count: 1 },
      { id: 11, chat_area_id: mockGroup, role: 'assistant', source: 'agent', content: '好，周四十五点。', referenced_count: 0 },
      { id: 12, chat_area_id: mockGroup, role: 'assistant', source: 'plugin', content: '签到成功，连续三天。', referenced_count: 0 },
      { id: 13, chat_area_id: mockGroup, role: 'user', source: '', content: '旧版原文也在这里。', referenced_count: 0 },
      { id: 14, chat_area_id: mockGroup, role: 'user', source: 'user', content: '', redacted: true, referenced_count: 0 },
      { id: 15, chat_area_id: mockGroup, role: 'user', source: 'user', content: '', forgotten_at: created, referenced_count: 0 },
      { id: 20, chat_area_id: mockPrivate, role: 'user', source: 'user', content: '同号私聊的独立内容。', referenced_count: 1 },
    ].map(p => ({ user_id: 123456, source_ref: '', created_at: created, redacted: false, ...p })),
    policies: {}, overrides: {},
    plugins: [
      { plugin_ppid: '11111111-1111-4111-8111-111111111111', name: '每日签到', description: '签到与连续天数', version: '1.2.0', is_active: true, installed: true, manifest: { output: 'working', long_term: 'explicit' } },
      { plugin_ppid: '22222222-2222-4222-8222-222222222222', name: '海龟汤', description: '群内互动游戏', version: '2.0.0', is_active: false, installed: true, manifest: { output: 'working', long_term: 'extract' } },
      { plugin_ppid: '33333333-3333-4333-8333-333333333333', name: '旧插件策略', description: '插件已卸载，策略仍保留', version: '', is_active: false, installed: false, manifest: { output: 'working', long_term: 'explicit' } },
    ],
    outbox: [{ id: 'outbox-1', namespace: 'chat_area:' + mockGroup, operation: 'upsert', status: 'pending', attempts: 0 }, { id: 'outbox-2', namespace: 'chat_area:' + mockGroup, operation: 'delete', status: 'failed', attempts: 2 }],
    activity: { enabled: false, idle_minutes: 120, quiet_enabled: true, quiet_start: '23:00', quiet_end: '09:00', excluded_groups: [234567], extra_prompt: '', updated_at: created },
    activity_groups: [
      { group_id: 123456, chat_area_id: mockGroup, group_name: '卷娘验收群', observed_from: created, last_member_at: '2026-12-24T00:30:00Z', present: true, status: 'disabled' },
      { group_id: 234567, chat_area_id: 'aaaaaaaa-0000-4000-8000-000000000003', group_name: '话题讨论组', observed_from: created, last_member_at: created, present: true, status: 'disabled' },
    ],
    activity_records: [
      { id: 'cccccccc-0000-4000-8000-000000000001', group_id: 123456, chat_area_id: mockGroup, group_name: '卷娘验收群', last_member_at: '2026-12-23T22:30:00Z', message_id: 98765, status: 'sent', started_at: created, finished_at: created, interaction_id: 'activity-interaction', content: '刚看到大家在聊活动安排，周末也快到了呢。', forgotten: false, token_count: 186 },
      { id: 'cccccccc-0000-4000-8000-000000000002', group_id: 123456, chat_area_id: mockGroup, group_name: '卷娘验收群', status: 'silent', started_at: created, finished_at: created, content: '', forgotten: false, token_count: 92 },
      ...Array.from({ length: 24 }, (_, i) => ({ id: `cccccccc-0000-4000-8000-${String(i + 3).padStart(12, '0')}`, group_id: 234567, chat_area_id: 'aaaaaaaa-0000-4000-8000-000000000003', group_name: '话题讨论组', status: ['canceled', 'failed', 'unknown', 'running'][i % 4], started_at: created, last_member_at: '2026-12-23T22:00:00Z', forgotten: false, token_count: i * 7, error: i % 4 === 2 ? 'OneBot 回执超时，未自动重发' : '' })),
    ],
    management_actions: [
      { id: 'moderation-action', group_id: 10001, user_id: 20001, kind: 'mute', source: 'groupmgr', duration: 60, status: 'succeeded', summary: '因图片刷屏禁言成员 20001 60 秒', created_at: created },
      { id: 'recall-action', group_id: 10001, user_id: 20001, message_id: 123, kind: 'recall', source: 'groupmgr', status: 'failed', error: 'mock recall failure', summary: '撤回违规消息', created_at: created },
    ],
  }
  state.overrides['33333333-3333-4333-8333-333333333333'] = { plugin_ppid: '33333333-3333-4333-8333-333333333333', output: 'none', long_term: 'explicit' }
}
reset()
function route(method: string, path: string, handler: (ctx: MockContext) => any): MockHandler {
  return { method, path, handler: ctx => {
    if (state.fail_next === method + ' ' + path) { state.fail_next = ''; return err('模拟请求失败，请重试') }
    return handler(ctx)
  } }
}
function effectiveMemoryStatus(item: any) {
  return ['active', 'dormant', 'candidate'].includes(item.status) && item.expires_at && Date.parse(item.expires_at) <= Date.now()
    ? 'expired' : item.status
}
function paged(rows: any[], query: Record<string, string>) {
  const offset = Number(query.offset) || 0, limit = Number(query.limit) || 20
  return ok({ total: rows.length, list: rows.slice(offset, offset + limit) })
}
function catalog() {
  return state.plugins.map((p: any) => {
    const override = state.overrides[p.plugin_ppid]
    return { ...p, override, policy_source: override ? 'override' : 'manifest', current: {
      output: p.manifest.output === 'none' || override?.output === 'none' ? 'none' : 'working',
      long_term: p.manifest.long_term === 'extract' && (!override || override.long_term === 'extract') ? 'extract' : 'explicit',
    } }
  })
}
function revoke(row: any) {
  row.content = ''; row.forgotten_at = stamp()
  if (row.id === 10) state.items.find((p: any) => p.id === 'fact').status = 'disabled'
  return ok({ revoked: row.referenced_count })
}
export const memoryV2Handlers: MockHandler[] = [
  route('POST', '/mock/reset', () => { reset(); return ok() }),
  route('POST', '/mock/scenario', ({ body }) => { state.fail_next = body.fail_next || ''; return ok() }),
  route('POST', '/login', ({ body }) => body?.username === 'admin' && body?.password === state.password ? ok({ token: 'mock-console-token' }) : err('用户名或密码错误')),
  route('POST', '/change-password', ({ body }) => {
    if (body?.old_password !== state.password) return err('原密码错误')
    if ((body?.new_password || '').length < 8) return err('新密码至少 8 位')
    state.password = body.new_password; return ok()
  }),
  route('GET', '/group-mgr/activity/config', () => ok(state.activity)),
  route('PUT', '/group-mgr/activity/config', ({ body }) => {
    if (!Number.isInteger(body?.idle_minutes) || body.idle_minutes < 1 || body.idle_minutes > 43200) return err('沉默时长需在 1–43200 分钟之间')
    if (body.quiet_enabled && (!/^\d{2}:\d{2}$/.test(body.quiet_start) || !/^\d{2}:\d{2}$/.test(body.quiet_end) || body.quiet_start === body.quiet_end)) return err('免打扰时间无效')
    if ((body.extra_prompt || '').length > 4000) return err('附加提示词最多 4000 字')
    state.activity = { ...state.activity, ...body, excluded_groups: [...new Set((body.excluded_groups || []).map(Number))], updated_at: stamp() }
    state.activity_groups = state.activity_groups.map((g: any) => ({ ...g, status: state.activity.enabled ? state.activity.excluded_groups.includes(g.group_id) ? 'excluded' : 'waiting' : 'disabled' }))
    return ok(state.activity)
  }),
  route('GET', '/group-mgr/activity/groups', () => ok(state.activity_groups)),
  route('GET', '/group-mgr/activity/records', ({ query }) => {
    const rows = state.activity_records.filter((r: any) => (!query.group_id || r.group_id === Number(query.group_id)) && (!query.status || r.status === query.status) && (!query.from || r.started_at >= query.from) && (!query.through || r.started_at < query.through))
    return paged(rows, query)
  }),
  route('GET', '/group-mgr/activity/records/:id', ({ params }) => {
    const row = state.activity_records.find((r: any) => r.id === params.id)
    return row ? ok({ ...row, audit: { events: [
      { kind: 'trigger', name: 'group_activity', status: 'started', result: '连续沉默后主动活跃群聊', created_at: row.started_at },
      { kind: 'tool', name: 'list_stickers', status: 'completed', result: '未找到合适资源，使用文字', created_at: row.started_at },
      ...(row.status === 'sent' ? [{ kind: 'delivery', name: 'reply', status: 'sent', content: row.forgotten ? '' : row.content, forgotten: row.forgotten, created_at: row.finished_at }] : []),
    ] } }) : err('主动轮次不存在')
  }),
  route('GET', '/group-mgr/activity/actions', ({ query }) => {
    return ok(state.management_actions.filter((r: any) => (!query.group_id || r.group_id === Number(query.group_id)) && (!query.user_id || r.user_id === Number(query.user_id))))
  }),
  route('GET', '/overview/daily-token-usage', () => ok(Array.from({length:7},(_,i)=>({date:new Date(Date.parse(created)-i*86400000).toISOString().slice(0,10),tokens:200+i*60})).reverse())),
  route('GET', '/prompts', () => ok(state.prompts)),
  route('POST', '/prompts', ({ body }) => {
    if (!body.name?.trim() || !body.content?.trim() || !['personality','custom'].includes(body.type)) return err('提示词内容或类型无效')
    const row = { ...body, id: id(), is_system: false, source: 'admin', created_at: stamp(), updated_at: stamp() }
    state.prompts.unshift(row); return ok(row)
  }),
  route('GET', '/prompts/preview', () => {
    const content = ['system','personality','custom'].flatMap(type => state.prompts.filter((p: any) => p.type === type && (p.is_active || p.is_system)).map((p: any) => p.content)).join('\n\n')
    return ok({ version: 'social-memory-v2.1', hash: 'mock-preview', content, bytes: new TextEncoder().encode(content).length, runes: Array.from(content).length, estimated_tokens: content.length, warnings: [] })
  }),
  route('PUT', '/prompts/:id', ({ params, body }) => {
    const row = state.prompts.find((p: any) => p.id === params.id)
    if (!row || row.is_system) return err('提示词不存在或系统锁定')
    const type = row.type === 'system' && body.type === 'system' ? 'custom' : body.type
    if (!['personality','custom'].includes(type) || !body.name?.trim() || !body.content?.trim()) return err('提示词内容或类型无效')
    Object.assign(row, { name: body.name, content: body.content, type, is_active: body.is_active, updated_at: stamp() }); return ok(row)
  }),
  route('DELETE', '/prompts/:id', ({ params }) => {
    if (params.id === 'kernel') return err('系统锁定')
    state.prompts = state.prompts.filter((p: any) => p.id !== params.id); return ok()
  }),
  route('PUT', '/prompts/:id/toggle', ({ params, body }) => {
    const row = state.prompts.find((p: any) => p.id === params.id)
    if (!row || row.is_system) return err('系统锁定')
    row.is_active = body.is_active; row.updated_at = stamp(); return ok()
  }),
  route('GET', '/chat-areas', () => ok([area(mockGroup), area(mockPrivate)])),
  route('GET', '/chat-areas/:id', ({ params }) => ok(area(params.id))),
  route('GET', '/chat-areas/:id/session', ({ params }) => ok({ ...area(params.id), chat_area_id: params.id, token_usage: 7100, refreshed_at: created, refresh_failed: false, metadata: params.id === mockGroup ? { group_name: '卷娘验收群', group_id: 123456, member_count: 24, max_member_count: 500 } : { nickname: '同号私聊', user_id: 123456 } })),
  route('POST', '/chat-areas/:id/session/refresh', ({ params }) => ok({ ...area(params.id), chat_area_id: params.id, token_usage: 7100, refreshed_at: stamp(), refresh_failed: false, metadata: { name: '卷娘验收会话' } })),
  route('GET', '/chat-areas/:id/statistics', ({ params, query }) => ok({ started_at: created, days: Array.from({ length: Number(query.days) || 30 }, (_, i) => ({ date: new Date(Date.parse(created) - i * 86400000).toISOString().slice(0,10), tokens: i < 7 ? 120 + i * 75 : null, messages: i < 7 ? 5 + i * 2 : null })).reverse(), top_members: params.id === mockGroup ? [{ user_id: 123456, name: '测试成员', messages: 77 }] : [] })),
  route('GET', '/chat-areas/:id/word-cloud', ({ params }) => ok({ started_at: created, words: params.id === mockGroup ? [{ word: '卷娘', count: 12 }, { word: '开卷', count: 8 }, { word: '组会', count: 5 }] : [] })),
  route('GET', '/chat-areas/:id/evidence', ({ params, query }) => paged(state.evidence.filter((p: any) => p.chat_area_id === params.id && (!query.source || (p.source || 'legacy') === query.source) && (!query.status || (query.status === 'revoked') === Boolean(p.forgotten_at)) && (!query.from || p.created_at >= query.from) && (!query.through || p.created_at < query.through)), query)),
  route('GET', '/chat-areas/:id/evidence/:recordID', ({ params }) => {
    const row = state.evidence.find((p: any) => p.chat_area_id === params.id && p.id === Number(params.recordID)); return row ? ok(row) : err('证据不存在')
  }),
  route('POST', '/chat-areas/:id/evidence/:recordID/forget', ({ params }) => {
    const row = state.evidence.find((p: any) => p.chat_area_id === params.id && p.id === Number(params.recordID)); return row ? revoke(row) : err('证据不存在')
  }),
  route('GET', '/chat-areas/:id/interactions', ({ params, query }) => paged([{ id: 'agent-turn', kind: query.kind || 'agent', status: 'completed', user_id: 123456, token_count: 325, started_at: created, plugin_name: query.kind === 'plugin' ? '每日签到' : undefined }], query)),
  route('GET', '/chat-areas/:id/interactions/:interactionID', ({ params }) => {
    const evidence = state.evidence.find((p: any) => p.chat_area_id === params.id && p.role === 'user')
    return ok({ id: params.interactionID, kind: 'agent', status: 'completed', token_count: 325, started_at: created, events: [{ kind: 'input', record_id: evidence.id, content: evidence.content, forgotten: Boolean(evidence.forgotten_at), created_at: created }, { kind: 'tool', name: 'send_reply', result: '发送成功', created_at: created }, { kind: 'delivery', status: 'sent', content: evidence.forgotten_at ? '' : '收到。', forgotten: Boolean(evidence.forgotten_at), created_at: created }] })
  }),
  route('GET', '/chat-areas/:id/archive', ({ params, query }) => paged(state.evidence.filter((p: any) => p.chat_area_id === params.id && !p.source), query)),
  route('GET', '/memory-v2/status', () => ok({ imported_legacy_summaries: 2, imported_style_candidates: 1, pending_formation: 1, running_formation: 0, pending_outbox: state.outbox.filter((p: any) => p.status === 'pending').length, running_outbox: 0, failed_outbox: state.outbox.filter((p: any) => p.status === 'failed').length, last_run: { started_at: created, finished_at: created, status: 'completed', added: 4, reused: 1, skipped: 2, failed: 0 } })),
  route('GET', '/memory-v2/items', ({ query }) => paged(state.items.map((p: any) => ({ ...p, effective_status: effectiveMemoryStatus(p) })).filter((p: any) => (!query.chat_area_id || p.chat_area_id === query.chat_area_id) && (!query.status || p.effective_status === query.status) && (!query.kind || p.kind === query.kind)), query)),
  route('POST', '/memory-v2/items', ({ body }) => {
    if (body.scope !== 'chat_area' || !body.chat_area_id || !body.content?.trim() || Array.from(body.content).length > 500 ||
      !['fact','profile','episode','relationship','state','group_culture','legacy_summary'].includes(body.kind)) return err('无效记忆内容或类型')
    const expires = Date.parse(body.expires_at)
    if (body.kind === 'state' && (!Number.isFinite(expires) || expires <= Date.now() || expires > Date.now() + 180 * 86400000)) return err('状态记忆的有效期必须在未来 180 天内')
    state.items.unshift({ ...body, id: id(), status: 'active', version: 1, effective_strength: 1, reinforcement_count: 0, created_at: stamp(), updated_at: stamp() }); return ok()
  }),
  route('GET', '/memory-v2/items/:id/sources', ({ params }) => ok([{ id: 'source', memory_item_id: params.id, chat_record_id: 10, source_type: 'user', source_time: created, content_hash: 'mock-hash' }])),
  route('DELETE', '/memory-v2/items/:id', ({ params }) => { const row = state.items.find((p: any) => p.id === params.id); if (row) row.status = 'disabled'; return ok() }),
  route('POST', '/memory-v2/items/:id/pin', ({ params, body }) => { const row = state.items.find((p: any) => p.id === params.id); if (row) { row.pinned_at = body.pinned ? stamp() : null; row.protection = body.pinned ? 1 : 0 }; return ok() }),
  route('POST', '/memory-v2/items/:id/correct', ({ params, body }) => {
    const row = state.items.find((p: any) => p.id === params.id)
    if (!row || !body.content?.trim()) return err('无效纠正')
    const copy = { ...row, id: id(), content: body.content, version: row.version + 1, status: 'active', supersedes_id: row.id }; row.status = 'superseded'; state.items.unshift(copy); return ok()
  }),
  route('GET', '/memory-v2/policies/:chatAreaID', ({ params }) => ok(state.policies[params.chatAreaID] || policy)),
  route('PUT', '/memory-v2/policies/:chatAreaID', ({ params, body }) => { state.policies[params.chatAreaID] = { ...body, chat_area_id: params.chatAreaID === '_global' ? '' : params.chatAreaID, scope_key: params.chatAreaID === '_global' ? 'global' : 'chat_area:' + params.chatAreaID }; return ok(state.policies[params.chatAreaID]) }),
  route('GET', '/memory-v2/persona', () => ok(state.persona)),
  route('GET', '/memory-v2/persona/:id', ({ params }) => { const row = state.persona.find((p: any) => p.id === params.id); return row ? ok(row) : err('条目不存在') }),
  route('POST', '/memory-v2/persona', ({ body }) => { if (!['learned_style','autobiographical'].includes(body.layer) || !body.content?.trim()) return err('无效人格条目'); state.persona.unshift({ ...body, id: id(), source: 'admin', created_at: stamp(), updated_at: stamp() }); return ok() }),
  route('PUT', '/memory-v2/persona/:id', ({ params, body }) => { const row = state.persona.find((p: any) => p.id === params.id); if (!row) return err('条目不存在'); Object.assign(row, { content: body.content, status: body.status, confidence: body.confidence, updated_at: stamp() }); return ok() }),
  route('PUT', '/memory-v2/persona/:id/toggle', ({ params, body }) => { const row = state.persona.find((p: any) => p.id === params.id); if (!row) return err('条目不存在'); row.status = body.is_active ? 'active' : 'disabled'; return ok() }),
  route('DELETE', '/memory-v2/persona/:id', ({ params }) => { state.persona = state.persona.filter((p: any) => p.id !== params.id); return ok() }),
  route('GET', '/memory-v2/plugin-policies/catalog', () => ok(catalog())),
  route('GET', '/memory-v2/plugin-policies', () => ok(Object.values(state.overrides))),
  route('PUT', '/memory-v2/plugin-policies/:ppid', ({ params, body }) => { state.overrides[decodeURIComponent(params.ppid)] = body; return ok() }),
  route('GET', '/memory-v2/plugin-executions', () => ok([{ id: 'execution-1', plugin_ppid: '11111111-1111-4111-8111-111111111111', plugin_name: '每日签到', status: 'succeeded', entry: 'command', trigger_chat_area_id: mockGroup, started_at: created, finished_at: created }])),
  route('GET', '/memory-v2/outbox', () => ok(state.outbox)),
  route('POST', '/memory-v2/outbox/:id/retry', ({ params }) => { const row = state.outbox.find((p: any) => p.id === params.id); if (row) row.status = 'pending'; return ok() }),
  route('POST', '/memory-v2/chat-areas/:chatAreaID/forget', ({ params }) => { state.items.filter((p: any) => p.chat_area_id === params.chatAreaID).forEach((p: any) => p.status = 'disabled'); return ok() }),
  route('POST', '/memory-v2/chat-areas/:chatAreaID/rebuild-namespace', () => ok({ status: 'queued' })),
]
