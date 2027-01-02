import type {
  SSEEvent,
  StateSnapshot,
  TimelineItem,
  TurnStats,
} from '../types'

function isActivityItem(item: TimelineItem): boolean {
  return (
    item.kind === 'tool' ||
    item.kind === 'hosted_action' ||
    item.kind === 'action'
  )
}

export type GroupedTimelineEntry =
  | { type: 'single'; item: TimelineItem }
  | { type: 'activity'; key: string; items: TimelineItem[] }

export function groupTimeline(timeline: TimelineItem[]): GroupedTimelineEntry[] {
  const entries: GroupedTimelineEntry[] = []
  for (const item of timeline) {
    if (isActivityItem(item)) {
      const prev = entries[entries.length - 1]
      if (prev && prev.type === 'activity') {
        prev.items.push(item)
      } else {
        entries.push({
          type: 'activity',
          key: `activity-${item.id}`,
          items: [item],
        })
      }
    } else {
      entries.push({ type: 'single', item })
    }
  }
  return entries
}

export function applySSEEvent(
  prev: StateSnapshot | null,
  ev: SSEEvent,
): StateSnapshot | null {
  if (ev.type === 'state') {
    return ev.data as StateSnapshot
  }
  if (!prev) return prev

  switch (ev.type) {
    case 'status':
      return {
        ...prev,
        running: Boolean(ev.data?.running),
        activity: ev.data?.activity ?? '',
      }
    case 'item_upsert': {
      const item = ev.data as TimelineItem
      const list = prev.timeline ?? []
      const idx = list.findIndex((x) => x.id === item.id)
      const nextTimeline =
        idx >= 0
          ? list.map((x, i) => (i === idx ? item : x))
          : [...list, item]
      return { ...prev, timeline: nextTimeline }
    }
    case 'assistant_delta': {
      const { id, delta } = ev.data as { id: string; delta: string }
      const list = prev.timeline ?? []
      const idx = list.findIndex((x) => x.id === id)
      if (idx < 0) return prev
      const nextTimeline = [...list]
      nextTimeline[idx] = {
        ...nextTimeline[idx],
        text: (nextTimeline[idx].text || '') + delta,
        streaming: true,
      }
      return { ...prev, timeline: nextTimeline }
    }
    case 'approval_request': {
      const current = prev.pending_approvals ?? []
      const exists = current.some((a) => a.id === ev.data.id)
      if (exists) return prev
      return {
        ...prev,
        pending_approvals: [...current, ev.data],
      }
    }
    case 'approval_resolved':
      return {
        ...prev,
        pending_approvals: (prev.pending_approvals ?? []).filter(
          (a) => a.id !== ev.data.id,
        ),
      }
    case 'stats':
      return {
        ...prev,
        last_stats: ev.data as TurnStats,
      }
    case 'workers':
      return {
        ...prev,
        workers: ev.data ?? [],
      }
    case 'session_title':
      if (ev.data?.id === prev.session_id && ev.data?.title) {
        return {
          ...prev,
          session_title: ev.data.title,
        }
      }
      return prev
    case 'memory_recall':
      return {
        ...prev,
        last_memory_used: Boolean(ev.data?.used),
        last_memory_bytes: Number(ev.data?.bytes || 0),
        last_memory_summary: String(ev.data?.summary || ''),
      }
    default:
      return prev
  }
}
