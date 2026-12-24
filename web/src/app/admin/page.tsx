import type { Metadata } from 'next'
import '@/hub/console.css'
import { Operator } from '@/operator/operator'

export const metadata: Metadata = { title: '中继管理 · 鲸桥' }

export default function Page() {
  return <Operator />
}
