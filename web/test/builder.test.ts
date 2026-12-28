import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildServiceCommand, cleanServiceName, cleanTarget, needsAllowLan } from '../src/lib/builder.ts'

test('cleanServiceName normalizes arbitrary strings to valid identifiers', () => {
  assert.equal(cleanServiceName('  My Web App! ', 'web'), 'my-web-app')
  assert.equal(cleanServiceName('123bad', 'ssh'), 'ssh')
  assert.equal(cleanServiceName('', 'api'), 'api')
})

test('needsAllowLan distinguishes loopback from LAN hosts', () => {
  assert.equal(needsAllowLan('3000'), false)
  assert.equal(needsAllowLan('127.0.0.1:8080'), false)
  assert.equal(needsAllowLan('localhost:5432'), false)
  assert.equal(needsAllowLan('[::1]:3000'), false)
  assert.equal(needsAllowLan('192.168.1.20:5000'), true)
  assert.equal(needsAllowLan('nas.local:5000'), true)
})

test('cleanTarget rejects whitespace or shell metacharacters', () => {
  assert.equal(cleanTarget(' 192.168.1.10:8080 ', '3000'), '192.168.1.10:8080')
  assert.equal(cleanTarget('3000; rm -rf /', '3000'), '3000')
})

test('buildServiceCommand constructs clean host and client commands', () => {
  const ssh = buildServiceCommand({ presetId: 'ssh', deviceName: 'office-mac' })
  assert.equal(ssh.host, 'whale service add ssh')
  assert.equal(ssh.client, "ssh -o ProxyCommand='whale connect office-mac/ssh --stdio' user@office-mac")
  assert.equal(ssh.needsLan, false)

  const nas = buildServiceCommand({ presetId: 'nas', target: '192.168.1.20:5000', mode: 'login' })
  assert.equal(nas.host, 'whale service add nas 192.168.1.20:5000 --allow-lan')
  assert.equal(nas.needsLan, true)
  assert.equal(nas.usesBrowser, true)

  const webNoDomain = buildServiceCommand({ presetId: 'web', target: '3000', mode: 'public', webAvailable: false })
  assert.equal(webNoDomain.mode, 'private')
  assert.equal(webNoDomain.host, 'whale service add web 3000 --mode private')
  assert.equal(webNoDomain.usesBrowser, false)

  const orca = buildServiceCommand({ presetId: 'orca', mode: 'link' })
  assert.equal(orca.host, 'whale service add orca')
  assert.equal(orca.client, 'whale pair')
})
