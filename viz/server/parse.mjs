// Parses what our tools print into data the app draws. Pure functions: tests in viz/server/parse.test.mjs.
//
// Sources (all plain text in a lab run's log):
//   bot/cmd/league   strategy table, "settings:" line, per-suite-map table, LAB_GAME lines (--game-lines)
//   bot/cmd/tune     "gen N base|top obj … (Ns)" lines, BEST_SO_FAR / TUNED_PARAMS json, held-out lines, rooms table
//   any run          LAB_METRIC lines (the lab also returns them as run.metrics)

const NUM = String.raw`(-?[\d.]+(?:e[+-]?\d+)?|NaN|\+Inf|-Inf)`

const STRAT_HEAD = /^strategy\s+n\s+score\s+±95%\s+rank\s+win%\s+dnq%\s+stores\s+auction\s+rating\s+vs best\s*$/
const STRAT_ROW = new RegExp(String.raw`^(\S+)\s+(\d+)` + String.raw`\s+${NUM}`.repeat(9) + String.raw`\s*$`)
const MAP_HEAD = /^map\s+n\s+us\s+field\s+vsbest\s+rank\s+win%\s+dnq%\s+stores\s+rating\s+auction\s*$/
const MAP_ROW = new RegExp(String.raw`^(\S+)\s+(\d+)` + String.raw`\s+${NUM}`.repeat(9) + String.raw`\s*$`)
const SETTINGS = /^settings: (\d+) ticks x (\d+) ms, auction (\S+) (\d+) s rounds, game length told: (true|false), map visible: (true|false)/
const GAMES = /^(\d+) games in ([\d.]+)s on (\d+) workers/
const GEN = /^gen\s+(\d+)\s+(base|top)\s+obj (\S+)\s+ratio (\S+)\s+cvar10 (\S+)\s+dnq (\S+)\s+win (\S+)\s+rank (\S+)\s+score (\S+)(?:\s+best (\S+))?\s+\((\d+)s\)/
const HELD = /^(?:held-out)?\s+(base|best|mean|eval)\s+obj (\S+)\s+ratio (\S+)\s+cvar10 (\S+)\s+dnq (\S+)\s+win (\S+)\s+rank (\S+)\s+score (\S+)/
const ROOM = /^(\S+\/\S+)\s+([\d.]+)%\s+(\d+)\s+(\d+)\s+(.+?) · (\S+) preset=(\S*) ticks=\[([^\]]*)\]/

const num = s => (s === 'NaN' ? null : s === '+Inf' ? Infinity : s === '-Inf' ? -Infinity : Number(s))

/** Parses one run's log. Returns only what was found; every field may be missing. */
export function parseLog(text) {
  const out = { tables: [], games: [], tune: null, metrics: {}, command: null }
  let pendingSettings = null
  let pendingGames = null
  let mode = null // 'strat' | 'map'
  let table = null
  const tune = { gens: [], best: [], heldout: {}, rooms: [], tuned: null, space: null }

  for (const raw of text.split('\n')) {
    const line = raw.replace(/\r$/, '')
    if (line.startsWith('LAB_GAME ')) {
      try { out.games.push(JSON.parse(line.slice(9))) } catch { /* a cut line */ }
      continue
    }
    if (line.startsWith('LAB_METRIC ')) {
      const [k, v] = line.slice(11).split('=')
      if (k && v !== undefined) out.metrics[k.trim()] = num(v.trim())
      continue
    }
    if (line.startsWith('[gorun] ') && !out.command) { out.command = line.slice(8); continue }
    let m
    if ((m = GAMES.exec(line))) { pendingGames = { games: +m[1], seconds: +m[2], workers: +m[3] }; continue }
    if ((m = SETTINGS.exec(line))) {
      pendingSettings = { ticks: +m[1], tickMs: +m[2], auction: m[3], roundS: +m[4], ticksTold: m[5] === 'true', mapVisible: m[6] === 'true' }
      continue
    }
    if (STRAT_HEAD.test(line)) {
      table = { settings: pendingSettings, run: pendingGames, rows: [], perMap: [] }
      out.tables.push(table)
      pendingSettings = null
      pendingGames = null
      mode = 'strat'
      continue
    }
    if (MAP_HEAD.test(line)) { mode = table ? 'map' : null; continue }
    if (mode === 'strat' && (m = STRAT_ROW.exec(line))) {
      const v = m.slice(3).map(num)
      table.rows.push({ strategy: m[1], n: +m[2], score: v[0], ci: v[1], rank: v[2], win: v[3] / 100, dnq: v[4] / 100,
        stores: v[5], auction: v[6], rating: v[7], vsBest: v[8] })
      continue
    }
    if (mode === 'map' && (m = MAP_ROW.exec(line))) {
      const v = m.slice(3).map(num)
      table.perMap.push({ map: m[1], n: +m[2], us: v[0], field: v[1], vsBest: v[2], rank: v[3], win: v[4] / 100, dnq: v[5] / 100,
        stores: v[6], rating: v[7], auction: v[8] })
      continue
    }
    if (mode === 'strat' && line.trim() === '') { mode = null; continue }

    // tune
    if ((m = GEN.exec(line))) {
      tune.gens.push({ gen: +m[1], kind: m[2], obj: num(m[3]), ratio: num(m[4]), cvar10: num(m[5]), dnq: num(m[6]), win: num(m[7]),
        rank: num(m[8]), score: num(m[9]), best: m[10] !== undefined ? num(m[10]) : null, seconds: +m[11] })
      continue
    }
    if (line.startsWith('BEST_SO_FAR ')) {
      try { tune.best.push({ gen: tune.gens.length ? tune.gens[tune.gens.length - 1].gen : 0, params: JSON.parse(line.slice(12)) }) } catch { /* cut */ }
      continue
    }
    if (line.startsWith('TUNED_PARAMS ')) {
      try { tune.tuned = JSON.parse(line.slice(13)) } catch { /* cut */ }
      continue
    }
    if ((m = HELD.exec(line)) && (line.startsWith('held-out') || line.startsWith('   '))) {
      tune.heldout[m[1]] = { obj: num(m[2]), ratio: num(m[3]), cvar10: num(m[4]), dnq: num(m[5]), win: num(m[6]), rank: num(m[7]), score: num(m[8]) }
      continue
    }
    if ((m = ROOM.exec(line))) {
      tune.rooms.push({ name: m[1], share: +m[2] / 100, train: +m[3], held: +m[4], lineup: m[5], maps: m[6], preset: m[7], ticks: m[8] })
      continue
    }
    if (line.startsWith('space: ')) { tune.space = line.slice(7); continue }
  }
  out.tables = out.tables.filter(t => t.rows.length > 0)
  if (tune.gens.length || tune.best.length || tune.tuned) out.tune = tune
  return out
}

/** A short human label for a run's setting, from its params ("lineup=mixed15 · finals40 · T500 · hide_ticks"). */
export function contextLabel(params = {}, table = null) {
  const p = { ...params }
  delete p.seed
  const parts = []
  for (const k of ['lineup', 'suite', 'ticks', 'setting', 'preset', 'rooms', 'opponents', 'strategy']) {
    if (p[k] === undefined) continue
    parts.push(k === 'ticks' ? `T${p[k]}` : k === 'lineup' && p[k].length > 40 ? shortLineup(p[k]) : String(p[k]))
    delete p[k]
  }
  for (const [k, v] of Object.entries(p)) parts.push(`${k}=${v}`)
  if (!parts.length && table?.settings) parts.push(`T${table.settings.ticks}`)
  return parts.join(' · ')
}

export function shortLineup(l) {
  const items = String(l).split(/[+,]/).filter(Boolean)
  if (items.length <= 3) return l
  return `${items[0]} + ${items.length - 1} others`
}

/**
 * One table from several (the showcase rooms): per strategy, the rows of every table it appears in, weighted by its
 * houses (n). Means stay means; the ±95% of independent means combines as sqrt(sum (w_i ci_i)^2), w_i = n_i / sum n.
 * Per-map rows merge the same way by map name. A strategy in only one room keeps that room's numbers: compare it
 * with the anchors there, not across rooms (different fields).
 */
export function mergeTables(tables) {
  const ts = (tables || []).filter(Boolean)
  if (ts.length <= 1) return ts[0] ?? null
  const merge = (groups, keyOf, fields, extra) => {
    const out = new Map()
    for (const rows of groups) for (const r of rows) {
      const k = keyOf(r)
      if (!out.has(k)) out.set(k, [])
      out.get(k).push(r)
    }
    return [...out.entries()].map(([k, rs]) => {
      const n = rs.reduce((s, r) => s + r.n, 0)
      const row = { ...rs[0], n }
      for (const f of fields) {
        let w = 0, s = 0
        for (const r of rs) if (Number.isFinite(r[f])) { s += r[f] * r.n; w += r.n }
        row[f] = w > 0 ? s / w : NaN
      }
      if (extra) extra(row, rs, n)
      return row
    })
  }
  const rows = merge(ts.map(t => t.rows), r => r.strategy, ['score', 'rank', 'win', 'dnq', 'stores', 'auction', 'rating', 'vsBest'],
    (row, rs, n) => {
      const v = rs.reduce((s, r) => s + (Number.isFinite(r.ci) ? (r.n / n * r.ci) ** 2 : 0), 0)
      row.ci = Math.sqrt(v)
    })
  const perMap = merge(ts.map(t => t.perMap || []), r => r.map, ['us', 'field', 'vsBest', 'rank', 'win', 'dnq', 'stores', 'rating', 'auction'])
  const runs = ts.map(t => t.run).filter(Boolean)
  const run = runs.length ? { games: runs.reduce((s, r) => s + r.games, 0), seconds: runs.reduce((s, r) => s + r.seconds, 0), workers: runs[0].workers } : null
  return { settings: ts[0].settings, run, rows, perMap }
}
