'use client'
// The one dialog and the one toast of a console.
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useSharedI18n } from '@/i18n/use-i18n'
import { messageOf } from '@/lib/api'
import { dismiss, useHub, type SheetSpec } from './store'

export function Sheet() {
  const { sheet } = useHub()
  return sheet && <Dialog key={sheet.id} id={sheet.id} sheet={sheet} />
}

function Dialog({ id, sheet }: { id: number; sheet: SheetSpec }) {
  const { t } = useSharedI18n()
  const box = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState('')
  const [after, setAfter] = useState<ReactNode>(null)
  useLayoutEffect(() => {
    const d = box.current!
    d.showModal()
    ;(d.querySelector<HTMLElement>('input:not([type=checkbox]), select') ?? d.querySelector<HTMLElement>('.foot button'))?.focus()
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
              {t.common.cancel}
            </button>
            <button className={sheet.tone} disabled={busy}>
              {busy ? t.common.submitBusy : sheet.yes}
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
  const [shown, setShown] = useState(false)
  useEffect(() => {
    const el = box.current
    if (!el || !toast) return
    const hasPopover = typeof el.showPopover === 'function'
    if (hasPopover) {
      try {
        el.hidePopover()
      } catch {
        // Ignore if not currently open.
      }
      el.showPopover()
    } else {
      setShown(true)
    }
    const timer = setTimeout(() => {
      if (hasPopover) {
        try {
          el.hidePopover()
        } catch {
          // Ignore if already dismissed.
        }
      } else {
        setShown(false)
      }
    }, 6000)
    return () => clearTimeout(timer)
  }, [toast])
  return (
    <div id="toast" role="status" popover="manual" data-open={shown ? 'true' : undefined} ref={box}>
      {toast?.text}
    </div>
  )
}
