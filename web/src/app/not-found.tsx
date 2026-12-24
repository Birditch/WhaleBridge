import type { Metadata } from 'next'
import { Plain } from '@/parts/plain'

export const metadata: Metadata = { title: '找不到这个页面 · 鲸桥' }

export default function NotFound() {
  return (
    <Plain title="找不到这个页面">
      <p>地址可能写错了，或者这个页面已经不在了。</p>
      <p className="acts">
        <a className="btn primary" href="/app">
          打开控制台
        </a>
        <a className="btn" href="/">
          返回首页
        </a>
      </p>
    </Plain>
  )
}
