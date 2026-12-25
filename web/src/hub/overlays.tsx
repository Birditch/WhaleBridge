'use client'
// The one dialog and the one toast of a console.
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { messageOf } from '@/lib/api'
import { dismiss, useHub, type SheetSpec } from './store'

export function Sheet() {
  const { sheet } = useHub()
  return sheet && <Dialog key={sheet.id} id={sheet.id} sheet={sheet} />
}

function Dialog({ id, sheet }: { id: number; sheet: SheetSpec }) {
  const box = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState('')
  const [after, setAfter] = useState<ReactNode>(null)
  useLayoutEffect(() => {
    const d = box.current!
    d.showModal()
    ;(d.querySelector<HTMLElement>('input:not([type=checkbox])') ?? d.querySelector<HTMLElement>('.foot button'))?.focus()
    return () => d.close() // gives the focus back to where it came from
  }, [])

  async function submit(e: React.SubmitEvent<HTMLFormElement>) {
    e.preventDefault()
    if (busy) return
    const form = new FormData(e.currentTarget)
    setBusy(true)
    setWrong('')
    try {
      const next = await sheet.submit(form)
      if (next) setAfter(next)
      else dismiss(id)
    } catch (x) {
      setWrong(messageOf(x))
    }
    setBusy(false)
  }

  return (
    <dialog
      ref={box}
      aria-labelledby="dlgT"
      onClose={(e) => {
        // Closing ends what the dialog showed, a new key included.
        if (!e.currentTarget.open) dismiss(id)
      }}
    >
      {after ?? (
        <form noValidate onSubmit={submit}>
          <h2 id="dlgT">{sheet.title}</h2>
          {sheet.body}
          <p className="wrong" role="alert">
            {wrong}
          </p>
          <div className="foot">
            <button type="button" onClick={() => dismiss(id)}>
              取消
            </button>
            <button className={sheet.tone} disabled={busy}>
              {busy ? '正在提交…' : sheet.yes}
            </button>
          </div>
        </form>
      )}
    </dialog>
  )
}

export function Toast() {
  const box = useRef<HTMLDivElement>(null)
  const { toast } = useHub()
  useEffect(() => {
    const t = box.current
    if (!t || !toast) return
    t.hidePopover()
    t.showPopover() // enters the top layer again, above any open dialog
    const timer = setTimeout(() => t.hidePopover(), 6000)
    return () => clearTimeout(timer)
  }, [toast])
  return (
    <div id="toast" role="status" popover="manual" ref={box}>
      {toast?.text}
    </div>
  )
}
