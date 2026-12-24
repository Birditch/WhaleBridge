import { defineConfig, globalIgnores } from 'eslint/config'
import next from 'eslint-config-next/core-web-vitals'
import typescript from 'eslint-config-next/typescript'

export default defineConfig([
  ...next,
  ...typescript,
  {
    rules: {
      // Every page is an entry of its own, and going from one to another is a
      // full load on purpose: what one account saw is gone with its page.
      '@next/next/no-html-link-for-pages': 'off',
      '@next/next/no-location-assign-relative-destination': 'off',
      // Names, addresses and messages come from other people. They are text.
      'react/no-danger': 'error',
      // The policy of the hub allows no inline styles.
      'react/forbid-dom-props': ['error', { forbid: ['style'] }],
    },
  },
  {
    files: ['src/app/layout.tsx'],
    rules: { 'react/no-danger': 'off' }, // one constant script, which the hub allows by its hash
  },
  globalIgnores(['.next/**', 'out/**', 'next-env.d.ts']),
])
