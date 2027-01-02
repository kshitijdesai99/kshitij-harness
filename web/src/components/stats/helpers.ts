import { fmtTokens } from '../../format'

export function fmtBytes(b: number): string {
  if (!Number.isFinite(b) || b <= 0) return '0 B'
  if (b < 1024) return `${Math.round(b)} B`
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`
  return `${(b / (1024 * 1024)).toFixed(2)} MB`
}

export function fmtCharsAndTokens(chars: number): string {
  if (!Number.isFinite(chars) || chars <= 0) return '0 chars (~0 tok)'
  const estTok = Math.round(chars / 4)
  return `${chars.toLocaleString()} chars (~${fmtTokens(estTok)} tok)`
}

export function fmtPct(num: number, den: number): number | null {
  if (!Number.isFinite(num) || !Number.isFinite(den) || den <= 0) return null
  return Math.min(100, Math.max(0, Math.round((num / den) * 100)))
}

export function sortedEntries(map?: Record<string, number>): Array<[string, number]> {
  if (!map) return []
  return Object.entries(map).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
}

export function statusTone(status: string): 'ok' | 'warn' | 'err' | 'muted' {
  const s = status.toLowerCase()
  if (
    s === 'connected' ||
    s === 'ready' ||
    s === 'ok' ||
    s === 'running' ||
    s === 'idle' ||
    s === 'completed'
  ) {
    return 'ok'
  }
  if (s === 'starting' || s === 'reserved' || s === 'degraded' || s === 'stopping') {
    return 'warn'
  }
  if (s === 'error' || s === 'failed' || s === 'disconnected' || s === 'cancelled') {
    return 'err'
  }
  return 'muted'
}
