import type { Metadata } from 'next'
import './globals.css'

export const metadata: Metadata = { icons: { icon: 'data:,' } }

// Runs before the first paint so chosen theme and language never flash.
// Constant string: internal/webui hashes and allows it in the CSP automatically.
const boot = `try{const r=document.documentElement,t=localStorage.getItem('wb-theme');if(t)r.dataset.theme=t;const s=localStorage.getItem('wb-lang')||(navigator.language||'');const l=/^en(?:[-_]|$)/i.test(s)?'en':'zh';r.dataset.lang=l;r.lang=l==='en'?'en':'zh-CN'}catch{}`

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    // The script above may set data-theme, data-lang, and lang before React hydrates.
    <html lang="zh-CN" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: boot }} />
      </head>
      <body>{children}</body>
    </html>
  )
}
