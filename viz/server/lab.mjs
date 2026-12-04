// Collects the team's lab runs over the lab's HTTP API, keeps what the app draws, and tells listeners when it changed.
//
// Credentials: VIZ_LAB_SERVER + VIZ_LAB_TOKEN (on the lab: `lab admin secret`, which every job's environment gets; a
// name of their own so the lab CLI inside other jobs is not affected), else LAB_SERVER + LAB_TOKEN, else the lab CLI's
// ~/.config/lab/config.json (where `lab join` saved them, i.e. your own login when you run it locally).
// Without any, the app still runs (showcase games and replays): it just shows no lab results.

import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { parseLog } from './parse.mjs'

const RECENT_EVERY_MS = 20_000 // recent runs: new results show up within ~20 s
const SWEEP_EVERY_MS = 10 * 60_000 // every card's runs: catches anything the recent list missed
const LOG_TYPES = new Set(['sim', 'league', 'tune', 'train', 'eval'])

export function labCredentials() {
  if (process.env.VIZ_LAB_TOKEN) {
    const server = process.env.VIZ_LAB_SERVER || process.env.LAB_SERVER
    if (server) return { server: server.replace(/\/$/, ''), token: process.env.VIZ_LAB_TOKEN, project: process.env.LAB_PROJECT }
  }
  if (process.env.LAB_SERVER && process.env.LAB_TOKEN) {
    return { server: process.env.LAB_SERVER.replace(/\/$/, ''), token: process.env.LAB_TOKEN, project: process.env.LAB_PROJECT }
  }
  const file = process.env.LAB_CONFIG || path.join(os.homedir(), '.config/lab/config.json')
  try {
    const c = JSON.parse(fs.readFileSync(file, 'utf8'))
    if (c.server && c.token) return { server: c.server.replace(/\/$/, ''), token: c.token, project: c.project }
  } catch { /* none */ }
  return null
}

/** Real-engine arena matches only report metrics; their logs are the bots' chatter, not worth fetching. */
function wantsLog(run) {
  if (!LOG_TYPES.has(run.type)) return false
  return !/arena\/arena\.py/.test(run.cmd || '')
}

function slimRun(run) {
  return {
    id: run.id, card: run.card_id, type: run.type, status: run.status, params: run.params || {}, metrics: run.metrics || {},
    submitter: run.submitter, worker: run.worker, commit: run.commit_sha, branch: run.branch, cmd: run.cmd,
    created: run.created, started: run.started, ended: run.ended, submission: run.submission,
  }
}

export class LabCollector {
  constructor({ cacheFile, onChange, log = console.log }) {
    this.creds = labCredentials()
    this.cacheFile = cacheFile
    this.onChange = onChange
    this.log = log
    this.cards = new Map() // id -> card
    this.runs = new Map() // id -> slim run (+ parsed: tables, tune, gameCount)
    this.games = new Map() // run id -> LAB_GAME lines
    this.logState = new Map() // run id -> { offset, text } for runs still going
    this.status = { connected: false, lastPoll: null, error: null, server: this.creds?.server ?? null }
    this.load()
  }

  load() {
    try {
      const c = JSON.parse(fs.readFileSync(this.cacheFile, 'utf8'))
      for (const card of c.cards || []) this.cards.set(card.id, card)
      for (const run of c.runs || []) this.runs.set(run.id, run)
      for (const [id, games] of Object.entries(c.games || {})) this.games.set(+id, games)
      this.log(`[lab] cache: ${this.cards.size} cards, ${this.runs.size} runs`)
    } catch { /* first start */ }
  }

  save() {
    const data = { cards: [...this.cards.values()], runs: [...this.runs.values()], games: Object.fromEntries(this.games) }
    fs.mkdirSync(path.dirname(this.cacheFile), { recursive: true })
    const tmp = this.cacheFile + '.tmp'
    fs.writeFileSync(tmp, JSON.stringify(data))
    fs.renameSync(tmp, this.cacheFile)
  }

  async api(p) {
    const res = await fetch(`${this.creds.server}/api/${p}`, {
      headers: { authorization: `Bearer ${this.creds.token}` },
      signal: AbortSignal.timeout(20_000),
    })
    if (!res.ok) throw new Error(`lab ${p}: HTTP ${res.status}`)
    return res.json()
  }

  start() {
    if (!this.creds) {
      this.status.error = 'no lab credentials (VIZ_LAB_SERVER + VIZ_LAB_TOKEN, or ~/.config/lab/config.json)'
      this.log(`[lab] ${this.status.error}: lab results off`)
      return
    }
    const loop = async (fn, every) => {
      for (;;) {
        try {
          await fn()
          this.status.connected = true
          this.status.error = null
        } catch (e) {
          this.status.connected = false
          this.status.error = String(e.message || e)
          this.log(`[lab] ${this.status.error}`)
        }
        this.status.lastPoll = Date.now()
        await new Promise(r => setTimeout(r, every))
      }
    }
    loop(() => this.sweep(), SWEEP_EVERY_MS)
    setTimeout(() => loop(() => this.recent(), RECENT_EVERY_MS), 5_000)
  }

  async sweep() {
    const cards = await this.api('cards')
    let changed = false
    for (const c of cards) {
      const slim = { id: c.id, title: c.title, status: c.status, proposer: c.proposer, taker: c.taker, merge: c.merge, updated: c.updated, branch: c.branch }
      const old = this.cards.get(c.id)
      if (!old || old.updated !== c.updated || old.status !== c.status) changed = true
      this.cards.set(c.id, slim)
    }
    for (const c of cards) {
      const runs = await this.api(`runs?card=${c.id}`)
      if (await this.ingest(runs)) changed = true
    }
    if (changed) this.changed()
  }

  async recent() {
    const runs = await this.api('runs?limit=150')
    const unknownCard = runs.some(r => r.card_id && !this.cards.has(r.card_id))
    if (unknownCard) return this.sweep()
    if (await this.ingest(runs)) this.changed()
  }

  /** Adds or updates runs; fetches logs of finished runs once, and of running ones on every poll (tuner progress). */
  async ingest(runs) {
    let changed = false
    for (const run of runs) {
      if (run.type === 'check' || run.type === 'merge' || run.type === 'preview') continue
      const old = this.runs.get(run.id)
      const done = run.ended != null
      if (old && old.status === run.status && old.ended === run.ended && done && old.parsedAt) continue
      const slim = slimRun(run)
      if (wantsLog(run) && (run.started != null)) {
        try {
          const parsed = await this.fetchLog(run.id, done)
          slim.tables = parsed.tables
          slim.tune = parsed.tune
          slim.command = parsed.command
          slim.gameCount = parsed.games.length
          if (parsed.games.length) this.games.set(run.id, parsed.games)
          if (done) slim.parsedAt = Date.now()
        } catch (e) {
          this.log(`[lab] log of run ${run.id}: ${e.message || e}`)
        }
      } else if (done) {
        slim.parsedAt = Date.now()
      }
      this.runs.set(run.id, slim)
      changed = true
    }
    return changed
  }

  async fetchLog(id, done) {
    const st = this.logState.get(id) || { offset: 0, text: '' }
    for (let i = 0; i < 200; i++) {
      const r = await this.api(`runs/${id}/log?offset=${st.offset}`)
      st.text += r.text || ''
      const next = r.offset ?? st.offset + (r.text || '').length
      const progressed = next !== st.offset
      st.offset = next
      if (r.done || !progressed || !(r.text || '').length) break
    }
    if (done) this.logState.delete(id)
    else this.logState.set(id, st)
    return parseLog(st.text)
  }

  changed() {
    try { this.save() } catch (e) { this.log(`[lab] cache: ${e.message}`) }
    this.onChange?.()
  }

  /** What the page loads: every card and run, without the per-game lines. */
  snapshot() {
    return {
      status: this.status,
      cards: [...this.cards.values()].sort((a, b) => b.id - a.id),
      runs: [...this.runs.values()].sort((a, b) => b.id - a.id),
    }
  }
}
