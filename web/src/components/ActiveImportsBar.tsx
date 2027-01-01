import { BookOpen, Cable, Plug, Sparkles, Workflow } from 'lucide-react'
import type { ProviderImports } from '../types'

export function ActiveImportsBar({ imports }: { imports?: ProviderImports }) {
  const { plugins = [], skills = [], hooks = [], rules = [], mcp = [] } = imports ?? {}
  if (!plugins.length && !skills.length && !hooks.length && !rules.length && !mcp.length) {
    return null
  }

  return (
    <section className="active-imports-bar" aria-label="Active session imports">
      {plugins.map((plugin) => (
        <span className="active-import-pill" key={plugin} title={plugin}>
          <Plug size={13} aria-hidden="true" /> Plugin: {plugin}
        </span>
      ))}
      {skills.length > 0 && (
        <span className="active-import-pill" title={skills.join(', ')}>
          <Sparkles size={13} aria-hidden="true" /> Skills: {skills.length}
        </span>
      )}
      {hooks.length > 0 && (
        <span className="active-import-pill" title={hooks.join(', ')}>
          <Workflow size={13} aria-hidden="true" /> Hooks: {hooks.length}
        </span>
      )}
      {rules.length > 0 && (
        <span className="active-import-pill" title={rules.join(', ')}>
          <BookOpen size={13} aria-hidden="true" /> Rules active
        </span>
      )}
      {mcp.length > 0 && (
        <span className="active-import-pill" title={mcp.join(', ')}>
          <Cable size={13} aria-hidden="true" /> MCP: {mcp.length}
        </span>
      )}
    </section>
  )
}
