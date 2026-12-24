// Fails when an exported page needs more than the hub's policy allows: inline
// styles, inline event handlers, or anything from another host. Inline
// <script> is fine, because the hub allows each one by its hash.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

// Another directory may be named, which is how the tests of this check use it.
const out = process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), '..', 'out')
const PAGES = ['index.html', 'app.html', 'admin.html', 'link.html', '404.html']
// The source code, as a link to follow. Avatars come at run time and never stand in a page.
const LINKS = /^https:\/\/github\.com\/Birditch\/WhaleBridge(?:[/#?]|$)/

const files = existsSync(out) ? readdirSync(out, { recursive: true, encoding: 'utf8' }) : []
const wrong = PAGES.filter((p) => !files.includes(p)).map((p) => `${p}: missing`)

const decode = (v) => v.replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&')
const outside = (v) => /^(?:[a-z][a-z0-9+.-]*:|[\\/]{2})/i.test(v.trim())

for (const file of files.filter((f) => f.endsWith('.html'))) {
  const say = (what) => wrong.push(`${file}: ${what}`)
  // What a script contains is not markup.
  const html = readFileSync(join(out, file), 'utf8').replace(/(<script\b[^>]*>)[\s\S]*?<\/script>/gi, '$1</script>')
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
        if (value.startsWith('/_next/') && !files.includes(relative('/', value.split(/[?#]/)[0]))) say(`${value} is not in the export`)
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
console.log(`check-export: ${files.filter((f) => f.endsWith('.html')).length} pages, nothing inline but scripts, nothing from elsewhere`)
