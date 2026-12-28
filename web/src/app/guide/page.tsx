import type { Metadata } from 'next'
import '@/parts/header.css'
import '@/guide/guide.css'
import { GuidePage } from '@/guide/guide'

export const metadata: Metadata = {
  title: '使用方法 · 鲸桥 WhaleBridge',
  description:
    '鲸桥怎么用：安装 whale、登录、把 SSH、网页、数据库等服务接出去、从另一台设备访问、检查状态、更新和卸载。每一步都是可以直接复制的命令。',
}

export default function Page() {
  return <GuidePage />
}
