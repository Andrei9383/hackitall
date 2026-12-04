import { useMemo, useState } from 'react'
import { Grid } from '@/components/charts/grid'
import { Line } from '@/components/charts/line'
import { LineChart } from '@/components/charts/line-chart'
import { LineSparkline } from '@/components/charts/sparkline'
import { ChartTooltip } from '@/components/charts/tooltip'
import { XAxis } from '@/components/charts/x-axis'
import { YAxis } from '@/components/charts/y-axis'
import { Badge } from '@/components/ui/badge'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { PALETTE } from '@/lib/colors'
import { paramsLabel } from '@/lib/contexts'
import type { Card, Run } from '@/lib/types'
import { ago, fmtCompact, fmtNum, fmtPct } from '@/lib/format'
import { Empty, Panel, Stat } from './common'

/** The tuner (bot/cmd/tune) as an evolution: objective per generation, the best parameters as they move, held-out verdict. */
export function Evolution({ runs, cards }: { runs: Run[]; cards: Card[] }) {
  const tunes = useMemo(() => runs.filter(r => r.tune && (r.tune.gens.length || r.tune.tuned)), [runs])
  const [sel, setSel] = useState<number | null>(null)
  const run = tunes.find(r => r.id === sel) ?? tunes.find(r => r.status === 'running' && r.type === 'tune') ?? tunes.find(r => r.type === 'tune' && r.tune!.gens.length > 2) ?? tunes[0]
  const cardTitle = (id: number) => cards.find(c => c.id === id)?.title ?? ''
  if (!run) return <Empty>No tuner runs yet. <code>lab submit &lt;card&gt; --run tune …</code> shows up here live, generation by generation.</Empty>
  const t = run.tune!
  const gens = t.gens
  const data = gens.map(g => ({ date: new Date(2026, 0, 1 + g.gen), gen: g.gen, top: g.obj, best: g.best ?? g.obj }))
  const base = gens.find(g => g.kind === 'base')
  const last = gens.at(-1)
  const keys = Object.keys(t.best.at(-1)?.params ?? t.tuned ?? {})
  const series = (k: string) => t.best.map(b => ({ v: typeof b.params[k] === 'boolean' ? (b.params[k] ? 1 : 0) : Number(b.params[k]) }))
  const moved = keys.filter(k => new Set(t.best.map(b => String(b.params[k]))).size > 1)
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <Select value={String(run.id)} onValueChange={v => setSel(Number(v))}>
          <SelectTrigger className="w-full max-w-xl"><SelectValue /></SelectTrigger>
          <SelectContent>
            {tunes.map(r => <SelectItem key={r.id} value={String(r.id)}>run {r.id} · #{r.card} {cardTitle(r.card).slice(0, 40)} · {paramsLabel(r.params)} <span className="text-muted-foreground">({r.status})</span></SelectItem>)}
          </SelectContent>
        </Select>
        <Badge variant={run.status === 'running' ? 'default' : 'secondary'}>{run.status === 'running' ? '● live' : run.status}</Badge>
        <span className="text-xs text-muted-foreground">by {run.submitter} · started {ago(run.started)}{t.space ? ` · space ${t.space}` : ''}</span>
      </div>

      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        <Stat label="generations" value={String(last?.gen ?? 0)} sub={last ? `${last.seconds}s so far` : undefined} />
        <Stat label="objective: base → best" value={`${fmtNum(base?.obj, 3)} → ${fmtNum(last?.best ?? last?.obj, 3)}`} tone={(last?.best ?? 0) > (base?.obj ?? 0) ? 'good' : undefined} />
        <Stat label="held-out: base" value={fmtNum(t.heldout.base?.obj, 3)} sub={t.heldout.base ? `rank ${fmtNum(t.heldout.base.rank, 2)} · win ${fmtPct(t.heldout.base.win, 1)}` : 'after the last generation'} />
        <Stat label="held-out: best" value={fmtNum(t.heldout.best?.obj ?? t.heldout.eval?.obj, 3)} tone={t.heldout.best && t.heldout.base && t.heldout.best.obj > t.heldout.base.obj ? 'good' : t.heldout.best ? 'bad' : undefined}
          sub={t.heldout.best ? `rank ${fmtNum(t.heldout.best.rank, 2)} · score ${fmtCompact(t.heldout.best.score)}` : undefined} />
        <Stat label="parameters that moved" value={`${moved.length} / ${keys.length}`} />
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <Panel title="Fitness per generation" description="objective of the generation's top candidate, and the best so far (training rooms)">
          {data.length < 2 ? <Empty>Waiting for generations…</Empty> : (
            <LineChart data={data} aspectRatio="2 / 1" margin={{ left: 48, right: 12, top: 8, bottom: 28 }}>
              <Grid horizontal />
              <Line dataKey="top" stroke={PALETTE[1]} strokeWidth={1.5} />
              <Line dataKey="best" stroke={PALETTE[0]} strokeWidth={2.5} />
              <YAxis formatValue={v => fmtNum(v, 3)} numTicks={5} />
              <XAxis labels={data.map(d => `gen ${d.gen}`)} numTicks={8} />
              <ChartTooltip showDatePill={false} rows={p => [
                { color: PALETTE[0], label: 'best so far', value: fmtNum(p.best as number, 4) },
                { color: PALETTE[1], label: 'this generation', value: fmtNum(p.top as number, 4) },
              ]} />
            </LineChart>
          )}
          <div className="mt-2 flex gap-4 text-xs text-muted-foreground">
            <span className="inline-flex items-center gap-1.5"><span className="inline-block h-0.5 w-4" style={{ background: PALETTE[0] }} />best so far</span>
            <span className="inline-flex items-center gap-1.5"><span className="inline-block h-0.5 w-4" style={{ background: PALETTE[1] }} />top of the generation</span>
          </div>
        </Panel>

        <Panel title="The best parameters, generation by generation" description="each row: the value in the best-so-far candidate as generations pass (moved ones first)">
          <div className="max-h-[420px] overflow-auto">
            <Table>
              <TableHeader><TableRow><TableHead>parameter</TableHead><TableHead className="w-48">trajectory</TableHead><TableHead className="text-right">now</TableHead></TableRow></TableHeader>
              <TableBody>
                {[...moved, ...keys.filter(k => !moved.includes(k))].map(k => {
                  const s = series(k)
                  const now = t.best.at(-1)?.params[k] ?? t.tuned?.[k]
                  return (
                    <TableRow key={k} className={moved.includes(k) ? '' : 'text-muted-foreground'}>
                      <TableCell className="font-mono text-xs">{k}</TableCell>
                      <TableCell>{s.length > 1 ? <LineSparkline data={s} dataKey="v" width={180} height={24} color={moved.includes(k) ? PALETTE[0] : '#525252'} animate={false} /> : '—'}</TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">{String(now)}</TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </div>
        </Panel>
      </div>

      {t.rooms.length > 0 && (
        <Panel title="Training rooms" description="the opponent mixes and settings every candidate is scored in (share = weight in the objective)">
          <div className="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
            {t.rooms.map(r => (
              <div key={r.name} className="flex items-center gap-2 text-xs">
                <div className="h-1.5 w-24 rounded-full bg-muted"><div className="h-1.5 rounded-full" style={{ width: `${Math.min(100, r.share * 800)}%`, background: PALETTE[0] }} /></div>
                <span className="font-mono">{r.name}</span>
                <span className="text-muted-foreground">{fmtPct(r.share, 1)} · {r.train}+{r.held} games</span>
              </div>
            ))}
          </div>
        </Panel>
      )}
    </div>
  )
}
