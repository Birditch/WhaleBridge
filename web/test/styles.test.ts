// What the style sheets say has to survive the build. The build's minifier keeps one of a
// property and its prefixed twin when the prefixed one is written last, and the one it
// keeps is the prefixed one: the header lost its blur in every browser but Safari that way.
// Written the other way round, prefixed first, both are kept.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { test } from 'node:test'

const SRC = new URL('../src/', import.meta.url)

/** The properties of every block of declarations in a sheet, in the order they are written. */
function blocks(css: string): string[][] {
  const plain = css.replace(/\/\*[\s\S]*?\*\//g, '')
  return [...plain.matchAll(/\{([^{}]*)\}/g)].map(([, body = '']) =>
    body
      .split(';')
      .filter((d) => d.includes(':'))
      .map((d) => d.slice(0, d.indexOf(':')).trim()),
  )
}

/** The prefixed properties of a block that come after their plain twin. */
function misplaced(properties: string[]): string[] {
  return properties.filter((p, i) => {
    const twin = /^-(?:webkit|moz|ms)-(.+)$/.exec(p)?.[1]
    return twin !== undefined && properties.slice(0, i).includes(twin)
  })
}

test('a prefixed property after its plain twin is told apart from one before it', () => {
  const found = (css: string) => blocks(css).flatMap(misplaced)
  assert.deepEqual(found('a { backdrop-filter: blur(1px); -webkit-backdrop-filter: blur(1px); }'), ['-webkit-backdrop-filter'])
  assert.deepEqual(found('a { -webkit-backdrop-filter: blur(1px); backdrop-filter: blur(1px); }'), [])
  assert.deepEqual(found('a { -webkit-font-smoothing: antialiased; color: red; }'), [])
  assert.deepEqual(blocks('/* a { x: y } */ @media (max-width: 1px) { a { color: red; top: 0 } }'), [['color', 'top']])
})

test('every style sheet writes a prefixed property before its plain twin', () => {
  const sheets = readdirSync(SRC, { recursive: true, encoding: 'utf8' }).filter((f) => f.endsWith('.css'))
  assert.ok(sheets.length > 3, 'the style sheets are where this test looks for them')
  const wrong = sheets.flatMap((file) =>
    blocks(readFileSync(new URL(file, SRC), 'utf8')).flatMap((properties) => misplaced(properties).map((p) => `${file}: ${p}`)),
  )
  assert.deepEqual(wrong, [], 'written after its plain twin, the build drops the plain one')
})
