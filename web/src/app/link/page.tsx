import type { Metadata } from 'next'
import '@/approve/approve.css'
import { ApprovePage } from '@/approve/approve'

export const metadata: Metadata = { title: '批准设备登录 · 鲸桥' }

export default function Page() {
  return <ApprovePage />
}
