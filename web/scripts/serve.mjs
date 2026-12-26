// The exported pages under the policy the hub sends, in front of a hub on
// this computer:
//
//   WHALE_DEV_HUB=http://127.0.0.1:PORT npm run preview
//
// For looking at a build before the hub embeds it. It is no server to put
// anywhere else: it listens on this computer only and reads files each time.
import { createHash } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import http from 'node:http'
import { dirname, extname, join, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const out = join(dirname(fileURLToPath(import.meta.url)), '..', 'out')
const hub = process.env.WHALE_DEV_HUB ? new URL(process.env.WHALE_DEV_HUB) : null
const port = Number(process.env.PORT || 3000)
const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.txt': 'text/plain; charset=utf-8' }
const HUB = /^\/(?:(?:api|auth|dl)\/|(?:install\.sh|setup\.md|healthz)$)/

const headers = (type, html) => ({
  'Content-Type': type,
  'X-Content-Type-Options': 'nosniff',
  'X-Frame-Options': 'DENY',
  'Referrer-Policy': 'no-referrer',
  'Cross-Origin-Opener-Policy': 'same-origin',
  'Cross-Origin-Resource-Policy': 'same-origin',
  'Cache-Control': 'no-store',
  ...(html && { 'Content-Security-Policy': policy(html) }),
})

function policy(html) {
  const inline = [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g)]
    .filter(([, attributes]) => !/\ssrc=/.test(attributes))
    .map(([, , text]) => `'sha256-${createHash('sha256').update(text).digest('base64')}'`)
  return [
    "default-src 'none'",
    ["script-src 'self'", ...new Set(inline)].join(' '),
    "style-src 'self'",
    "img-src 'self' data: https://avatars.githubusercontent.com",
    "connect-src 'self'",
    "font-src 'self'",
    "base-uri 'none'",
    "frame-ancestors 'none'",
    "form-action 'self'",
  ].join('; ')
}

async function page(path, res) {
  const name = path === '/' ? 'index.html' : extname(path) ? path : path + '.html'
  let status = 200
  const root = resolve(out)
  let file = resolve(root, name.replace(/^[/\\]+/, ''))
  let body = file.startsWith(root + sep) ? await readFile(file).catch(() => null) : null
  if (!body) {
    status = 404
    file = join(root, '404.html')
    body = await readFile(file)
  }
  const type = TYPES[extname(file)] ?? 'application/octet-stream'
  res.writeHead(status, headers(type, extname(file) === '.html' ? body.toString() : null)).end(body)
}

function pass(req, res) {
  const to = { ...req.headers, host: hub.host }
  // The hub refuses changes that another origin asks for, and to it this server is one.
  if (to.origin === `http://127.0.0.1:${port}`) to.origin = hub.origin
  const up = http.request({ hostname: hub.hostname, port: hub.port, path: req.url, method: req.method, headers: to }, (r) => {
    res.writeHead(r.statusCode, r.headers)
    r.pipe(res)
  })
  up.on('error', () => res.writeHead(502, headers(TYPES['.txt'])).end('the hub does not answer'))
  req.pipe(up)
}

http
  .createServer((req, res) => {
    let path
    try {
      path = decodeURIComponent(new URL(req.url, 'http://x').pathname)
    } catch {
      res.writeHead(400, headers(TYPES['.txt'])).end('bad request')
      return
    }
    if (hub && HUB.test(path)) pass(req, res)
    else page(path, res).catch(() => res.writeHead(500).end())
  })
  .listen(port, '127.0.0.1', () => console.log(`http://127.0.0.1:${port}`))
