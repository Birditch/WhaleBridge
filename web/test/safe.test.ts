import assert from 'node:assert/strict'
import { test } from 'node:test'
import { face, masked, profile, ref, safeToken, web } from '../src/lib/safe.ts'

test('only http and https addresses become links', () => {
  assert.equal(web('https://web-1.example.net'), 'https://web-1.example.net')
  assert.equal(web('http://web-1.tunnel.localhost:80'), 'http://web-1.tunnel.localhost:80')
  for (const a of [null, undefined, '', 'ws://h/t/x', 'wss://h/t/x', 'javascript:alert(1)', ' https://h', '//h', 'data:text/html,x', 'x\nhttps://h'])
    assert.equal(web(a), null, String(a))
})

test('a device is named in a command only as one plain shell word', () => {
  const said = (name: string) => ref({ id: 's-1', name: 'db', device: { id: 'd-1', name } })
  for (const name of ['office-mac', '书房', 'a.b_c-2', '9pm']) {
    assert.equal(said(name), name + '/db')
    assert.equal(safeToken(name, 'ssh'), name)
  }
  for (const name of ['书房 NAS', '-rf', '$(id)', '`id`', "a'b", 'a;b', 'a&b', '~', 'a\nb', '<img>', '.hidden', '']) {
    assert.equal(said(name), 's-1', name)
    assert.equal(safeToken(name, 'ssh'), 'ssh', name)
  }
})

test('a masked address keeps everything but the secret', () => {
  assert.equal(masked('wss://hub.example/t/ce0mwmdgkxn3gr6h'), 'wss://hub.example/t/••••••••••••')
})

test('avatars come from GitHub alone', () => {
  const good = 'https://avatars.githubusercontent.com/u/1?v=4'
  assert.equal(face(good), good)
  for (const a of ['', null, undefined, 'http://avatars.githubusercontent.com/u/1', 'https://avatars.githubusercontent.com.evil.example/u/1', 'https://evil.example/https://avatars.githubusercontent.com/', 'data:image/png,x'])
    assert.equal(face(a), null, String(a))
})

test('a profile is a page of GitHub or no link at all', () => {
  assert.equal(profile('https://github.com/alice'), 'https://github.com/alice')
  for (const a of [null, undefined, '', 'javascript:alert(1)', 'http://github.com/alice', 'https://github.com.example.net/alice', 'https://example.net/github.com/'])
    assert.equal(profile(a), null, String(a))
})
