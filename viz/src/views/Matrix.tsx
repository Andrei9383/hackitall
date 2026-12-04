import { useMemo, useState } from 'react'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { isUs, sequential, strategyColor } from '@/lib/colors'
import type { Context } from '@/lib/contexts'
import type { StratRow } from '@/lib/types'
import { fmtCompact, fmtNum, fmtPct } from '@/lib/format'
import { Empty, Panel, Swatch } from './common'

type Metric = 'place' | 'vsBest' | 'win' | 'dnq'
const METRICS: { key: Metric; label: string; help: string }[] = [
  { key: 'place', label: 'place', help: 'place of the strategy in that result (1 = best mean score)' },
  { key: 'vsBest', label: 'vs best', help: 'score / best other house in the same game' },
  { key: 'win', label: 'win %', help: 'share of games won' },
  { key: 'dnq', label: 'DNQ %', help: 'share of games with no store' },
]

/** Strategies × results: where each strategy wins and where it breaks. */
export function Matrix({ contexts, onOpen }: { contexts: Context[]; onOpen: (key: string) => void }) {
  const cards = useMemo(() => {
    const m = new Map<string, number>()
    for (const c of contexts) m.set(c.title, (m.get(c.title) ?? 0) + 1)
    return [...m.entries()].sort((a, b) => b[1] - a[1])
  }, [contexts])
  const [card, setCard] = useState<string>('all')
  const [metric, setMetric] = useState<Metric>('place')
  const cols = useMemo(() => contexts.filter(c => (card === 'all' ? true : c.title === card)).slice(0, 80), [contexts, card])
  const strategies = useMemo(() => {
    const seen = new Map<string, number>()
    for (const c of cols) for (const r of c.table.rows) seen.set(r.strategy, (seen.get(r.strategy) ?? 0) + 1)
    return [...seen.keys()].sort((a, b) => (isUs(b) ? 1 : 0) - (isUs(a) ? 1 : 0) || (seen.get(b)! - seen.get(a)!) || a.localeCompare(b))
  }, [cols])
  const cell = (c: Context, s: string): { v: number; t: number; text: string; row: StratRow } | null => {
    const rows = c.table.rows
    const r = rows.find(x => x.strategy === s)
    if (!r) return null
    if (metric === 'place') {
      const place = [...rows].sort((a, b) => b.score - a.score).indexOf(r) + 1
      return { v: place, t: rows.length > 1 ? 1 - (place - 1) / (rows.length - 1) : 1, text: String(place), row: r }
    }
    if (metric === 'vsBest') return { v: r.vsBest, t: Math.min(1, r.vsBest), text: fmtNum(r.vsBest), row: r }
    if (metric === 'win') return { v: r.win, t: Math.min(1, r.win / 0.5), text: fmtPct(r.win), row: r }
    return { v: r.dnq, t: Math.min(1, r.dnq / 0.3), text: fmtPct(r.dnq), row: r }
  }
  if (!contexts.length) return <Empty>No results yet.</Empty>
  return (
    <Panel
      title="Strategy × result"
      description={`${METRICS.find(m => m.key === metric)!.help}. Columns are results (one setting each); click a column for its leaderboard.`}
      actions={
        <div className="flex flex-wrap items-center gap-2">
          <Select value={card} onValueChange={setCard}>
            <SelectTrigger className="w-72"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="all">every card ({contexts.length} results)</SelectItem>
              {cards.map(([t, n]) => <SelectItem key={t} value={t}><span className="max-w-80 truncate">{t}</span> <span className="text-muted-foreground">({n})</span></SelectItem>)}
            </SelectContent>
          </Select>
          <ToggleGroup type="single" value={metric} onValueChange={v => v && setMetric(v as Metric)} variant="outline" size="sm">
            {METRICS.map(m => <ToggleGroupItem key={m.key} value={m.key}>{m.label}</ToggleGroupItem>)}
          </ToggleGroup>
        </div>
      }
    >
      <div className="overflow-auto">
        <table className="border-separate border-spacing-0.5 text-xs">
          <thead>
            <tr>
              <th className="sticky left-0 z-10 bg-card" />
              {cols.map(c => (
                <th key={c.key} className="h-44 min-w-9 cursor-pointer align-bottom font-normal text-muted-foreground hover:text-foreground" onClick={() => onOpen(c.key)} title={`${c.title}\n${c.label}`}>
                  <div className="mx-auto w-4 rotate-180 whitespace-nowrap [writing-mode:vertical-rl]">{c.label.length > 34 ? c.label.slice(0, 33) + '…' : c.label}</div>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {strategies.map(s => (
              <tr key={s}>
                <td className="sticky left-0 z-10 whitespace-nowrap bg-card pr-3 font-medium"><span className="inline-flex items-center gap-2"><Swatch color={strategyColor(s)} />{s}</span></td>
                {cols.map(c => {
                  const x = cell(c, s)
                  if (!x) return <td key={c.key} className="h-7 min-w-9 rounded bg-muted/30" />
                  const t = x.t
                  const bg = metric === 'dnq' ? (x.v > 0 ? `rgba(235,98,99,${0.25 + 0.75 * t})` : '#262626') : sequential(t)
                  return (
                    <td key={c.key} className="h-7 min-w-9 cursor-pointer rounded text-center tabular-nums" style={{ background: bg, color: t > 0.6 && metric !== 'dnq' ? '#0b0f17' : '#e6e6e6' }}
                      title={`${s} — ${c.label}\nscore ${fmtCompact(x.row.score)} · rank ${fmtNum(x.row.rank, 1)} · win ${fmtPct(x.row.win)} · DNQ ${fmtPct(x.row.dnq)} · vs best ${fmtNum(x.row.vsBest)}`}
                      onClick={() => onOpen(c.key)}>
                      {x.text}
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Panel>
  )
}
