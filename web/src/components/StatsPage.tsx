import { useCallback, useEffect, useRef, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import { fetchDiagnostics } from '../api'
import type { DiagnosticsPayload } from '../types'
import { MemoryStats } from './stats/MemoryStats'
import { OverviewStats } from './stats/OverviewStats'
import { RuntimeStats } from './stats/RuntimeStats'
import { WorkspaceStats } from './stats/WorkspaceStats'

interface StatsPageProps {
  onError: (msg: string) => void
  liveVersion?: number
  connected?: boolean
}

export function StatsPage({
  onError,
  liveVersion = 0,
  connected = false,
}: StatsPageProps) {
  const [data, setData] = useState<DiagnosticsPayload | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const hasLoadedRef = useRef(false)

  const load = useCallback(
    async (background = false) => {
      if (background && hasLoadedRef.current) {
        setRefreshing(true)
      } else {
        setLoading(true)
      }
      try {
        const next = await fetchDiagnostics()
        hasLoadedRef.current = true
        setData(next)
      } catch (err) {
        onError(err instanceof Error ? err.message : String(err))
      } finally {
        setLoading(false)
        setRefreshing(false)
      }
    },
    [onError],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  useEffect(() => {
    if (liveVersion <= 0 || !hasLoadedRef.current) return
    const timer = window.setTimeout(() => {
      void load(true)
    }, 400)
    return () => window.clearTimeout(timer)
  }, [liveVersion, load])

  return (
    <div className="page-shell">
      <div className="stats-page">
        <div className="memory-header">
          <div>
            <h1>Stats &amp; Diagnostics</h1>
            <p className="card-desc">
              Live telemetry for turn usage, workspace sessions, memory retrieval,
              tool latency, worker capacity, and system configuration.
            </p>
          </div>
          <div className="stats-header-actions">
            <span
              className={`stats-live-pill ${connected ? 'is-live' : 'is-offline'}`}
              title={
                connected
                  ? 'Connected to live SSE updates'
                  : 'Waiting for SSE connection'
              }
            >
              <span className="stats-live-dot" />
              <span>{connected ? 'Live' : 'Reconnecting'}</span>
            </span>
            <button
              type="button"
              className="secondary-btn"
              onClick={() => void load(true)}
              disabled={loading || refreshing}
            >
              <RefreshCw size={14} className={loading || refreshing ? 'spin' : ''} />
              <span>Refresh</span>
            </button>
          </div>
        </div>

        {!data ? (
          <div className="page-loading">Loading diagnostics...</div>
        ) : (
          <>
            <OverviewStats data={data} />
            <MemoryStats data={data} />
            <WorkspaceStats data={data} />
            <RuntimeStats data={data} />
          </>
        )}
      </div>
    </div>
  )
}
