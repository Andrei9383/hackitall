import { useMemo, useState } from 'react'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { PALETTE } from '@/lib/colors'
import { paramsLabel } from '@/lib/contexts'
import type { Card, Run } from '@/lib/types'
import { fmtCompact, fmtNum, fmtPct } from '@/lib/format'
import { Empty, Panel } from './common'

/**
 * Real-engine matches (arena/arena.py on the lab: our bot vs a field, on the organizers' server). They only report
 * metrics for us; runs that differ only in seed are one setting, averaged (like `lab top`).
 */
export function RealEngine({ runs, cards }: { runs: Run[]; cards: Card[] }) {
  const groups = useMemo(() => {
    const m = new Map<string, { card: number; label: string; runs: Run[] }>()
    for (const r of runs) {
      if (r.type !== 'sim' || !/arena\/arena\.py/.test(r.cmd) || r.status !== 'passed' || r.metrics?.net_worth == null) continue
      const label = paramsLabel(r.params)
      const k = `${r.card}|${r.commit}|${label}`
      if (!m.has(k)) m.set(k, { card: r.card, label, runs: [] })
      m.get(k)!.runs.push(r)
    }
    return [...m.values()].map(g => {
      const v = g.runs.map(r => r.metrics.net_worth)
      const mean = v.reduce((a, b) => a + b, 0) / v.length
      const sd = Math.sqrt(v.reduce((a, b) => a + (b - mean) ** 2, 0) / Math.max(1, v.length - 1))
      const avg = (k: string) => { const x = g.runs.map(r => r.metrics[k]).filter(y => y != null); return x.length ? x.reduce((a, b) => a + b, 0) / x.length : null }
      return { ...g, n: v.length, mean, ci: v.length > 1 ? (1.96 * sd) / Math.sqrt(v.length) : 0, rank: avg('rank'), lead: avg('lead'), wins: g.runs.filter(r => r.metrics.rank === 1).length / g.runs.length, when: Math.max(...g.runs.map(r => r.ended ?? 0)), values: v }
    })
  }, [runs])
  const cardIds = [...new Set(groups.map(g => g.card))].sort((a, b) => b - a)
  const [card, setCard] = useState<string>('all')
  const shown = groups.filter(g => card === 'all' || String(g.card) === card).sort((a, b) => b.when - a.when).slice(0, 60)
  const max = Math.max(1, ...shown.map(g => Math.max(...g.values)))
  const title = (id: number) => cards.find(c => c.id === id)?.title ?? ''
  if (!groups.length) return <Empty>No real-engine matches yet (lab runs of type sim with arena/arena.py).</Empty>
  return (
    <Panel
      title="Real-engine matches"
      description="lab runs of arena/arena.py: spice (or the card's bot) against a field on the organizers' engine. One row per setting; each dot is one seed, the bar is the mean."
      actions={
        <Select value={card} onValueChange={setCard}>
          <SelectTrigger className="w-80"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="all">every card</SelectItem>
            {cardIds.map(id => <SelectItem key={id} value={String(id)}>#{id} {title(id).slice(0, 50)}</SelectItem>)}
          </SelectContent>
        </Select>
      }
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>card</TableHead><TableHead>setting</TableHead><TableHead className="text-right">seeds</TableHead>
            <TableHead className="w-[32%]">net worth per seed</TableHead><TableHead className="text-right">mean ± 95%</TableHead>
            <TableHead className="text-right">rank</TableHead><TableHead className="text-right">won</TableHead><TableHead className="text-right">lead</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {shown.map(g => (
            <TableRow key={`${g.card}|${g.label}|${g.when}`}>
              <TableCell className="max-w-56 truncate" title={title(g.card)}>#{g.card} <span className="text-muted-foreground">{title(g.card).slice(0, 28)}</span></TableCell>
              <TableCell className="max-w-72 truncate text-xs" title={g.label}>{g.label}</TableCell>
              <TableCell className="text-right tabular-nums">{g.n}</TableCell>
              <TableCell>
                <svg viewBox="0 0 300 18" className="h-4 w-full" preserveAspectRatio="none">
                  <rect x={0} y={7} width={300} height={4} rx={2} fill="#262626" />
                  <rect x={0} y={7} width={Math.max(0, (g.mean / max) * 300)} height={4} rx={2} fill={PALETTE[0]} fillOpacity={0.5} />
                  {g.values.map((v, i) => <circle key={i} cx={Math.max(2, (v / max) * 300)} cy={9} r={2.5} fill={PALETTE[0]} />)}
                </svg>
              </TableCell>
              <TableCell className="text-right tabular-nums">{fmtCompact(g.mean)}<span className="text-muted-foreground"> ±{fmtCompact(g.ci)}</span></TableCell>
              <TableCell className="text-right tabular-nums">{fmtNum(g.rank, 1)}</TableCell>
              <TableCell className="text-right tabular-nums">{fmtPct(g.wins)}</TableCell>
              <TableCell className="text-right tabular-nums">{fmtCompact(g.lead)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Panel>
  )
}
