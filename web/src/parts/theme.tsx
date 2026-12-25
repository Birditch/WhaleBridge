'use client'
import { setTheme, useTheme } from '@/lib/browser'

export function ThemeSelect() {
  return (
    <label>
      外观{' '}
      <select name="theme" value={useTheme()} onChange={(e) => setTheme(e.target.value)}>
        <option value="">跟随系统</option>
        <option value="light">浅色</option>
        <option value="dark">深色</option>
      </select>
    </label>
  )
}
