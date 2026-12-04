// The viz app: serves the built page (viz/dist) and its data.
//
//   GET /api/state              cards + runs (metrics, strategy tables, per-map tables, tuner progress), lab status
//   GET /api/runs/:id/games     a run's per-game lines (league --game-lines)
//   GET /api/showcase           games played here at startup with main's code (every strategy, finals40)
//   GET /api/replay?run=:id&game=:g | ?showcase=1&game=:g     one game again, every tick (bot/cmd/league --trace)
//   GET /api/events             server-sent events: "state" whenever lab data or the showcase changed
//
// Start: node server/index.mjs (HOST/PORT from the lab, default 127.0.0.1:8787). npm start builds first.

import fs from 'node:fs'
import http from 'node:http'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { LabCollector } from './lab.mjs'
import { Sim } from './sim.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const vizDir = path.dirname(here)
const repo = path.dirname(vizDir)
const dist = path.join(vizDir, 'dist')
const dataDir = process.env.VIZ_DATA || path.join(vizDir, '.data')
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a)

const clients = new Set()
let version = 0
function broadcast(event) {
  version++
  for (const res of clients) res.write(`event: ${event}\ndata: ${JSON.stringify({ version })}\n\n`)
}

const lab = new LabCollector({ cacheFile: path.join(dataDir, 'lab-cache.json'), onChange: () => broadcast('state'), log })
const sim = new Sim({ repo, dataDir, log })

const MIME = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png', '.json': 'application/json', '.woff2': 'font/woff2', '.ico': 'image/x-icon' }

function send(res, code, body, type = 'application/json') {
  const data = typeof body === 'string' || Buffer.isBuffer(body) ? body : JSON.stringify(body)
  res.writeHead(code, { 'content-type': type, 'cache-control': 'no-store' })
  res.end(data)
}

function serveStatic(res, pathname) {
  let file = path.join(dist, path.normalize(pathname).replace(/^(\.\.[/\\])+/, ''))
  if (!file.startsWith(dist)) return send(res, 403, 'forbidden', 'text/plain')
  if (!fs.existsSync(file) || fs.statSync(file).isDirectory()) file = path.join(dist, 'index.html')
  if (!fs.existsSync(file)) return send(res, 503, 'viz is not built: npm run build', 'text/plain')
  const ext = path.extname(file)
  res.writeHead(200, { 'content-type': MIME[ext] || 'application/octet-stream', 'cache-control': ext === '.html' ? 'no-store' : 'public, max-age=31536000, immutable' })
  fs.createReadStream(file).pipe(res)
}

async function handle(req, res) {
  const url = new URL(req.url, 'http://x')
  const p = url.pathname
  if (p === '/api/state') {
    return send(res, 200, { ...lab.snapshot(), version, head: await sim.head(), showcase: { ...sim.showcase, games: undefined, gameCount: sim.showcase.games.length } })
  }
  let m
  if ((m = /^\/api\/runs\/(\d+)\/games$/.exec(p))) return send(res, 200, lab.games.get(+m[1]) || [])
  if (p === '/api/showcase') return send(res, 200, sim.showcase)
  if (p === '/api/replay') {
    const g = Number(url.searchParams.get('game'))
    let cmd, commit = ''
    if (url.searchParams.get('showcase')) {
      cmd = sim.showcase.games.find(x => x.g === g)?.replay
    } else {
      const id = Number(url.searchParams.get('run'))
      cmd = (lab.games.get(id) || []).find(x => x.g === g)?.replay
      commit = lab.runs.get(id)?.commit || ''
      if (commit && commit === (await sim.head())) commit = ''
    }
    if (!cmd) return send(res, 404, { error: 'no such game' })
    try {
      return send(res, 200, await sim.replay(cmd, commit))
    } catch (e) {
      return send(res, 500, { error: String(e.message || e) })
    }
  }
  if (p === '/api/events') {
    res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-store', connection: 'keep-alive' })
    res.write(`event: hello\ndata: ${JSON.stringify({ version })}\n\n`)
    clients.add(res)
    const ping = setInterval(() => res.write(': ping\n\n'), 25_000)
    req.on('close', () => { clearInterval(ping); clients.delete(res) })
    return
  }
  if (p.startsWith('/api/')) return send(res, 404, { error: 'not found' })
  return serveStatic(res, p)
}

const host = process.env.HOST || '127.0.0.1'
const port = Number(process.env.PORT || 8787)
http.createServer((req, res) => handle(req, res).catch(e => send(res, 500, { error: String(e.message || e) })))
  .listen(port, host, () => log(`[viz] http://${host}:${port}  (repo ${repo})`))

lab.start()
if (process.env.VIZ_SHOWCASE !== '0') {
  sim.playShowcase().then(s => {
    log(`[viz] showcase ${s.status}: ${s.games.length} games${s.error ? ' — ' + s.error.split('\n')[0] : ''}`)
    broadcast('state')
  })
}
