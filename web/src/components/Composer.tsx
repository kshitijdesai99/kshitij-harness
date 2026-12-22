import React, { useEffect, useMemo, useRef, useState } from 'react'
import { ArrowUp, CornerDownLeft, ImagePlus, Square, X } from 'lucide-react'

interface ComposerProps {
  running: boolean
  projectCommands?: string[]
  onSend: (text: string, imageDataUrl?: string) => Promise<void>
  onCancel: () => Promise<void>
  onError: (msg: string) => void
}

const BUILTIN_COMMANDS = [
  { cmd: '/compact', desc: 'Summarize context and save the session' },
  { cmd: '/new', desc: 'Start a fresh session in this workspace' },
  { cmd: '/fork', desc: 'Fork the last completed turn into a new session' },
  { cmd: '/model', desc: 'Show or switch the active model' },
  { cmd: '/effort', desc: 'Show or switch reasoning effort (low|medium|high)' },
  { cmd: '/auto', desc: 'Toggle automatic command approval (on|off)' },
  { cmd: '/memory explain', desc: 'Show the last retrieval candidate IDs and scores' },
  { cmd: '/memory hybrid on', desc: 'Enable hybrid semantic + keyword retrieval' },
  { cmd: '/memory hybrid off', desc: 'Use keyword-only memory retrieval' },
  { cmd: '/project diagnostics', desc: 'Show startup project & context diagnostics' },
  { cmd: '/connector', desc: 'List active MCP connectors' },
]

function readFileAsDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    if (!file.type.startsWith('image/')) {
      reject(new Error('Only PNG, JPEG, WebP, or GIF images are supported'))
      return
    }
    if (file.size > 10 * 1024 * 1024) {
      reject(new Error('Image exceeds 10 MB limit'))
      return
    }
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('Failed to read image'))
    reader.readAsDataURL(file)
  })
}

export function Composer({
  running,
  projectCommands = [],
  onSend,
  onCancel,
  onError,
}: ComposerProps) {
  const [text, setText] = useState('')
  const [imageDataUrl, setImageDataUrl] = useState<string | null>(null)
  const [imageName, setImageName] = useState<string>('')
  const [sending, setSending] = useState(false)
  const [dragOver, setDragOver] = useState(false)
  const [slashIndex, setSlashIndex] = useState(0)

  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const allCommands = useMemo(() => {
    const custom = projectCommands.map((name) => ({
      cmd: name.startsWith('/') ? name : '/' + name,
      desc: 'Project command / skill',
    }))
    return [...BUILTIN_COMMANDS, ...custom]
  }, [projectCommands])

  const slashSuggestions = useMemo(() => {
    if (running || !text.startsWith('/') || text.includes('\n')) return []
    const q = text.toLowerCase()
    return allCommands.filter((c) => c.cmd.toLowerCase().startsWith(q)).slice(0, 7)
  }, [text, running, allCommands])

  useEffect(() => {
    setSlashIndex(0)
  }, [slashSuggestions.length, text])

  useEffect(() => {
    const el = textareaRef.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, 220) + 'px'
  }, [text])

  const attachFile = async (file: File) => {
    try {
      const dataUrl = await readFileAsDataUrl(file)
      setImageDataUrl(dataUrl)
      setImageName(file.name || 'clipboard image')
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    }
  }

  const handlePaste = async (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const items = e.clipboardData?.items
    if (!items) return
    for (const item of Array.from(items)) {
      if (item.type.startsWith('image/')) {
        const file = item.getAsFile()
        if (file) {
          e.preventDefault()
          await attachFile(file)
          return
        }
      }
    }
  }

  const handleDrop = async (e: React.DragEvent) => {
    e.preventDefault()
    setDragOver(false)
    const file = e.dataTransfer?.files?.[0]
    if (file && file.type.startsWith('image/')) {
      await attachFile(file)
    }
  }

  const submit = async () => {
    const trimmed = text.trim()
    if (!trimmed && !imageDataUrl) return
    setSending(true)
    const draftText = trimmed
    const draftImg = imageDataUrl ?? undefined
    setText('')
    setImageDataUrl(null)
    setImageName('')
    try {
      await onSend(draftText, draftImg)
    } catch (err) {
      setText(draftText)
      if (draftImg) setImageDataUrl(draftImg)
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setSending(false)
      textareaRef.current?.focus()
    }
  }

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (slashSuggestions.length > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        setSlashIndex((i) => (i + 1) % slashSuggestions.length)
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        setSlashIndex((i) => (i - 1 + slashSuggestions.length) % slashSuggestions.length)
        return
      }
      if (e.key === 'Tab') {
        e.preventDefault()
        setText(slashSuggestions[slashIndex].cmd + ' ')
        return
      }
    }
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      if (slashSuggestions.length > 0 && text.trim() === '/') {
        setText(slashSuggestions[slashIndex].cmd)
        return
      }
      void submit()
    }
  }

  return (
    <div
      className={`composer-shell ${dragOver ? 'is-dragover' : ''} ${running ? 'is-running' : ''}`}
      onDragOver={(e) => {
        e.preventDefault()
        setDragOver(true)
      }}
      onDragLeave={() => setDragOver(false)}
      onDrop={(e) => void handleDrop(e)}
    >
      {slashSuggestions.length > 0 && (
        <div className="slash-menu" role="listbox">
          {slashSuggestions.map((item, idx) => (
            <button
              key={item.cmd}
              type="button"
              className={`slash-item ${idx === slashIndex ? 'is-active' : ''}`}
              onMouseDown={(e) => {
                e.preventDefault()
                setText(item.cmd)
                textareaRef.current?.focus()
              }}
            >
              <span className="slash-cmd">{item.cmd}</span>
              <span className="slash-desc">{item.desc}</span>
            </button>
          ))}
        </div>
      )}

      {imageDataUrl && (
        <div className="composer-attachment">
          <img src={imageDataUrl} alt="Attachment preview" className="attachment-thumb" />
          <div className="attachment-meta">
            <span className="attachment-name">{imageName || 'Image attached'}</span>
            <span className="attachment-sub">Ready to send with next message</span>
          </div>
          <button
            type="button"
            className="icon-btn-sm"
            onClick={() => {
              setImageDataUrl(null)
              setImageName('')
            }}
            title="Remove image"
          >
            <X size={14} />
          </button>
        </div>
      )}

      <div className="composer-row">
        <input
          ref={fileInputRef}
          type="file"
          accept="image/png,image/jpeg,image/webp,image/gif"
          hidden
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file) void attachFile(file)
            e.target.value = ''
          }}
        />
        <button
          type="button"
          className="composer-attach-btn"
          disabled={running}
          onClick={() => fileInputRef.current?.click()}
          title={running ? 'Wait for turn to finish to attach an image' : 'Attach image (or paste with Cmd+V)'}
        >
          <ImagePlus size={18} />
        </button>

        <textarea
          ref={textareaRef}
          className="composer-input"
          rows={1}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={handleKeyDown}
          onPaste={(e) => void handlePaste(e)}
          placeholder={
            running
              ? 'Type to steer live while kh works…'
              : 'Ask kh to inspect, edit, test, or delegate… (⌘V for image, / for commands)'
          }
        />

        <div className="composer-actions">
          {running && (
            <button
              type="button"
              className="btn-stop"
              onClick={() => void onCancel()}
              title="Stop active turn"
            >
              <Square size={13} />
              <span>Stop</span>
            </button>
          )}
          <button
            type="button"
            className={`btn-send ${running ? 'btn-steer' : ''}`}
            disabled={sending || (!text.trim() && !imageDataUrl)}
            onClick={() => void submit()}
            title={running ? 'Send live steering message' : 'Send message (Enter)'}
          >
            {running ? <CornerDownLeft size={15} /> : <ArrowUp size={16} />}
            {running && <span>Steer</span>}
          </button>
        </div>
      </div>
    </div>
  )
}
