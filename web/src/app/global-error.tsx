'use client'
import { useLayoutEffect } from 'react'
import './globals.css'
import { restoreTheme } from '@/lib/browser'
import { Plain } from '@/parts/plain'

// Stands in for the whole document when a page fails, so it brings its own.
export default function GlobalError() {
  useLayoutEffect(restoreTheme, [])
  return (
    <html lang="zh-CN">
      <body>
        <title>页面出错了 · 鲸桥</title>
        <Plain title="页面出错了">
          <p role="alert">这个页面没能显示出来。你的设备和服务不受影响。</p>
          <p className="acts">
            <button type="button" className="primary" onClick={() => location.reload()}>
              重新加载
            </button>
          </p>
        </Plain>
      </body>
    </html>
  )
}
