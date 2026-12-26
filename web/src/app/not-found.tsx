import type { Metadata } from 'next'
import { NotFoundView } from '@/parts/plain'

export const metadata: Metadata = { title: '找不到这个页面 · 鲸桥' }

export default function NotFound() {
  return <NotFoundView />
}
