import { useState } from 'react'
import { Plus, X } from 'lucide-react'
import type { HarnessConfig } from '../../types'

interface ShellSettingsProps {
  draft: HarnessConfig
  defaultSafe: string[]
  update: <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => void
}

export function ShellSettings({
  draft,
  defaultSafe,
  update,
}: ShellSettingsProps) {
  const [newSafeCmd, setNewSafeCmd] = useState('')

  const addSafeCommand = () => {
    const cmd = newSafeCmd.trim()
    if (!cmd) return
    const existing = draft.safe ?? []
    if (!existing.includes(cmd)) {
      update('safe', [...existing, cmd])
    }
    setNewSafeCmd('')
  }

  const removeSafeCommand = (cmd: string) => {
    update(
      'safe',
      (draft.safe ?? []).filter((c) => c !== cmd),
    )
  }

  return (
    <section className="settings-card">
      <h2>Shell &amp; Approvals</h2>
      <p className="card-desc">
        Control command approval policy, execution timeouts, output truncation
        limits, and the read-only safe command allowlist.
      </p>

      <label className="toggle-field">
        <div>
          <span className="toggle-title">Auto-approve Commands</span>
          <small>
            Automatically approve shell commands and MCP tools without prompting.
          </small>
        </div>
        <input
          type="checkbox"
          checked={draft.auto}
          onChange={(e) => update('auto', e.target.checked)}
        />
      </label>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Default Bash Timeout (seconds)</span>
          <input
            type="number"
            min={1}
            max={3600}
            value={draft.timeout_sec}
            onChange={(e) =>
              update('timeout_sec', Math.max(1, Number(e.target.value) || 1))
            }
          />
          <small>Per-command wall-clock limit before process-group kill.</small>
        </label>

        <label className="form-field">
          <span>Command Output Cap (bytes)</span>
          <input
            type="number"
            min={512}
            max={1000000}
            step={1000}
            value={draft.output_cap}
            onChange={(e) =>
              update('output_cap', Math.max(512, Number(e.target.value) || 512))
            }
          />
          <small>Maximum stdout/stderr bytes returned to the model per call.</small>
        </label>
      </div>

      <div className="form-field">
        <div className="field-label-row">
          <span>Safe Commands (run without asking when Auto is off)</span>
          <button
            type="button"
            className="text-link-btn"
            onClick={() => update('safe', [...defaultSafe])}
          >
            Restore defaults
          </button>
        </div>
        <div className="chip-editor">
          {(draft.safe ?? []).map((cmd) => (
            <span key={cmd} className="cmd-chip">
              <code>{cmd}</code>
              <button
                type="button"
                onClick={() => removeSafeCommand(cmd)}
                title={`Remove ${cmd}`}
              >
                <X size={11} />
              </button>
            </span>
          ))}
        </div>
        <div className="inline-add-row">
          <input
            type="text"
            placeholder='Add command or "cmd sub" (e.g. "go test")…'
            value={newSafeCmd}
            onChange={(e) => setNewSafeCmd(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                addSafeCommand()
              }
            }}
          />
          <button
            type="button"
            className="secondary-btn"
            onClick={addSafeCommand}
            disabled={!newSafeCmd.trim()}
          >
            <Plus size={14} /> Add
          </button>
        </div>
      </div>
    </section>
  )
}
