// The guide tells people what to type. Every command it names has to be one the program has,
// both languages have to say the same things, and its markup has to come apart the way it is meant.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { GUIDE_MESSAGES, type Block, type Section } from '../src/i18n/guide.ts'
import { LOCALES } from '../src/lib/locale.ts'
import { leaves, pieces } from '../src/lib/rich.ts'

/** Every block of a section, those inside tabs included. */
function flat(blocks: Block[]): Block[] {
  return blocks.flatMap((b) => (b.kind === 'tabs' ? b.tabs.flatMap((t) => flat(t.blocks)) : [b]))
}

/** Every piece of text a section shows. */
function texts(s: Section): string[] {
  const out = [s.title, s.lead ?? '']
  for (const b of flat(s.blocks)) {
    if (b.kind === 'p' || b.kind === 'h' || b.kind === 'cmd') out.push(b.text)
    else if (b.kind === 'list') out.push(...b.items)
    else if (b.kind === 'table') out.push(...b.head, ...b.rows.flat())
    else if (b.kind === 'cmds') out.push(...b.items.flatMap((i) => [i.what, i.command, i.note ?? '']))
    else if (b.kind === 'note' || b.kind === 'noweb') out.push(b.title, b.text)
    else if (b.kind === 'links') out.push(...b.items.flatMap((i) => [i.label, i.note]))
  }
  return out
}

/** A command as it is typed: what follows a # on a line is said to the reader, not to the shell. */
const typed = (text: string): string =>
  text
    .split('\n')
    .map((line) => line.replace(/\s+#.*$/, ''))
    .join('\n')

test('the markup of the guide comes apart into text, code, bold and links', () => {
  assert.deepEqual(pieces('plain'), [{ kind: 'text', text: 'plain' }])
  assert.deepEqual(pieces('run `whale up` **now**, see [the console](/app).'), [
    { kind: 'text', text: 'run ' },
    { kind: 'code', text: 'whale up' },
    { kind: 'text', text: ' ' },
    { kind: 'bold', text: 'now' },
    { kind: 'text', text: ', see ' },
    { kind: 'link', text: 'the console', href: '/app' },
    { kind: 'text', text: '.' },
  ])
  assert.deepEqual(pieces('`a``b`'), [
    { kind: 'code', text: 'a' },
    { kind: 'code', text: 'b' },
  ])
  assert.deepEqual(pieces(''), [])
  // What is inside code stays as it is written.
  assert.deepEqual(pieces('`**not bold** [x](/y)`'), [{ kind: 'code', text: '**not bold** [x](/y)' }])
})

test('the guide only makes links to this hub and to the source code', () => {
  const kept = (href: string) => pieces(`[x](${href})`)[0]?.kind === 'link'
  for (const href of ['/', '/app', '/#scenarios', '/setup.md', 'https://github.com/Birditch/WhaleBridge', 'https://github.com/Birditch/WhaleBridge/blob/main/docs/en/guide.md#updating'])
    assert.ok(kept(href), href)
  for (const href of ['https://example.com/', '//example.com/x', 'javascript:alert(1)', 'https://github.com/Birditch/WhaleBridgeX', 'https://github.com/other/repo', 'http://github.com/Birditch/WhaleBridge', 'data:text/html,x', 'app'])
    assert.deepEqual(pieces(`[x](${href})`), [{ kind: 'text', text: `[x](${href})` }], href)
  assert.equal(leaves('/app'), false)
  assert.equal(leaves('https://github.com/Birditch/WhaleBridge'), true)
})

test('both languages of the guide have the same sections, in the same shape', () => {
  const { zh, en } = GUIDE_MESSAGES
  assert.deepEqual(Object.keys(en).sort(), Object.keys(zh).sort())
  assert.deepEqual(zh.sections.map((s) => s.id), en.sections.map((s) => s.id))
  for (const locale of LOCALES) {
    const ids = GUIDE_MESSAGES[locale].sections.map((s) => s.id)
    assert.equal(new Set(ids).size, ids.length, `${locale}: a section id is used twice`)
    for (const id of ids) assert.match(id, /^[a-z]+$/, `${locale}: ${id}`)
  }
  zh.sections.forEach((s, i) => {
    const other = en.sections[i]!
    assert.equal(!!s.plain, !!other.plain, s.id)
    assert.equal(!!s.lead, !!other.lead, s.id)
    const a = flat(s.blocks)
    const b = flat(other.blocks)
    assert.deepEqual(a.map((x) => x.kind), b.map((x) => x.kind), `${s.id}: the blocks differ`)
    a.forEach((block, n) => {
      const twin = b[n]!
      if (block.kind === 'table' && twin.kind === 'table') {
        assert.equal(block.head.length, twin.head.length, `${s.id}: table ${n}`)
        assert.equal(block.rows.length, twin.rows.length, `${s.id}: table ${n}`)
        for (const row of [...block.rows, ...twin.rows]) assert.equal(row.length, block.head.length, `${s.id}: ${row[0]}`)
      }
      if (block.kind === 'cmds' && twin.kind === 'cmds') {
        assert.deepEqual(block.items.map((i) => i.command), twin.items.map((i) => i.command), `${s.id}: commands ${n}`)
        assert.deepEqual(block.items.map((i) => !!i.note), twin.items.map((i) => !!i.note), `${s.id}: commands ${n}`)
        assert.equal(new Set(block.items.map((i) => i.command)).size, block.items.length, `${s.id}: a command is listed twice`)
      }
      if (block.kind === 'list' && twin.kind === 'list') assert.equal(block.items.length, twin.items.length, `${s.id}: list ${n}`)
      if (block.kind === 'links' && twin.kind === 'links') assert.equal(block.items.length, twin.items.length, `${s.id}: links ${n}`)
      // What is typed is the same in every language. Only what is said about it differs.
      if (block.kind === 'cmd' && twin.kind === 'cmd') {
        assert.equal(typed(block.text), typed(twin.text), `${s.id}: command ${n}`)
        assert.equal(!!block.config, !!twin.config, `${s.id}: command ${n}`)
      }
    })
    const tabs = (list: Block[]) => list.flatMap((x) => (x.kind === 'tabs' ? x.tabs.map((t) => t.id) : []))
    assert.deepEqual(tabs(s.blocks), tabs(other.blocks), `${s.id}: the tabs differ`)
  })
  // The steps are numbered; where to read on is not, and comes last.
  for (const locale of LOCALES) {
    const plain = GUIDE_MESSAGES[locale].sections.map((s) => !!s.plain)
    assert.deepEqual(plain, [...plain.slice(0, -1).map(() => false), true], locale)
  }
})

test('every command the guide names is in the command line reference', () => {
  const reference = readFileSync(new URL('../../docs/cli.md', import.meta.url), 'utf8')
  // "### whale service disable、enable" names two commands, "### whale start、stop、restart" three.
  const known = new Set<string>()
  for (const [, words] of reference.matchAll(/^### whale ([^\n]+)$/gm)) {
    const parts = words!.split(' ')
    const last = parts.pop()!
    for (const name of last.split('、')) known.add([...parts, name].join(' '))
  }
  for (const must of ['login', 'service add', 'service address', 'connect', 'update', 'uninstall', 'device rename'])
    assert.ok(known.has(must), `the reference lost "whale ${must}"`)
  const groups = new Set([...known].filter((k) => k.includes(' ')).map((k) => k.split(' ')[0]))

  for (const locale of LOCALES) {
    let seen = 0
    for (const section of GUIDE_MESSAGES[locale].sections) {
      for (const text of texts(section)) {
        for (const [, first, second] of text.matchAll(/\bwhale ([a-z]+)(?: ([a-z]+))?/g)) {
          if (groups.has(first!)) {
            assert.ok(known.has(`${first} ${second}`), `${locale}:${section.id}: whale ${first} ${second} is not a command`)
          } else {
            assert.ok(known.has(first!), `${locale}:${section.id}: whale ${first} is not a command`)
          }
          seen++
        }
      }
    }
    assert.ok(seen >= 40, `${locale}: the guide names only ${seen} commands`)
  }
})

test('the guide covers what a person does with whale, from installing to uninstalling', () => {
  for (const locale of LOCALES) {
    const { sections } = GUIDE_MESSAGES[locale]
    const all = sections.flatMap(texts).join('\n')
    for (const must of [
      '{install}',
      '{login}',
      'brew install birditch/tap/whalebridge',
      'apt-get install whalebridge',
      'dnf install whalebridge',
      'whale service add ssh 2222',
      'whale service add web 3000',
      'whale connect mini/db --listen 127.0.0.1:15432',
      "ProxyCommand='whale connect mini/ssh --stdio'",
      'whale service update web --mode public',
      'whale update --check',
      'brew update && brew upgrade whalebridge',
      'whale uninstall',
    ])
      assert.ok(all.includes(must), `${locale}: the guide no longer says "${must}"`)
    // Every link leads somewhere the page may link to, and no text is left with markup that did not come apart.
    for (const section of sections) {
      for (const b of flat(section.blocks)) {
        if (b.kind !== 'links') continue
        for (const item of b.items) assert.equal(pieces(`[x](${item.href})`)[0]?.kind, 'link', `${locale}: ${item.href}`)
      }
      for (const text of texts(section)) {
        const isCommand = flat(section.blocks).some(
          (b) => (b.kind === 'cmd' && b.text === text) || (b.kind === 'cmds' && b.items.some((i) => i.command === text)),
        )
        if (isCommand) continue
        for (const p of pieces(text)) {
          if (p.kind !== 'text') continue
          assert.ok(!/`|\*\*|\]\(/.test(p.text), `${locale}:${section.id}: markup left in "${p.text}"`)
        }
      }
    }
  }
})
