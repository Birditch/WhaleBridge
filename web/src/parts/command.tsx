'use client'
// Unified copyable command block shared across landing page, scenarios, guide, and consoles.
import { useEffect, useRef, useState } from 'react'
import { useSharedI18n } from '@/i18n/use-i18n'
import { CheckIcon, CopyIcon } from './icons'

interface Props {
  text: string
  label?: string
  kind?: 'shell' | 'config'
  focus?: boolean
  /** Optional callback for external live regions or toast notifications. */
  onCopied?: (copied: boolean, text: string, pre: HTMLPreElement | null) => void
}

export function CopyCommand({ text, label, kind = 'shell', focus, onCopied }: Props) {
  const { t } = useSharedI18n()
  const what = label ?? t.common.commandLabel
  const pre = useRef<HTMLPreElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [state, setState] = useState<'idle' | 'copied' | 'selected'>('idle')

  useEffect(() => {
    if (focus) button.current?.focus()
  }, [focus])
  useEffect(() => () => clearTimeout(timer.current), [])

  async function handleCopy() {
    let ok = false
    try {
      await navigator.clipboard.writeText(text)
      ok = true
      setState('copied')
    } catch {
      if (pre.current) getSelection()?.selectAllChildren(pre.current)
      setState('selected')
    }
    onCopied?.(ok, text, pre.current)
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setState('idle'), 2400)
  }

  return (
    <div className={kind === 'config' ? 'cmd cmd-config' : 'cmd'} data-state={state !== 'idle' ? state : undefined}>
      <pre tabIndex={0} ref={pre}>
        {text}
      </pre>
      <button type="button" ref={button} aria-label={t.common.copyLabel(what, text)} onClick={() => void handleCopy()}>
        {state === 'copied' ? <CheckIcon /> : <CopyIcon />}
        <span>{state === 'copied' ? t.common.copied : state === 'selected' ? t.common.selected : t.common.copy}</span>
      </button>
    </div>
  )
}
