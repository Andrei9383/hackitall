// Runs our fast simulator (bot/cmd/league) for the app: the showcase games and the replay of any one game.
//
// A replay is exact only with the code that played the game: the run's commit is checked out in a git worktree and
// its league is built there (cached per commit). When that fails (commit unknown here, or too old to have --trace),
// the current code replays it and the answer says so.

import { execFile } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { promisify } from 'node:util'
import { mergeTables, parseLog } from './parse.mjs'

const run = promisify(execFile)

/** Strategies in every showcase room, as the reference everyone else is compared with; the first is "us". */
export const SHOWCASE_ANCHORS = ['spice', 'vanilla-gemini-v3', 'vanilla-gemini-v2', 'vanilla-gemini', 'vanilla-opus-v3',
  'vanilla-opus-v2', 'vanilla-opus']

/**
 * Splits every registered strategy into showcase rooms of `size` houses (a finals map has 40 stores and 2 per house, so
 * ~20 houses fit; more would DNQ by construction). The anchors present sit in every room, one seat each; the others are
 * dealt in sorted order, as evenly as possible, and a room's free seats are filled with the next others in the cycle, so
 * every strategy plays at least once. Returns lineups ("a:1+b:1…") with "us" first.
 */
export function showcaseRooms(names, { size = 20, anchors = SHOWCASE_ANCHORS } = {}) {
  const all = [...new Set(names.map(n => n.trim()).filter(Boolean))]
  const anchorsIn = anchors.filter(a => all.includes(a))
  const rest = all.filter(n => !anchorsIn.includes(n)).sort()
  const per = size - anchorsIn.length
  if (rest.length <= per || per <= 0) return [[...anchorsIn, ...rest].map(n => `${n}:1`).join('+')]
  const count = Math.ceil(rest.length / per)
  const rooms = []
  let start = 0
  for (let r = 0; r < count; r++) {
    const own = Math.floor(rest.length / count) + (r < rest.length % count ? 1 : 0)
    const seats = []
    for (let k = 0; k < per; k++) seats.push(rest[(start + k) % rest.length])
    start += own
    rooms.push([...anchorsIn, ...seats].map(n => `${n}:1`).join('+'))
  }
  return rooms
}

export class Sim {
  constructor({ repo, dataDir, log = console.log }) {
    this.repo = repo
    this.dataDir = dataDir
    this.log = log
    this.builds = new Map() // commit ('' = this checkout) -> Promise<{ bin, cwd }>
    this.replays = new Map() // key -> Promise<result>
    this.showcase = { status: 'idle', games: [], tables: [], label: '', error: null, started: null }
    this.headCommit = null
  }

  async head() {
    if (this.headCommit) return this.headCommit
    try {
      this.headCommit = (await run('git', ['rev-parse', 'HEAD'], { cwd: this.repo })).stdout.trim()
    } catch { this.headCommit = process.env.LAB_COMMIT || 'unknown' }
    return this.headCommit
  }

  /** go build <module>/cmd/league with the arena toolchain (downloads Go once if the machine has none). */
  async buildAt(moduleDir, out) {
    fs.mkdirSync(path.dirname(out), { recursive: true })
    const py = `import sys; sys.path.insert(0, ${JSON.stringify(path.join(this.repo, 'arena'))}); import toolchain; from pathlib import Path; ` +
      `print(toolchain.build_go(Path(${JSON.stringify(moduleDir)}), './cmd/league', Path(${JSON.stringify(out)})))`
    const { stdout } = await run('python3', ['-c', py], { timeout: 15 * 60_000, maxBuffer: 1 << 24 })
    return stdout.trim().split('\n').pop()
  }

  binary(commit = '') {
    if (!this.builds.has(commit)) {
      const p = (async () => {
        if (!commit) {
          const cwd = path.join(this.repo, 'bot')
          return { bin: await this.buildAt(cwd, path.join(this.dataDir, 'bin', 'head', 'league')), cwd }
        }
        const wt = path.join(this.dataDir, 'src', commit)
        if (!fs.existsSync(path.join(wt, 'bot'))) {
          try {
            await run('git', ['cat-file', '-e', `${commit}^{commit}`], { cwd: this.repo })
          } catch {
            await run('git', ['fetch', '--quiet', 'origin', commit], { cwd: this.repo, timeout: 120_000 })
          }
          fs.rmSync(wt, { recursive: true, force: true })
          await run('git', ['worktree', 'add', '--detach', '--force', wt, commit], { cwd: this.repo, timeout: 120_000 })
        }
        const cwd = path.join(wt, 'bot')
        return { bin: await this.buildAt(cwd, path.join(this.dataDir, 'bin', commit, 'league')), cwd }
      })()
      p.catch(() => this.builds.delete(commit))
      this.builds.set(commit, p)
    }
    return this.builds.get(commit)
  }

  /**
   * Plays the showcase: every registered strategy on the finals maps, the way the finals are announced, with main's
   * code. The strategies come from the binary itself (league --list-strategies), so a new one shows up by itself; they
   * are split into rooms of 20 houses (showcaseRooms). VIZ_SHOWCASE_LINEUP forces one room with that lineup.
   */
  async playShowcase({ games = Number(process.env.VIZ_SHOWCASE_GAMES || 48), workers = Number(process.env.VIZ_WORKERS || 2) } = {}) {
    const ticks = process.env.VIZ_SHOWCASE_TICKS || '500'
    this.showcase = { ...this.showcase, status: 'running', label: `showcase · finals40 · T${ticks} · ${games} games (main's code)`, started: Date.now(), error: null }
    try {
      const { bin, cwd } = await this.binary('')
      let rooms = process.env.VIZ_SHOWCASE_LINEUP ? [process.env.VIZ_SHOWCASE_LINEUP] : null
      if (!rooms) {
        const { stdout } = await run(bin, ['--list-strategies'], { cwd, timeout: 60_000 })
        rooms = showcaseRooms(stdout.split('\n'))
      }
      const strategies = new Set(rooms.flatMap(l => l.split(/[+,]/).map(e => e.replace(/:\d+$/, ''))))
      const perRoom = Math.max(1, Math.ceil(games / rooms.length))
      const label = `showcase · finals40 · T${ticks} · ${perRoom * rooms.length} games · ${strategies.size} strategies` +
        (rooms.length > 1 ? ` in ${rooms.length} rooms of 20` : '') + " (main's code)"
      this.showcase = { ...this.showcase, label }
      const allGames = [], tables = [], roomInfo = []
      for (const [r, lineup] of rooms.entries()) {
        const args = ['--lineup', lineup, '--suite', 'finals40', '--preset', 'finals', '--ticks', ticks, '--games', String(perRoom),
          '--workers', String(workers), '--game-lines', String(perRoom), '--curve-points', '40', '--seed', '1000']
        const { stdout } = await run(bin, args, { cwd, timeout: 20 * 60_000, maxBuffer: 1 << 28 })
        const parsed = parseLog(stdout)
        // game ids must be unique across rooms (the wall and replays look games up by g); each keeps its own replay command
        for (const g of parsed.games) allGames.push({ ...g, g: g.g + r * perRoom, room: r + 1 })
        if (parsed.tables[0]) {
          tables.push(parsed.tables[0])
          roomInfo.push({ room: r + 1, lineup })
        }
      }
      // the combined table (every strategy, all rooms) next to the room tables; null with a single room
      const combined = tables.length > 1 ? mergeTables(tables) : null
      this.showcase = { ...this.showcase, status: 'done', games: allGames, tables, combined, rooms: roomInfo, commit: await this.head(), ended: Date.now() }
    } catch (e) {
      this.showcase = { ...this.showcase, status: 'failed', error: String(e.stderr || e.message || e).slice(0, 2000) }
    }
    return this.showcase
  }

  /**
   * Plays one game again with every tick recorded. `replay` is the game's own command ("league --lineup=… --only 7"),
   * `commit` the code that played it ('' = this checkout).
   */
  replay(replayCmd, commit = '') {
    const key = `${commit}|${replayCmd}`
    if (!this.replays.has(key)) {
      const p = (async () => {
        const argv = splitArgs(replayCmd)
        if (argv[0] !== 'league' || !argv.some(a => a === '--only' || a.startsWith('--only='))) throw new Error('not a league replay command')
        let b, exact = true, note = null
        try {
          b = await this.binary(commit)
        } catch (e) {
          if (!commit) throw e
          b = await this.binary('')
          exact = false
          note = `could not build the run's commit ${commit.slice(0, 10)} (${String(e.message || e).split('\n')[0]}): replayed with this app's code`
        }
        const out = path.join(this.dataDir, 'replays', `${Date.now()}-${Math.random().toString(36).slice(2)}.json`)
        fs.mkdirSync(path.dirname(out), { recursive: true })
        const play = ({ bin, cwd }) =>
          run(bin, [...argv.slice(1), '--trace', '--workers', '1', '--out', out], { cwd, timeout: 5 * 60_000, maxBuffer: 1 << 26 })
        try {
          await play(b)
        } catch (e) {
          if (!commit || !/flag provided but not defined: -trace/.test(String(e.stderr))) throw new Error(String(e.stderr || e.message).slice(0, 1000))
          // A commit from before --trace existed: the current code is the only way to see it.
          exact = false
          note = `the run's commit ${commit.slice(0, 10)} predates replays: replayed with this app's code`
          await play(await this.binary(''))
        }
        const game = JSON.parse(fs.readFileSync(out, 'utf8').split('\n')[0])
        fs.rmSync(out, { force: true })
        return { exact, note, game: compactReplay(game) }
      })()
      p.catch(() => this.replays.delete(key))
      this.replays.set(key, p)
      if (this.replays.size > 64) this.replays.delete(this.replays.keys().next().value)
    }
    return this.replays.get(key)
  }
}

/** The fields the replay page draws, in arrays (a 500-tick game of 20 houses and 40 stores is ~1 MB as is). */
function compactReplay(g) {
  const m = g.mapDef || { stores: [], zones: [], suppliers: [] }
  return {
    game: g.game, seed: g.seed, map: g.map, replay: g.replay, config: g.config, ticks: g.ticks,
    wholesale: g.wholesale, minPrice: g.minPrice, reservation: g.reservation,
    stores: m.stores.map(s => ({ name: s.name, shelf: s.shelfCapacity })),
    zones: m.zones.map(z => ({ name: z.name, population: z.population, stores: z.stores })),
    suppliers: m.suppliers,
    houses: g.houses.map(h => ({
      name: h.name, strategy: h.strategy, score: h.score, rank: h.rank, dnq: !!h.class, balance: h.balance, revenue: h.revenue,
      stockValue: h.stockValue, refundValue: h.refundValue, stores: h.stores, telemetry: h.telemetry,
      storeResults: h.storeResults || [],
    })),
    rounds: g.rounds || [],
    trace: {
      tick: g.trace.map(t => t.tick),
      balance: g.trace.map(t => t.balance),
      score: g.trace.map(t => t.score),
      rating: g.trace.map(t => t.rating.map(r => Math.round(r * 1000) / 1000)),
      stock: g.trace.map(t => t.stock),
    },
  }
}

/** Splits a shell-quoted command line (single quotes as replayArgs writes them). */
export function splitArgs(s) {
  const out = []
  let cur = '', q = false, any = false
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (q) {
      if (c === "'") q = false
      else cur += c
    } else if (c === "'") { q = true; any = true }
    else if (c === '\\' && s[i + 1] === "'") { cur += "'"; i++ }
    else if (/\s/.test(c)) { if (cur || any) out.push(cur); cur = ''; any = false }
    else cur += c
  }
  if (cur || any) out.push(cur)
  return out
}
