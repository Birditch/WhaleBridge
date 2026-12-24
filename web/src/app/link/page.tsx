import type { Metadata } from 'next'
import '@/approve/approve.css'
import { Approve } from '@/approve/approve'
import { Brand } from '@/parts/brand'
import { Footer } from '@/parts/footer'

export const metadata: Metadata = { title: '批准设备登录 · 鲸桥' }

export default function Page() {
  return (
    <>
      <a className="skip" href="#main">
        跳到主要内容
      </a>
      <header>
        <div className="wrap bar">
          <Brand />
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <div className="card box">
          <Approve />
        </div>
      </main>
      <Footer>
        <span>只批准你自己刚刚发起的登录</span>
      </Footer>
    </>
  )
}
