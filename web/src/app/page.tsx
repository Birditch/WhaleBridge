import type { Metadata } from 'next'
import '@/parts/header.css'
import '@/home/home.css'
import { HomePage } from '@/home/page-view'

export const metadata: Metadata = {
  title: '鲸桥 WhaleBridge · 访问自己设备上的服务',
  description:
    '鲸桥是一条安全隧道：把你自己设备上的 Orca、SSH、HTTP/HTTPS 网页、API、WebSocket、NAS 或任意 TCP、UDP 服务，接给你允许的人。设备只向外连接，不开端口，不需要公网 IP。',
}

export default function Home() {
  return <HomePage />
}
