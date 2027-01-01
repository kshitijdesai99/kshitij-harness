import { useId } from 'react'
import { BookOpen, Cable, ChevronDown, Plug, Sparkles, Workflow } from 'lucide-react'
import type { ProviderImports } from '../types'

// Popover support does not guarantee a usable implicit CSS anchor.
function positionList(list: HTMLUListElement) {
  const trigger = list.previousElementSibling!.getBoundingClientRect()
  list.style.top = `${trigger.bottom + 6}px`
  list.style.left = `${Math.max(8, Math.min(trigger.left, window.innerWidth - list.offsetWidth - 8))}px`
}

function trackPosition(list: HTMLUListElement | null) {
  if (!list) return
  const bar = list.closest('.topbar')
  const update = () => {
    if (list.matches(':popover-open')) positionList(list)
  }
  const observer = new ResizeObserver(update)
  observer.observe(list)
  if (bar) observer.observe(bar)
  window.addEventListener('resize', update)
  return () => {
    observer.disconnect()
    window.removeEventListener('resize', update)
  }
}

export function ActiveImportsBar({ imports }: { imports?: ProviderImports }) {
  const prefix = useId()
  const { plugins, skills, hooks, rules, mcp = [] } = imports ?? {}
  const groups = [
    { label: 'Plugins', Icon: Plug, items: plugins },
    { label: 'Skills', Icon: Sparkles, items: skills },
    { label: 'Hooks', Icon: Workflow, items: hooks },
    { label: 'Rules', Icon: BookOpen, items: rules },
  ]
  if (!groups.some(({ items }) => items?.length) && !mcp.length) return null

  return (
    <section className="active-imports-bar" aria-label="Active session imports">
      {groups.map(({ label, Icon, items }) => {
        if (!items?.length) return null
        const id = `${prefix}-${label}`
        return (
          <div key={label}>
            <button type="button" className="topbar-pill" popoverTarget={id}>
              <Icon size={13} aria-hidden="true" />
              {label}
              <span className="worker-badge">{items.length}</span>
              <ChevronDown size={12} aria-hidden="true" />
            </button>
            <ul ref={trackPosition} id={id} popover="auto" className="popover-panel import-list" aria-label={label}>
              {items.map((item, index) => <li key={index}>{item}</li>)}
            </ul>
          </div>
        )
      })}
      {mcp.length > 0 && (
        <span className="active-import-pill" title={mcp.join(', ')}>
          <Cable size={13} aria-hidden="true" /> MCP: {mcp.length}
        </span>
      )}
    </section>
  )
}
