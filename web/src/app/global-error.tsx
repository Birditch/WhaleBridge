'use client'
import { useLayoutEffect } from 'react'
import './globals.css'
import { useSharedI18n } from '@/i18n/use-i18n'
import { restorePreferences } from '@/lib/browser'
import { htmlLang } from '@/lib/locale'
import { Plain } from '@/parts/plain'

// Stands in for the whole document when a page fails, so it brings its own.
export default function GlobalError() {
  useLayoutEffect(restorePreferences, [])
  const { locale, t } = useSharedI18n()
  return (
    <html lang={htmlLang(locale)}>
      <body>
        <title>{t.plain.errorTitle + t.brand.pageSuffix}</title>
        <Plain title={t.plain.errorTitle}>
          <p role="alert">{t.plain.errorBody}</p>
          <p className="acts">
            <button type="button" className="primary" onClick={() => location.reload()}>
              {t.plain.reloadBtn}
            </button>
          </p>
        </Plain>
      </body>
    </html>
  )
}
