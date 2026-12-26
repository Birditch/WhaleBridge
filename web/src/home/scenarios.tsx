'use client'
// Interactive usage scenario playbook on the landing page with full WAI-ARIA tablist keyboard support.
import { useRef, useState, type KeyboardEvent } from 'react'
import { HOME_MESSAGES } from '@/i18n/home'
import { SCENARIOS, type Scenario, type ScenarioId, type ScenarioStep } from '@/i18n/scenarios'
import { useMessages, useSharedI18n } from '@/i18n/use-i18n'
import { CopyCommand } from '@/parts/command'
import {
  AlertIcon,
  ArrowRightIcon,
  DatabaseIcon,
  GlobeIcon,
  HardDriveIcon,
  LaptopIcon,
  MonitorIcon,
  RelayIcon,
  ServerIcon,
  SparkIcon,
  TerminalIcon,
} from '@/parts/icons'

function ScenarioIcon({ id }: { id: ScenarioId }) {
  switch (id) {
    case 'orca':
      return <SparkIcon className="icon-sm" />
    case 'ssh':
      return <TerminalIcon className="icon-sm" />
    case 'http':
      return <GlobeIcon className="icon-sm" />
    case 'tcp':
      return <DatabaseIcon className="icon-sm" />
    case 'nas':
      return <HardDriveIcon className="icon-sm" />
    case 'desktop':
      return <MonitorIcon className="icon-sm" />
    case 'ws':
      return <RelayIcon className="icon-sm" />
  }
}

function StepBlock({ step, onStatus }: { step: ScenarioStep; onStatus: (s: string) => void }) {
  const { t } = useSharedI18n()
  return (
    <div className="sc-step">
      <h5>{step.title}</h5>
      <p>{step.description}</p>
      {step.command && (
        <CopyCommand
          text={step.command}
          kind={step.kind}
          onCopied={(ok) => onStatus(ok ? t.common.copiedCmdStatus : t.common.selectedCmdStatus)}
        />
      )}
    </div>
  )
}

export function Scenarios() {
  const { locale, t } = useMessages(HOME_MESSAGES)
  const list = SCENARIOS[locale]
  const [activeId, setActiveId] = useState<ScenarioId>('orca')
  const [status, setStatus] = useState('')
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([])
  const active: Scenario = list.find((s) => s.id === activeId) ?? list[0]!

  const visitorBadge =
    active.visitor === 'none'
      ? t.scenariosVisitorNoInstall
      : active.visitor === 'whale'
        ? t.scenariosVisitorNeedsWhale
        : t.scenariosVisitorEither

  function onTabKeyDown(e: KeyboardEvent<HTMLButtonElement>, index: number) {
    let next = -1
    if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (index + 1) % list.length
    else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (index - 1 + list.length) % list.length
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = list.length - 1
    if (next < 0) return
    e.preventDefault()
    const target = list[next]
    if (target) {
      setActiveId(target.id)
      tabRefs.current[next]?.focus()
    }
  }

  return (
    <div className="scenarios">
      <div className="sc-tabs" role="tablist" aria-label={t.scenariosTabAria}>
        {list.map((sc, idx) => {
          const selected = sc.id === active.id
          return (
            <button
              key={sc.id}
              ref={(el) => {
                tabRefs.current[idx] = el
              }}
              type="button"
              role="tab"
              id={`tab-${sc.id}`}
              tabIndex={selected ? 0 : -1}
              aria-selected={selected}
              aria-controls={`panel-${sc.id}`}
              className={selected ? 'sc-tab active' : 'sc-tab'}
              onClick={() => setActiveId(sc.id)}
              onKeyDown={(e) => onTabKeyDown(e, idx)}
            >
              <span className="sc-tab-icon">
                <ScenarioIcon id={sc.id} />
              </span>
              <span className="sc-tab-text">
                <b>{sc.label}</b>
                <small>{sc.shortTag}</small>
              </span>
            </button>
          )
        })}
      </div>

      <div className="card sc-panel" role="tabpanel" id={`panel-${active.id}`} aria-labelledby={`tab-${active.id}`}>
        <div className="sc-head">
          <div className="sc-head-copy">
            <div className="sc-badges">
              <span className="pill acc">{active.proto}</span>
              {active.modes.map((m) => (
                <span key={m} className="pill mono">
                  {m}
                </span>
              ))}
              <span className="pill ok">{visitorBadge}</span>
              {active.experimental && <span className="pill warn">{t.scenariosExperimental}</span>}
            </div>
            <h3>{active.title}</h3>
            <p className="sc-tagline">{active.tagline}</p>
          </div>
        </div>

        <div className="sc-methods">
          {active.methods.map((method) => (
            <article key={method.id} className="sc-method">
              <div className="sc-method-head">
                <div>
                  <h4>{method.title}</h4>
                  <p>{method.summary}</p>
                </div>
                <span className="pill acc mono">{method.badge}</span>
              </div>

              <div className="sc-flow" aria-label={t.scenariosFlowLabel}>
                <span className="sc-flow-node">{method.flow[0]}</span>
                <ArrowRightIcon className="sc-flow-arrow" />
                <span className="sc-flow-mid">{method.flow[1]}</span>
                <ArrowRightIcon className="sc-flow-arrow" />
                <span className="sc-flow-node">{method.flow[2]}</span>
              </div>

              <div className="sc-cols">
                <div className="sc-col">
                  <div className="sc-col-title">
                    <ServerIcon className="icon-sm" />
                    <span>{t.scenariosHostSide}</span>
                  </div>
                  <div className="sc-step-list">
                    {method.hostSteps.map((step) => (
                      <StepBlock key={step.title} step={step} onStatus={setStatus} />
                    ))}
                  </div>
                </div>

                <div className="sc-col">
                  <div className="sc-col-title">
                    <LaptopIcon className="icon-sm" />
                    <span>{t.scenariosClientSide}</span>
                  </div>
                  <div className="sc-step-list">
                    {method.clientSteps.map((step) => (
                      <StepBlock key={step.title} step={step} onStatus={setStatus} />
                    ))}
                  </div>
                </div>
              </div>
            </article>
          ))}
        </div>

        <div className="sc-tips">
          <div className="sc-tips-title">
            <AlertIcon className="icon-sm" />
            <span>{t.scenariosTipsHeading}</span>
          </div>
          <ul>
            {active.tips.map((tip) => (
              <li key={tip}>{tip}</li>
            ))}
          </ul>
        </div>
      </div>

      <p className="sr" role="status">
        {status}
      </p>
    </div>
  )
}
