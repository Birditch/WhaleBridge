// Fails when an exported page needs more than the hub's policy allows: inline
// styles, inline event handlers, anything from another host, or operator-only
// API/bundle code leaking into public/account HTML routes.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

// Another directory may be named, which is how the tests of this check use it.
const out = process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), '..', 'out')
const PAGES = ['index.html', 'guide.html', 'app.html', 'admin.html', 'link.html', '404.html']
const NON_ADMIN_PAGES = new Set(['index.html', 'guide.html', 'app.html', 'link.html', '404.html'])
// Operator-only strings that must NEVER ship in chunks loaded by non-admin pages.
const ADMIN_MARKERS = ['/api/v1/admin', '运营管理台 · 鲸桥', 'Hub Admin Console']
// The source code, as a link to follow. Avatars come at run time and never stand in a page.
const LINKS = /^https:\/\/github\.com\/Birditch\/WhaleBridge(?:[/#?]|$)/

const files = existsSync(out) ? readdirSync(out, { recursive: true, encoding: 'utf8' }) : []
const wrong = PAGES.filter((p) => !files.includes(p)).map((p) => `${p}: missing`)

const decode = (v) =>
  v
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
const outside = (v) => /^(?:[a-z][a-z0-9+.-]*:|[\\/]{2})/i.test(v.trim())

const chunkCache = new Map()
const readChunk = (rel) => {
  if (!chunkCache.has(rel)) {
    const full = join(out, rel)
    chunkCache.set(rel, existsSync(full) ? readFileSync(full, 'utf8') : '')
  }
  return chunkCache.get(rel)
}

for (const file of files.filter((f) => f.endsWith('.html'))) {
  const say = (what) => wrong.push(`${file}: ${what}`)
  const rawHtml = readFileSync(join(out, file), 'utf8')
  const pageScripts = new Set()
  // What a script contains is not markup.
  const html = rawHtml.replace(/(<script\b[^>]*>)[\s\S]*?<\/script>/gi, '$1</script>')
  for (const [tag, name, rest] of html.matchAll(/<([a-z][a-z0-9-]*)((?:"[^"]*"|'[^']*'|[^'">])*)>/gi)) {
    if (name.toLowerCase() === 'style') say('a <style> element')
    for (const [, attribute, a, b, c] of rest.matchAll(/([^\s"'=<>/]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/g)) {
      const at = attribute.toLowerCase()
      const value = decode(a ?? b ?? c ?? '')
      if (at === 'style') say(`style="${value}" on ${tag.slice(0, 80)}`)
      if (at.startsWith('on')) say(`${at}="…" on <${name}>`)
      if (['href', 'src', 'srcset', 'imagesrcset', 'action', 'formaction', 'poster', 'data', 'ping', 'xlink:href'].includes(at)) {
        const list = at.endsWith('srcset') ? value.split(',') : [value]
        for (const url of list)
          if (outside(url) && url !== 'data:,' && !(name === 'a' && at === 'href' && LINKS.test(url)))
            say(`${at}="${url}" on <${name}>`)
        // Whatever the export asks this origin for has to be in it.
        if (value.startsWith('/_next/')) {
          const rel = relative('/', value.split(/[?#]/)[0])
          if (!files.includes(rel)) say(`${value} is not in the export`)
          else if (rel.endsWith('.js')) pageScripts.add(rel)
        }
      }
    }
  }
  // Enforce RBAC bundle isolation: non-admin pages must not reference operator chunks or endpoints.
  if (NON_ADMIN_PAGES.has(file)) {
    for (const marker of ADMIN_MARKERS) {
      if (rawHtml.includes(marker)) say(`contains operator-only marker "${marker}"`)
    }
    for (const rel of pageScripts) {
      const js = readChunk(rel)
      for (const marker of ADMIN_MARKERS) {
        if (js.includes(marker)) say(`loads script ${rel} containing operator-only marker "${marker}"`)
      }
    }
  }
}
// Styles travel as files. They may not reach out either.
for (const file of files.filter((f) => f.endsWith('.css')))
  for (const [found, , url] of readFileSync(join(out, file), 'utf8').matchAll(/(url\(\s*["']?|@import\s+["'])([^"')\s]+)/g))
    if (outside(url) && !url.startsWith('data:')) wrong.push(`${file}: ${found}`)

if (wrong.length) {
  console.error('check-export:\n  ' + wrong.join('\n  '))
  process.exit(1)
}
console.log(
  `check-export: ${files.filter((f) => f.endsWith('.html')).length} pages, strict CSP, zero external URLs, admin bundle isolated`,
)
