'use client'
// /admin: the relay as its operator sees it. Nothing here is asked for before
// the hub has said that whoever is signed in is an administrator.
import { useState } from 'react'
import { useHash } from '@/lib/browser'
import { operatorRoute, type OperatorView } from '@/lib/routes'
import { Frame } from '@/hub/frame'
import { useMe } from '@/hub/store'
import { ALL, AUDIT, AuditView, DevicesView, OVERVIEW, OverviewView, USERS, UsersView } from './views'

const TABS: [view: OperatorView, href: string, text: string][] = [
  ['overview', '#/', '概览'],
  ['users', '#/users', '用户'],
  ['devices', '#/devices', '全部设备'],
  ['audit', '#/audit', '操作记录'],
]

export function Operator() {
  const hash = useHash() ?? ''
  const view = operatorRoute(hash)
  const [depth, setDepth] = useState(100) // how many audit entries are asked for
  const needs = { overview: [OVERVIEW], users: [USERS], devices: [ALL], audit: [AUDIT + depth, USERS] }[view]
  return (
    <Frame
      here={'/admin' + hash}
      title={(me) => (me.admin ? TABS.find(([v]) => v === view)![2] + ' · 中继管理' : '不对这个账号开放')}
      needs={(me) => (me.admin ? needs : [])}
      tabs={(me) => [
        { href: '/app', text: '设备与服务', current: false },
        { href: '/app#/keys', text: 'API 密钥', current: false },
        ...(me.admin ? [{ href: '/admin', text: '中继管理', current: true }] : []),
      ]}
    >
      {() => (
        <Gate>
          <div className="opbar">
            <b>中继管理</b>
            <span className="dim"> 这里的内容和操作涉及所有用户，不只是你自己。</span>
            <nav aria-label="中继管理">
              {TABS.map(([v, href, text]) => (
                <a key={v} href={href} aria-current={v === view ? 'page' : undefined}>
                  {text}
                </a>
              ))}
            </nav>
          </div>
          {view === 'users' ? (
            <UsersView />
          ) : view === 'devices' ? (
            <DevicesView />
          ) : view === 'audit' ? (
            <AuditView depth={depth} deepen={setDepth} />
          ) : (
            <OverviewView />
          )}
        </Gate>
      )}
    </Frame>
  )
}

function Gate({ children }: { children: React.ReactNode }) {
  return useMe().admin ? (
    <div>{children}</div>
  ) : (
    <div className="card blank">
      <h1>这个页面不对你的账号开放</h1>
      <p>中继管理只供这个门户的管理员使用。你自己的设备和服务在控制台里。</p>
      <a className="btn primary" href="/app">
        打开控制台
      </a>
    </div>
  )
}
