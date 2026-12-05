// A "context" is one strategy table: one run (or the showcase) under one setting. Everything comparative is drawn
// per context, because scores of different maps, lengths or lineups are not comparable.

import type { Card, LabState, Run, Table } from './types'

export interface Context {
  key: string // "<run id>:<table index>", "showcase:<room index>" or "showcase:all"
  run: Run | null
  card: Card | null
  table: Table
  label: string // the setting, short
  title: string // card + setting
  when: number
  games: number
}

const ORDER = ['lineup', 'suite', 'ticks', 'setting', 'preset', 'rooms', 'opponents', 'strategy', 'us']

export function shortLineup(l: string) {
  const items = l.split(/[+,]/).filter(Boolean)
  if (items.length <= 3) return l
  return `${items[0]} +${items.length - 1}`
}

export function paramsLabel(params: Record<string, string>, table?: Table | null) {
  const p = { ...params }
  delete p.seed
  const parts: string[] = []
  for (const k of ORDER) {
    if (p[k] === undefined) continue
    const v = p[k]
    parts.push(k === 'ticks' ? `T${v}` : k === 'lineup' ? shortLineup(v) : k === 'us' ? `us=${v}` : v)
    delete p[k]
  }
  for (const [k, v] of Object.entries(p)) parts.push(`${k}=${v}`)
  const s = table?.settings
  if (s && !params.ticks) parts.push(`T${s.ticks}`)
  if (s && !s.ticksTold && !/hide/.test(parts.join(' '))) parts.push('length hidden')
  return parts.join(' · ') || 'default'
}

export function buildContexts(state: LabState): Context[] {
  const cards = new Map(state.cards.map(c => [c.id, c]))
  const out: Context[] = []
  for (const run of state.runs) {
    if (!run.tables?.length) continue
    run.tables.forEach((table, i) => {
      const card = cards.get(run.card) ?? null
      const label = paramsLabel(run.params, table) + (run.tables!.length > 1 ? ` · table ${i + 1}` : '')
      out.push({
        key: `${run.id}:${i}`, run, card, table, label,
        title: `#${run.card} ${card?.title ?? ''}`.trim(),
        when: run.ended ?? run.started ?? run.created,
        games: table.run?.games ?? run.metrics?.games ?? 0,
      })
    })
  }
  const sc = state.showcase
  if (sc?.tables?.length) {
    // one context per room: the rooms share the anchors (spice and the vanilla bots) but not the rest of the field,
    // so their tables are not merged
    const n = sc.tables.length
    out.unshift(...sc.tables.map((table, i) => ({
      key: `showcase:${i}`, run: null, card: null, table,
      label: n > 1 ? `showcase room ${sc.rooms?.[i]?.room ?? i + 1}/${n}` : sc.label || 'showcase',
      title: `Showcase${n > 1 ? ` room ${i + 1} of ${n}` : ''} (played by this app with main’s code)`,
      when: sc.ended ?? 0, games: table.run?.games ?? Math.round((sc.gameCount ?? 0) / n),
    })))
    // first, so the leaderboard opens on it: every strategy in one table (rows merged across rooms by houses)
    if (n > 1 && sc.combined) {
      out.unshift({
        key: 'showcase:all', run: null, card: null, table: sc.combined,
        label: `showcase · all ${sc.combined.rows.length} strategies (${n} rooms)`,
        title: `Showcase, all rooms combined: spice and the vanilla bots play in every room, the others in one or two, so compare those with the anchors of their own room (room tables)`,
        when: sc.ended ?? 0, games: sc.combined.run?.games ?? sc.gameCount ?? 0,
      })
    }
  }
  return out
}

/** Game sources for the wall / ghosts / replays: the showcase and every run that printed LAB_GAME lines. */
export interface GameSource { key: string; label: string; count: number }
export function gameSources(state: LabState): GameSource[] {
  const cards = new Map(state.cards.map(c => [c.id, c]))
  const out: GameSource[] = []
  if ((state.showcase?.gameCount ?? 0) > 0) out.push({ key: 'showcase', label: state.showcase.label, count: state.showcase.gameCount! })
  for (const r of state.runs) {
    if (!r.gameCount) continue
    out.push({ key: String(r.id), label: `run ${r.id} · #${r.card} ${cards.get(r.card)?.title.slice(0, 40) ?? ''} · ${paramsLabel(r.params, r.tables?.[0])}`, count: r.gameCount })
  }
  return out
}
