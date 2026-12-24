// The check that guards the build has to notice what it is there for.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const check = fileURLToPath(new URL('../scripts/check-export.mjs', import.meta.url))

function run(body: string) {
  const dir = mkdtempSync(join(tmpdir(), 'whale-export-'))
  try {
    for (const page of ['index', 'app', 'admin', 'link', '404'])
      writeFileSync(join(dir, page + '.html'), `<!doctype html><title>a</title>${page === 'app' ? body : ''}`)
    const r = spawnSync(process.execPath, [check, dir], { encoding: 'utf8' })
    return { ok: r.status === 0, said: r.stderr }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

test('what the policy allows passes', () => {
  const r = run(
    '<script>var a="<p style=x onclick=y>"</script><link rel="icon" href="data:,"><a href="/app#/">x</a><a href="https://github.com/Birditch/WhaleBridge">y</a><p data-style="1">style="a"</p>',
  )
  assert.ok(r.ok, r.said)
})

for (const [what, html] of Object.entries({
  'a style attribute': '<p style="color:red">x</p>',
  'an unquoted style attribute': '<p class=a style=color:red>x</p>',
  'a style element': '<style>a{}</style>',
  'an event handler': '<button type="button" onclick="x()">x</button>',
  'a script from elsewhere': '<script src="https://cdn.example/x.js"></script>',
  'an address without a scheme': '<img src="//cdn.example/x.png">',
  'a link to elsewhere': '<a href="https://example.com/">x</a>',
  'something like the source code': '<a href="https://github.com/Birditch/WhaleBridgeX">x</a>',
  'a script address': '<a href="javascript:x()">x</a>',
  'a file that is not there': '<script src="/_next/static/none.js"></script>',
}))
  test(what + ' is caught', () => {
    const r = run(html)
    assert.ok(!r.ok)
    assert.match(r.said, /app\.html: /)
  })
