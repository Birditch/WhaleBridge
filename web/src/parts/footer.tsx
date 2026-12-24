import { ThemeSelect } from './theme'

export function Footer({ children }: { children: React.ReactNode }) {
  return (
    <footer>
      <div className="wrap">
        {children}
        <ThemeSelect />
      </div>
    </footer>
  )
}
