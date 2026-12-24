import type { Metadata } from 'next'
import './globals.css'

export const metadata: Metadata = { icons: { icon: 'data:,' } }

// Runs before the first paint, so a chosen theme never flashes the other one.
// It is constant: the hub allows it by its hash.
const theme = `try{const t=localStorage.getItem('wb-theme');if(t)document.documentElement.dataset.theme=t}catch{}`

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    // The script above may set data-theme before React looks at this element.
    <html lang="zh-CN" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: theme }} />
      </head>
      <body>{children}</body>
    </html>
  )
}
