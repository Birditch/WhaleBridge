import { Brand } from './brand'
import { Footer } from './footer'

/** A page that only says something: not found, or broken. */
export function Plain({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <>
      <header>
        <div className="wrap bar">
          <Brand />
        </div>
      </header>
      <main id="main" className="wrap plain">
        <h1>{title}</h1>
        {children}
      </main>
      <Footer>
        <span>鲸桥 WhaleBridge</span>
        <a href="/setup.md">命令与 API 说明</a>
      </Footer>
    </>
  )
}
