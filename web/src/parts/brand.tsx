'use client'
import { useSharedI18n } from '@/i18n/use-i18n'
import { WhaleIcon } from './icons'

export function Brand({ badge, href = '/' }: { badge?: string; href?: string }) {
  const { t } = useSharedI18n()
  return (
    <a className="brand" href={href}>
      <span className="brand-mark">
        <WhaleIcon />
      </span>
      <span className="brand-text">
        <span>{t.brand.primary}</span>
        {badge ? <span className="brand-badge">{badge}</span> : <small>{t.brand.secondary}</small>}
      </span>
    </a>
  )
}
