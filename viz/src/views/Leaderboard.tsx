import { useMemo } from 'react'
import { Bar } from '@/components/charts/bar'
import { BarChart } from '@/components/charts/bar-chart'
import { BarYAxis } from '@/components/charts/bar-y-axis'
import { Grid } from '@/components/charts/grid'
import { ChartTooltip } from '@/components/charts/tooltip'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { OTHER, PALETTE, isUs, sequential, strategyColor } from '@/lib/colors'
import type { Context } from '@/lib/contexts'
import { fmtCompact, fmtInt, fmtNum, fmtPct } from '@/lib/format'
import { ContextPicker, Empty, Panel, Stat, StrategyLegend, Swatch } from './common'

// One bar series per colour, so each bar wears its strategy's colour (bklit colours per series).
const GROUPS = [...PALETTE.slice(0, 6), OTHER]
const groupKey = (s: string) => `g${GROUPS.indexOf(strategyColor(s))}`

export function Leaderboard({ contexts, selected, onSelect }: { contexts: Context[]; selected: string | null; onSelect: (k: string) => void }) {
  const ctx = contexts.find(c => c.key === selected) ?? contexts[0]
  const rows = useMemo(() => [...(ctx?.table.rows ?? [])].sort((a, b) => b.score - a.score), [ctx])
  const us = rows.find(r => isUs(r.strategy))
  const best = rows[0]
  const data = useMemo(
    () => rows.map(r => ({ name: r.strategy, ...Object.fromEntries(GROUPS.map((_, i) => [`g${i}`, groupKey(r.strategy) === `g${i}` ? r.score : 0])) })),
    [rows],
  )
  if (!ctx) return <Empty>No results yet. Runs of league (or anything printing its strategy table) appear here as they finish.</Empty>
  const s = ctx.table.settings
  const maps = ctx.table.perMap.filter(m => !m.map.startsWith('#') && m.map !== 'ALL')
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <ContextPicker contexts={contexts} value={ctx.key} onChange={onSelect} />
        {s && (
          <div className="flex flex-wrap gap-1.5">
            <Badge variant="secondary">T{s.ticks}</Badge>
            <Badge variant="secondary">{s.auction.toLowerCase()} · {s.roundS}s rounds</Badge>
            <Badge variant="secondary">{s.ticksTold ? 'length told' : 'length hidden'}</Badge>
            {s.mapVisible && <Badge variant="secondary">map visible</Badge>}
          </div>
        )}
        {ctx.run && <span className="text-xs text-muted-foreground">run {ctx.run.id} by {ctx.run.submitter} · {ctx.run.commit?.slice(0, 8)}</span>}
      </div>

      {us && (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
          <Stat label="spice: mean score" value={fmtCompact(us.score)} sub={`± ${fmtCompact(us.ci)} (95%)`} />
          <Stat label="spice: place among strategies" value={`${rows.indexOf(us) + 1} / ${rows.length}`} sub={best && best !== us ? `best: ${best.strategy}` : 'best strategy here'} />
          <Stat label="spice: mean rank in game" value={fmtNum(us.rank, 1)} sub={`win ${fmtPct(us.win, 1)}`} />
          <Stat label="spice: vs best other house" value={fmtNum(us.vsBest)} sub="our score / best rival's, per game" />
          <Stat label="spice: no store (DNQ)" value={fmtPct(us.dnq, 1)} tone={us.dnq > 0 ? 'bad' : undefined} sub={`auction ${fmtCompact(us.auction)} spent`} />
        </div>
      )}

      <div className="grid gap-4 xl:grid-cols-5">
        <Panel className="xl:col-span-2" title="Mean final score" description={`${ctx.games || '?'} games · each house of a strategy is one sample`}>
          <div style={{ height: Math.max(220, rows.length * 26) }}>
            <BarChart data={data} xDataKey="name" orientation="horizontal" stacked aspectRatio="auto" margin={{ left: 150, right: 16, top: 4, bottom: 8 }} className="h-full">
              <Grid vertical horizontal={false} />
              {GROUPS.map((c, i) => <Bar key={i} dataKey={`g${i}`} fill={c} lineCap="round" />)}
              <BarYAxis maxLabels={40} />
              <ChartTooltip
                showDatePill={false}
                rows={p => {
                  const r = rows.find(x => x.strategy === p.name)
                  return r ? [
                    { color: strategyColor(r.strategy), label: 'score', value: fmtInt(r.score) },
                    { color: 'transparent', label: 'rank', value: fmtNum(r.rank, 2) },
                    { color: 'transparent', label: 'win', value: fmtPct(r.win, 1) },
                  ] : []
                }}
              />
            </BarChart>
          </div>
          <StrategyLegend className="mt-3" />
        </Panel>

        <Panel className="xl:col-span-3" title="Every strategy" description="vs best = a house's score / the best other house's in the same game (1.0 = tied with the winner)">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>strategy</TableHead>
                <TableHead className="text-right">score</TableHead>
                <TableHead className="text-right">rank</TableHead>
                <TableHead className="text-right">win</TableHead>
                <TableHead className="text-right">DNQ</TableHead>
                <TableHead className="text-right">stores</TableHead>
                <TableHead className="text-right">auction</TableHead>
                <TableHead className="text-right">rating</TableHead>
                <TableHead className="w-40">vs best</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map(r => (
                <TableRow key={r.strategy} className={isUs(r.strategy) ? 'bg-[#338ced]/10' : undefined}>
                  <TableCell className="font-medium"><span className="inline-flex items-center gap-2"><Swatch color={strategyColor(r.strategy)} />{r.strategy}</span></TableCell>
                  <TableCell className="text-right tabular-nums">{fmtCompact(r.score)}<span className="text-muted-foreground"> ±{fmtCompact(r.ci)}</span></TableCell>
                  <TableCell className="text-right tabular-nums">{fmtNum(r.rank, 1)}</TableCell>
                  <TableCell className="text-right tabular-nums">{fmtPct(r.win, 1)}</TableCell>
                  <TableCell className="text-right tabular-nums">{r.dnq > 0 ? <span className="text-[#eb6263]">▲ {fmtPct(r.dnq, 1)}</span> : '0%'}</TableCell>
                  <TableCell className="text-right tabular-nums">{fmtNum(r.stores, 2)}</TableCell>
                  <TableCell className="text-right tabular-nums">{fmtCompact(r.auction)}</TableCell>
                  <TableCell className="text-right tabular-nums">{fmtNum(r.rating, 2)}</TableCell>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <div className="h-1.5 flex-1 rounded-full bg-muted">
                        <div className="h-1.5 rounded-full" style={{ width: `${Math.min(100, r.vsBest * 100)}%`, background: strategyColor(r.strategy) }} />
                      </div>
                      <span className="w-9 text-right text-xs tabular-nums">{fmtNum(r.vsBest)}</span>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>
      </div>

      {maps.length > 0 && (
        <Panel title="spice, map by map" description="our score / the best other house's, per map of the suite (brighter = closer to the winner)">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-8">
            {maps.map(m => (
              <div key={m.map} className="rounded-md p-2 text-xs" style={{ background: sequential(Math.min(1, m.vsBest)) }} title={`${m.map}: vs best ${fmtNum(m.vsBest)}, rank ${fmtNum(m.rank, 1)}, win ${fmtPct(m.win)}`}>
                <div className={`truncate font-medium ${m.vsBest > 0.6 ? 'text-neutral-950' : 'text-white'}`}>{m.map}</div>
                <div className={`tabular-nums ${m.vsBest > 0.6 ? 'text-neutral-900' : 'text-white/90'}`}>{fmtNum(m.vsBest)} · r{fmtNum(m.rank, 1)}</div>
              </div>
            ))}
          </div>
        </Panel>
      )}
    </div>
  )
}
