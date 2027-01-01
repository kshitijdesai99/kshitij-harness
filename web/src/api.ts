import type {
  ConfigPayload,
  DiagnosticsPayload,
  HarnessConfig,
  MemoryNoteView,
  MemoryOverviewPayload,
  ProviderCatalog,
  ProviderModuleView,
  SessionSummary,
  SSEEvent,
  StateSnapshot,
  WorkerInfo,
} from './types'

async function jsonFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  })
  const text = await res.text()
  let data: any = {}
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = { error: text }
    }
  }
  if (!res.ok) {
    throw new Error(data?.error || `Request failed (${res.status})`)
  }
  return data as T
}

export function fetchState(): Promise<StateSnapshot> {
  return jsonFetch<StateSnapshot>('/api/state')
}

export async function fetchModels(refresh = false): Promise<ProviderCatalog[]> {
  const url = refresh ? '/api/models?refresh=1' : '/api/models'
  const res = await jsonFetch<{ providers: ProviderCatalog[] }>(url)
  return res.providers ?? []
}

export async function fetchProviders(): Promise<ProviderModuleView[]> {
  const res = await jsonFetch<{ providers: ProviderModuleView[] }>('/api/providers')
  return res.providers ?? []
}

export function saveProviderKey(id: string, apiKey: string): Promise<ProviderModuleView> {
  return jsonFetch<ProviderModuleView>(`/api/providers/${encodeURIComponent(id)}/key`, {
    method: 'POST',
    body: JSON.stringify({ api_key: apiKey }),
  })
}

export function sendMessage(text: string, imageDataUrl?: string): Promise<{ ok: boolean }> {
  return jsonFetch('/api/message', {
    method: 'POST',
    body: JSON.stringify({
      text,
      image_data_url: imageDataUrl || undefined,
    }),
  })
}

export function cancelTurn(): Promise<{ ok: boolean }> {
  return jsonFetch('/api/cancel', { method: 'POST', body: '{}' })
}

export function resolveApproval(
  id: string,
  approved: boolean,
  note?: string,
): Promise<{ ok: boolean }> {
  return jsonFetch(`/api/approval/${encodeURIComponent(id)}`, {
    method: 'POST',
    body: JSON.stringify({ approved, note: note || undefined }),
  })
}

export function updateSettings(patch: {
  provider?: string
  model?: string
  effort?: string
  auto?: boolean
}): Promise<StateSnapshot> {
  return jsonFetch('/api/settings', {
    method: 'POST',
    body: JSON.stringify(patch),
  })
}

export function compactSession(): Promise<{ ok: boolean }> {
  return jsonFetch('/api/compact', { method: 'POST', body: '{}' })
}

export async function listSessions(): Promise<SessionSummary[]> {
  const res = await jsonFetch<{ sessions: SessionSummary[] }>('/api/sessions')
  return res.sessions ?? []
}

export function newSession(): Promise<StateSnapshot> {
  return jsonFetch('/api/sessions/new', { method: 'POST', body: '{}' })
}

export function resumeSession(id: string): Promise<StateSnapshot> {
  return jsonFetch('/api/sessions/resume', {
    method: 'POST',
    body: JSON.stringify({ id }),
  })
}

export function forkSession(): Promise<StateSnapshot> {
  return jsonFetch('/api/sessions/fork', { method: 'POST', body: '{}' })
}

export function deleteSession(id: string): Promise<StateSnapshot> {
  return jsonFetch(`/api/sessions/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}

export function fetchConfig(): Promise<ConfigPayload> {
  return jsonFetch<ConfigPayload>('/api/config')
}

export function saveConfig(cfg: HarnessConfig): Promise<ConfigPayload> {
  return jsonFetch<ConfigPayload>('/api/config', {
    method: 'PUT',
    body: JSON.stringify(cfg),
  })
}

export function fetchDiagnostics(): Promise<DiagnosticsPayload> {
  return jsonFetch<DiagnosticsPayload>('/api/diagnostics')
}

export function fetchMemory(params: {
  scope?: 'repo' | 'global'
  kind?: string
  q?: string
}): Promise<MemoryOverviewPayload> {
  const qs = new URLSearchParams()
  if (params.scope) qs.set('scope', params.scope)
  if (params.kind) qs.set('kind', params.kind)
  if (params.q) qs.set('q', params.q)
  const suffix = qs.toString() ? `?${qs.toString()}` : ''
  return jsonFetch<MemoryOverviewPayload>(`/api/memory${suffix}`)
}

export function addMemoryNote(req: {
  scope: 'repo' | 'global'
  kind: string
  key: string
  text: string
  importance: 'normal' | 'critical'
}): Promise<MemoryNoteView> {
  return jsonFetch<MemoryNoteView>('/api/memory', {
    method: 'POST',
    body: JSON.stringify(req),
  })
}

export function forgetMemoryNote(repo: string, key: string): Promise<{ ok: boolean }> {
  return jsonFetch('/api/memory/forget', {
    method: 'POST',
    body: JSON.stringify({ repo, key }),
  })
}

export function setMemoryImportance(
  id: number,
  importance: 'normal' | 'critical',
): Promise<MemoryNoteView> {
  return jsonFetch<MemoryNoteView>('/api/memory/importance', {
    method: 'POST',
    body: JSON.stringify({ id, importance }),
  })
}

export async function listWorkers(): Promise<WorkerInfo[]> {
  const res = await jsonFetch<{ workers: WorkerInfo[] }>('/api/workers')
  return res.workers ?? []
}

export async function fetchWorkerLog(id: string): Promise<string> {
  const res = await jsonFetch<{ log: string }>(`/api/workers/${encodeURIComponent(id)}/log`)
  return res.log ?? ''
}

export function stopWorker(
  id: string,
  address: string,
  scope: 'agent' | 'subtree' = 'agent',
): Promise<{ message: string }> {
  return jsonFetch(`/api/workers/${encodeURIComponent(id)}/stop`, {
    method: 'POST',
    body: JSON.stringify({ address, scope }),
  })
}

export function subscribeEvents(
  onEvent: (ev: SSEEvent) => void,
  onConnectionChange: (connected: boolean) => void,
): () => void {
  const es = new EventSource('/api/events')
  es.onopen = () => onConnectionChange(true)
  es.onerror = () => onConnectionChange(false)
  es.onmessage = (msg) => {
    try {
      const parsed = JSON.parse(msg.data) as SSEEvent
      onEvent(parsed)
    } catch {
      // ignore malformed keepalive
    }
  }
  return () => {
    es.close()
    onConnectionChange(false)
  }
}
