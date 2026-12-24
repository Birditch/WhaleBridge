import type { Metadata } from 'next'
import '@/hub/console.css'
import { Account } from '@/account/account'

export const metadata: Metadata = { title: '控制台 · 鲸桥' }

export default function Page() {
  return <Account />
}
