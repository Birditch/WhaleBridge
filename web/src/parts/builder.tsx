'use client'
// Interactive whale service command builder shared by the landing page and console drawers.
import { useState } from 'react'
import { useSharedI18n } from '@/i18n/use-i18n'
import { buildServiceCommand, PRESETS, presetOf, type PresetId } from '@/lib/builder'
import { modeOf } from '@/lib/meaning'
import type { Mode } from '@/lib/types'
import { CopyCommand } from './command'
import { SlidersIcon } from './icons'

interface Props {
  deviceName?: string
  webAvailable?: boolean
  compact?: boolean
  onCopied?: (copied: boolean, text: string, pre: HTMLPreElement | null) => void
}

export function CommandBuilder({ deviceName, webAvailable = true, compact = false, onCopied }: Props) {
  const { locale, t } = useSharedI18n()
  const b = t.builder
  const [presetId, setPresetId] = useState<PresetId>('ssh')
  const [name, setName] = useState('ssh')
  const [target, setTarget] = useState('22')
  const [mode, setMode] = useState<Mode>('private')

  const preset = presetOf(presetId)
  const allowedModes = preset.allowedModes.filter((m) => webAvailable || (m !== 'login' && m !== 'public'))

  function selectPreset(id: PresetId) {
    const next = presetOf(id)
    setPresetId(id)
    setName(next.defaultName)
    setTarget(next.defaultTarget)
    const defaultAllowed = !webAvailable && (next.defaultMode === 'login' || next.defaultMode === 'public') ? 'private' : next.defaultMode
    setMode(defaultAllowed)
  }

  const built = buildServiceCommand({ presetId, name, target, mode, deviceName, webAvailable })

  return (
    <div className={compact ? 'builder builder-compact' : 'card builder'}>
      {!compact && (
        <div className="builder-head">
          <span className="builder-icon">
            <SlidersIcon className="icon-sm" />
          </span>
          <div>
            <h3>{b.heading}</h3>
            <p className="dim">{b.lead}</p>
          </div>
        </div>
      )}

      <div className="builder-presets" role="group" aria-label={b.presetAria}>
        {PRESETS.map((p) => (
          <button
            key={p.id}
            type="button"
            className="builder-preset"
            aria-pressed={presetId === p.id}
            onClick={() => selectPreset(p.id)}
          >
            {b.presets[p.id]}
          </button>
        ))}
      </div>

      <div className="builder-fields">
        <label className="builder-field">
          <span>{b.fieldName}</span>
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={preset.defaultName}
            maxLength={32}
            autoComplete="off"
            spellCheck={false}
          />
        </label>
        {presetId !== 'orca' && (
          <label className="builder-field">
            <span>{b.fieldTarget}</span>
            <input
              type="text"
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              placeholder={b.fieldTargetPlaceholder}
              maxLength={64}
              autoComplete="off"
              spellCheck={false}
            />
          </label>
        )}
        <label className="builder-field">
          <span>{b.fieldMode}</span>
          <select value={built.mode} onChange={(e) => setMode(e.target.value as Mode)} disabled={allowedModes.length <= 1}>
            {allowedModes.map((m) => (
              <option key={m} value={m}>
                {modeOf(m, locale)[0]} ({m})
              </option>
            ))}
          </select>
        </label>
      </div>

      {built.needsLan && <p className="builder-hint pill acc">{b.lanAutoNote}</p>}
      {presetId === 'orca' && <p className="builder-hint dim">{b.orcaNote}</p>}

      <div className="builder-out">
        <div>
          <span className="builder-step">{b.hostLabel}</span>
          <CopyCommand text={built.host} label={b.hostLabel} onCopied={onCopied} />
        </div>
        <div>
          <span className="builder-step">{b.clientLabel}</span>
          {built.usesBrowser ? (
            <div className="builder-note-box">
              <code>{built.client}</code>
              <small>{built.mode === 'link' ? b.linkNote : b.browserNote}</small>
            </div>
          ) : (
            <CopyCommand text={built.client} label={b.clientLabel} onCopied={onCopied} />
          )}
        </div>
      </div>
    </div>
  )
}
