import client, { type ApiResponse } from './client'
import type { ChatRecordResp } from './index'

export interface SessionSnapshot {
  chat_area_id: string
  area_type: 'group' | 'private'
  target_id: number
  token_usage: number
  metadata: Record<string, unknown>
  refreshed_at?: string
  refresh_attempt_at?: string
  refresh_failed: boolean
}

export interface DailyActivity {
  date: string
  tokens: number | null
  messages: number | null
}

export interface AreaStatistics {
  started_at: string
  days: DailyActivity[]
  top_members: { user_id: number; name: string; messages: number }[]
}

export interface AreaWord {
  word: string
  count: number
}

export interface Interaction {
  id: string
  kind: 'agent' | 'plugin'
  status: string
  entry?: string
  plugin_name?: string
  plugin_version?: string
  user_id?: number
  token_count: number
  started_at: string
  finished_at?: string
}

export interface InteractionEvent {
  kind: 'input' | 'tool' | 'delivery' | 'execution' | 'trigger'
  status?: string
  name?: string
  call_id?: string
  execution_id?: string
  parent_execution_id?: string
  target_type?: string
  target_id?: number
  message_id?: number
  record_id?: number
  arguments?: string
  result?: string
  content?: string
  redacted?: boolean
  forgotten?: boolean
  created_at: string
}

export interface InteractionDetail extends Interaction {
  events: InteractionEvent[]
}

export interface EvidenceRecord {
 id: number; chat_area_id: string; user_id: number; role: string; source: string; source_ref: string
 content: string; tool_summary?: string; created_at: string; forgotten_at?: string
 referenced_count: number; redacted: boolean
}

interface Page<T> {
  list: T[]
  total: number
}

const path = (area: string, suffix: string) => `/chat-areas/${encodeURIComponent(area)}/${suffix}`

export const chatAreaDetailApi = {
  session: (area: string) => client.get<ApiResponse<SessionSnapshot>>(path(area, 'session')),
  refresh: (area: string) => client.post<ApiResponse<SessionSnapshot>>(path(area, 'session/refresh')),
  statistics: (area: string, days: number) => client.get<ApiResponse<AreaStatistics>>(path(area, 'statistics'), { params: { days } }),
  words: (area: string, days: number) => client.get<ApiResponse<{ started_at: string; words: AreaWord[] }>>(path(area, 'word-cloud'), { params: { days } }),
  interactions: (area: string, params: { kind: string; status?: string; from?: string; through?: string; limit: number; offset: number }) =>
    client.get<ApiResponse<Page<Interaction>>>(path(area, 'interactions'), { params }),
  interaction: (area: string, id: string) => client.get<ApiResponse<InteractionDetail>>(path(area, `interactions/${encodeURIComponent(id)}`)),
  archive: (area: string, params: { role?: string; limit: number; offset: number }) =>
    client.get<ApiResponse<Page<ChatRecordResp>>>(path(area, 'archive'), { params }),
  evidence: (area: string, params: Record<string, unknown>) => client.get<ApiResponse<Page<EvidenceRecord>>>(path(area, 'evidence'), { params }),
  evidenceDetail: (area: string, id: number) => client.get<ApiResponse<EvidenceRecord>>(path(area, `evidence/${id}`)),
  forgetEvidence: (area: string, id: number, reason: string) =>
    client.post(path(area, `evidence/${id}/forget`), null, { params: { reason } }),
}

export function areaTime(value?: string) {
  return value ? new Date(value).toLocaleString('zh-CN', { hour12: false, timeZone: 'Asia/Shanghai' }) : '—'
}

export const areaRanges = [7, 30, 90].map(value => ({ title: `近 ${value} 天`, value }))
