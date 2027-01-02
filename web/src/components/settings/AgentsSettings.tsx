import type { HarnessConfig } from '../../types'

interface AgentsSettingsProps {
  draft: HarnessConfig
  update: <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => void
}

export function AgentsSettings({ draft, update }: AgentsSettingsProps) {
  return (
    <section className="settings-card">
      <h2>Agents &amp; Delegation</h2>
      <p className="card-desc">
        Configure ecosystem-wide worker admission capacity and idle lifecycle for
        headless spawned workers.
      </p>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Max Live Agents (including root)</span>
          <input
            type="number"
            min={1}
            max={200}
            value={draft.agents.max_live}
            onChange={(e) =>
              update('agents', {
                ...draft.agents,
                max_live: Math.max(1, Number(e.target.value) || 1),
              })
            }
          />
          <small>Shared across the root manager and all spawned descendants.</small>
        </label>

        <label className="form-field">
          <span>Reusable Worker Idle Timeout (seconds)</span>
          <input
            type="number"
            min={0}
            max={3600}
            value={draft.agents.idle_timeout_sec}
            onChange={(e) =>
              update('agents', {
                ...draft.agents,
                idle_timeout_sec: Math.max(0, Number(e.target.value) || 0),
              })
            }
          />
          <small>0 disables idle retirement for warm reusable workers.</small>
        </label>
      </div>
    </section>
  )
}
