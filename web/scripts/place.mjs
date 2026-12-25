// Puts what `next build` exported where the hub is compiled from:
// ../internal/webui/dist, which Go embeds. The directory is replaced as a
// whole, so nothing of an earlier build is left behind; only .keep stays,
// the one file of it that is in git.
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const web = join(dirname(fileURLToPath(import.meta.url)), '..')
const out = join(web, 'out')
const dist = join(web, '..', 'internal', 'webui', 'dist')

if (!existsSync(join(out, 'index.html'))) {
  console.error('place: out/index.html is missing; run next build first')
  process.exit(1)
}
mkdirSync(dist, { recursive: true })
for (const name of readdirSync(dist)) {
  if (name !== '.keep') rmSync(join(dist, name), { recursive: true, force: true })
}
cpSync(out, dist, { recursive: true })
writeFileSync(join(dist, '.keep'), '')
console.log('place: the pages are in internal/webui/dist')
