import { Pause, Play } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Bar } from '@/components/charts/bar'
import { BarChart } from '@/components/charts/bar-chart'
import { BarXAxis } from '@/components/charts/bar-x-axis'
import { Grid } from '@/components/charts/grid'
import { Line } from '@/components/charts/line'
import { LineChart } from '@/components/charts/line-chart'
import { SankeyChart, SankeyLink, SankeyNode, SankeyTooltip } from '@/components/charts/sankey'
import { ChartTooltip } from '@/components/charts/tooltip'
import { XAxis } from '@/components/charts/x-axis'
import { YAxis } from '@/components/charts/y-axis'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Slider } from '@/components/ui/slider'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { OTHER, PALETTE, isUs, strategyColor } from '@/lib/colors'
import type { Replay as ReplayT, ReplayGame } from '@/lib/types'
import { fmtCompact, fmtInt, fmtNum } from '@/lib/format'
import { Empty, Panel, Stat, StrategyLegend, Swatch } from './common'

const GROUPS = [...PALETTE.slice(0, 6), OTHER]

export function Replay({ replay, loading, error, picker }: { replay: ReplayT | null; loading: boolean; error: string | null; picker: React.ReactNode }) {
  const g = replay?.game
  const [tick, setTick] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState(4)
  const [house, setHouse] = useState<number>(0)
  const n = g?.trace.tick.length ?? 0

  useEffect(() => {
    if (!g) return
    setTick(n - 1)
    setPlaying(false)
    const us = g.houses.findIndex(h => isUs(h.strategy))
    setHouse(us >= 0 ? us : 0)
  }, [g, n])
  useEffect(() => {
    if (!playing || !n) return
    const t = setInterval(() => setTick(x => { if (x >= n - 1) { setPlaying(false); return x } return Math.min(n - 1, x + speed) }), 50)
    return () => clearInterval(t)
  }, [playing, n, speed])

  if (error) return <Panel title="Replay" actions={picker}><Empty>Replay failed: {error}</Empty></Panel>
  if (loading && !g) return <Panel title="Replay" actions={picker}><Empty>Playing the game again with every tick recorded…</Empty></Panel>
  if (!g) return <Panel title="Replay" actions={picker}><Empty>Pick a game: click a tile on the wall, or choose a source and a game above.</Empty></Panel>

  const ranking = g.houses.map((h, i) => ({ h, i, score: g.trace.score[tick]?.[i] ?? 0, balance: g.trace.balance[tick]?.[i] ?? 0 })).sort((a, b) => b.score - a.score)
  return (
    <div className="space-y-4">
      <Panel
        title={<span className="flex items-center gap-2">Replay · {g.map} · game {g.game}{replay.exact ? <Badge variant="secondary">exact</Badge> : <Badge variant="destructive">approximate</Badge>}{loading && <Badge variant="outline">loading…</Badge>}</span>}
        description={replay.note ?? `${g.houses.length} houses · ${g.ticks} ticks · seed ${g.seed} · ${g.config.auctionStrategy} auction`}
        actions={picker}
      >
        <div className="flex flex-wrap items-center gap-3">
          <Button size="sm" variant="outline" onClick={() => { if (tick >= n - 1) setTick(0); setPlaying(p => !p) }}>{playing ? <Pause /> : <Play />}{playing ? 'Pause' : 'Play'}</Button>
          <div className="flex min-w-72 flex-1 items-center gap-3">
            <Slider value={[tick]} min={0} max={Math.max(0, n - 1)} step={1} onValueChange={v => { setPlaying(false); setTick(v[0]) }} />
            <span className="w-24 text-sm tabular-nums">tick {g.trace.tick[tick]}</span>
          </div>
          <ToggleGroup type="single" value={String(speed)} onValueChange={v => v && setSpeed(Number(v))} variant="outline" size="sm">
            {[1, 4, 10].map(s => <ToggleGroupItem key={s} value={String(s)}>{s}×</ToggleGroupItem>)}
          </ToggleGroup>
          <code className="hidden max-w-[40ch] truncate text-xs text-muted-foreground lg:block" title={g.replay}>{g.replay}</code>
        </div>
      </Panel>

      <div className="grid gap-4 xl:grid-cols-5">
        <Panel className="xl:col-span-3" title="The map" description="Zones (big circles, size = population) and their stores, coloured by owner. A store's fill = its stock vs shelf at this tick, its ring = its rating (full ring = 5).">
          <MapView g={g} tick={tick} selected={house} onSelect={setHouse} />
          <StrategyLegend className="mt-2" />
        </Panel>
        <Panel className="xl:col-span-2" title={`Standings at tick ${g.trace.tick[tick]}`} description="click a house to follow its money">
          <div className="max-h-[520px] overflow-auto">
            <Table>
              <TableHeader><TableRow><TableHead>#</TableHead><TableHead>house</TableHead><TableHead className="text-right">score</TableHead><TableHead className="text-right">cash</TableHead><TableHead className="text-right">stores</TableHead></TableRow></TableHeader>
              <TableBody>
                {ranking.map((r, k) => (
                  <TableRow key={r.i} onClick={() => setHouse(r.i)} className={`cursor-pointer ${r.i === house ? 'bg-accent' : ''}`}>
                    <TableCell className="tabular-nums">{k + 1}</TableCell>
                    <TableCell><span className="inline-flex items-center gap-2"><Swatch color={strategyColor(r.h.strategy)} />{r.h.name}{r.h.dnq && <Badge variant="destructive" className="h-4 px-1 text-[10px]">DNQ</Badge>}</span></TableCell>
                    <TableCell className="text-right tabular-nums">{fmtCompact(r.score)}</TableCell>
                    <TableCell className="text-right tabular-nums">{fmtCompact(r.balance)}</TableCell>
                    <TableCell className="text-right tabular-nums">{r.h.stores}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </Panel>
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <ScoreLines g={g} />
        <AuctionBars g={g} />
      </div>
      <Money g={g} house={house} setHouse={setHouse} />
    </div>
  )
}

function owners(g: ReplayG) {
  const byName = new Map(g.houses.map((h, i) => [h.name, i]))
  const own = new Map<string, number>()
  for (const r of g.rounds) if (r.winner && byName.has(r.winner)) own.set(r.store, byName.get(r.winner)!)
  return own
}
type ReplayG = ReplayGame

function MapView({ g, tick, selected, onSelect }: { g: ReplayG; tick: number; selected: number; onSelect: (i: number) => void }) {
  const W = 760, H = 520
  const layout = useMemo(() => {
    const zs = g.zones
    const maxPop = Math.max(1, ...zs.map(z => z.population))
    // zones on a ring (several rings when many), biggest first so they spread out
    const order = zs.map((z, i) => ({ z, i })).sort((a, b) => b.z.population - a.z.population)
    const pos: { x: number; y: number; r: number }[] = new Array(zs.length)
    const rings = zs.length > 9 ? [Math.ceil(zs.length * 0.62), zs.length] : [zs.length]
    let k = 0
    rings.forEach((end, ri) => {
      const count = end - k
      const R = ri === 0 && rings.length > 1 ? 205 : rings.length > 1 ? 85 : 190
      for (let j = 0; k < end; k++, j++) {
        const a = (2 * Math.PI * j) / count + (ri ? 0.4 : -Math.PI / 2)
        pos[order[k].i] = { x: W / 2 + R * Math.cos(a) * 1.35, y: H / 2 + R * Math.sin(a), r: 22 + 38 * Math.sqrt(order[k].z.population / maxPop) }
      }
    })
    const storeZones = new Map<string, number[]>()
    zs.forEach((z, i) => z.stores.forEach(s => { if (!storeZones.has(s)) storeZones.set(s, []); storeZones.get(s)!.push(i) }))
    const sp = g.stores.map((s, si) => {
      const zi = storeZones.get(s.name) ?? []
      if (!zi.length) return { x: 30 + (si % 20) * 35, y: H - 20 }
      const cx = zi.reduce((a, i) => a + pos[i].x, 0) / zi.length
      const cy = zi.reduce((a, i) => a + pos[i].y, 0) / zi.length
      if (zi.length > 1) return { x: cx, y: cy }
      const z = pos[zi[0]]
      const siblings = g.zones[zi[0]].stores.filter(n => (storeZones.get(n) ?? []).length === 1)
      const idx = siblings.indexOf(s.name)
      const a = (2 * Math.PI * idx) / Math.max(1, siblings.length)
      const rr = siblings.length > 1 ? z.r * 0.55 : 0
      return { x: z.x + rr * Math.cos(a), y: z.y + rr * Math.sin(a) }
    })
    return { pos, sp, storeZones }
  }, [g])
  const own = useMemo(() => owners(g), [g])
  const stock = g.trace.stock[tick] ?? []
  const rating = g.trace.rating[tick] ?? []
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full">
      {g.zones.map((z, i) => {
        const p = layout.pos[i]
        return (
          <g key={z.name}>
            <circle cx={p.x} cy={p.y} r={p.r} fill="#a3a3a3" fillOpacity={0.06} stroke="#525252" strokeOpacity={0.6} />
            <text x={p.x} y={p.y - p.r - 6} textAnchor="middle" className="fill-neutral-400 text-[11px]">{z.name} · {z.population}</text>
          </g>
        )
      })}
      {g.stores.map((s, si) => {
        const p = layout.sp[si]
        const o = own.get(s.name)
        const col = o != null ? strategyColor(g.houses[o].strategy) : '#3f3f46'
        const fill = s.shelf > 0 ? Math.max(0, Math.min(1, (stock[si] ?? 0) / s.shelf)) : 0
        const r = 9
        const rt = Math.max(0, Math.min(1, (rating[si] ?? 0) / 5))
        const circ = 2 * Math.PI * (r + 3)
        const sel = o === selected
        return (
          <g key={s.name} className="cursor-pointer" onClick={() => o != null && onSelect(o)}>
            <title>{`${s.name}${o != null ? ` — ${g.houses[o].name}` : ' — unsold'}\nstock ${stock[si] ?? 0} / ${s.shelf} · rating ${fmtNum(rating[si] ?? 0, 2)}\nzones: ${(layout.storeZones.get(s.name) ?? []).map(i => g.zones[i].name).join(', ')}`}</title>
            <circle cx={p.x} cy={p.y} r={r + 3} fill="none" stroke="#262626" strokeWidth={2.5} />
            <circle cx={p.x} cy={p.y} r={r + 3} fill="none" stroke={col} strokeWidth={2.5} strokeDasharray={`${rt * circ} ${circ}`} transform={`rotate(-90 ${p.x} ${p.y})`} />
            <circle cx={p.x} cy={p.y} r={r} fill={col} fillOpacity={0.18 + 0.82 * fill} stroke={sel ? '#ffffff' : '#0a0a0a'} strokeWidth={sel ? 2 : 1.5} />
          </g>
        )
      })}
    </svg>
  )
}

function ScoreLines({ g }: { g: ReplayG }) {
  const { data, keys } = useMemo(() => {
    const n = g.trace.tick.length
    const step = Math.max(1, Math.floor(n / 120))
    const rows: Record<string, unknown>[] = []
    for (let i = 0; i < n; i += step) {
      const row: Record<string, unknown> = { date: new Date(2026, 0, 1, 0, 0, g.trace.tick[i]), tick: g.trace.tick[i] }
      g.houses.forEach((_, h) => { row[`h${h}`] = g.trace.score[i][h] })
      rows.push(row)
    }
    // colored houses drawn last (on top)
    const keys = g.houses.map((h, i) => ({ k: `h${i}`, h })).sort((a, b) => (strategyColor(a.h.strategy) === OTHER ? 0 : 1) - (strategyColor(b.h.strategy) === OTHER ? 0 : 1))
    return { data: rows, keys }
  }, [g])
  return (
    <Panel title="Score over the game" description="every house; grey = strategies outside the highlighted families">
      <LineChart data={data} aspectRatio="2 / 1" margin={{ left: 48, right: 12, top: 8, bottom: 28 }}>
        <Grid horizontal />
        {keys.map(({ k, h }) => (
          <Line key={k} dataKey={k} stroke={strategyColor(h.strategy) === OTHER ? '#52525b' : strategyColor(h.strategy)} strokeWidth={isUs(h.strategy) ? 2.5 : strategyColor(h.strategy) === OTHER ? 1 : 1.75} animate={false} showHighlight={false} />
        ))}
        <YAxis formatValue={v => fmtCompact(v)} numTicks={5} />
        <XAxis labels={data.map(d => `t${d.tick}`)} numTicks={6} />
        <ChartTooltip
          showDatePill={false}
          showDots={false}
          rows={p => g.houses.map((h, i) => ({ h, v: p[`h${i}`] as number })).sort((a, b) => b.v - a.v).slice(0, 8)
            .map(x => ({ color: strategyColor(x.h.strategy), label: x.h.name, value: fmtCompact(x.v) }))}
        />
      </LineChart>
    </Panel>
  )
}

function AuctionBars({ g }: { g: ReplayG }) {
  const data = useMemo(() => {
    const byName = new Map(g.houses.map(h => [h.name, h]))
    return g.rounds.map((r, i) => {
      const h = r.winner ? byName.get(r.winner) : undefined
      const col = h ? strategyColor(h.strategy) : OTHER
      return { name: String(i + 1), store: r.store, winner: r.winner ?? 'unsold', bids: r.bids, zones: r.zones, ...Object.fromEntries(GROUPS.map((c, k) => [`g${k}`, c === col ? r.price : 0])) }
    })
  }, [g])
  const spent = g.houses.map(h => ({ h, a: h.telemetry.auctionSpend })).filter(x => x.a > 0).sort((a, b) => b.a - a.a)
  return (
    <Panel title="The auction, round by round" description={`price paid per store, in sale order, coloured by the buyer · top spenders: ${spent.slice(0, 3).map(x => `${x.h.name} ${fmtCompact(x.a)}`).join(', ')}`}>
      <BarChart data={data} xDataKey="name" stacked aspectRatio="2 / 1" margin={{ left: 8, right: 8, top: 8, bottom: 24 }}>
        <Grid horizontal />
        {GROUPS.map((c, k) => <Bar key={k} dataKey={`g${k}`} fill={c} lineCap="round" />)}
        <BarXAxis maxLabels={10} />
        <ChartTooltip
          showDatePill={false}
          rows={p => [
            { color: 'transparent', label: 'store', value: String(p.store) },
            { color: 'transparent', label: 'buyer', value: String(p.winner) },
            { color: 'transparent', label: 'price', value: fmtInt(GROUPS.reduce((a, _, k) => a + Number(p[`g${k}`] ?? 0), 0)) },
            { color: 'transparent', label: 'bids · zones', value: `${p.bids} · ${p.zones}` },
          ]}
        />
      </BarChart>
    </Panel>
  )
}

function Money({ g, house, setHouse }: { g: ReplayG; house: number; setHouse: (i: number) => void }) {
  const h = g.houses[house]
  const start = Number(g.config.startingBalance ?? 100000)
  const t = h.telemetry
  const supplyNet = Math.max(0, t.contractSpend - t.refunds)
  const ins = [
    { name: 'Starting cash', v: start },
    { name: 'Sales', v: h.revenue },
  ]
  const outs = [
    { name: 'Auction', v: t.auctionSpend },
    { name: 'Supply (net of refunds)', v: supplyNet },
    { name: 'Cash at the end', v: Math.max(0, h.balance) },
  ]
  const gap = ins.reduce((a, x) => a + x.v, 0) - outs.reduce((a, x) => a + x.v, 0)
  if (gap > 1) outs.push({ name: 'Other costs', v: gap })
  if (gap < -1) ins.push({ name: 'Other income', v: -gap })
  const insF = ins.filter(x => x.v > 0), outsF = outs.filter(x => x.v > 0)
  const nodes = [...insF.map(x => ({ name: x.name, category: 'source' as const })), { name: 'Cash', category: 'landing' as const }, ...outsF.map(x => ({ name: x.name, category: 'outcome' as const }))]
  const mid = insF.length
  const links = [...insF.map((x, i) => ({ source: i, target: mid, value: x.v })), ...outsF.map((x, i) => ({ source: mid, target: mid + 1 + i, value: x.v }))]
  const col = strategyColor(h.strategy)
  const nodeColor = (name: string) => (name === 'Cash' ? col : name === 'Auction' ? '#e76624' : name.startsWith('Supply') ? '#d28e05' : name === 'Cash at the end' ? '#0aac23' : '#737373')
  const stores = h.storeResults ?? []
  return (
    <div className="grid gap-4 xl:grid-cols-5">
      <Panel className="xl:col-span-3" title={<span className="flex items-center gap-2"><Swatch color={col} />Where {h.name}'s money went</span>}
        description={`score ${fmtCompact(h.score)} = cash ${fmtCompact(h.balance)} + stock ${fmtCompact(h.stockValue)} + live contracts ${fmtCompact(h.refundValue)} · rank ${h.rank}`}
        actions={
          <Select value={String(house)} onValueChange={v => setHouse(Number(v))}>
            <SelectTrigger className="w-56"><SelectValue /></SelectTrigger>
            <SelectContent>{g.houses.map((x, i) => <SelectItem key={i} value={String(i)}><Swatch color={strategyColor(x.strategy)} />{x.name}</SelectItem>)}</SelectContent>
          </Select>
        }>
        <div className="h-72">
          <SankeyChart key={house} data={{ nodes, links }} aspectRatio="auto" className="h-full" margin={{ left: 130, right: 170, top: 12, bottom: 12 }}>
            <SankeyLink getNodeColor={n => nodeColor(n.name)} strokeOpacity={0.45} />
            <SankeyNode getNodeColor={n => nodeColor(n.name)} formatValue={v => fmtCompact(v)} />
            <SankeyTooltip formatValue={v => fmtInt(v)} />
          </SankeyChart>
        </div>
      </Panel>
      <div className="grid grid-cols-2 content-start gap-3 xl:col-span-2">
        <Stat label="cancel penalties" value={fmtCompact(t.cancelPenalty)} tone={t.cancelPenalty > 5000 ? 'bad' : undefined} />
        <Stat label="units destroyed (shelf full)" value={fmtInt(t.overflow)} tone={t.overflow > 0 ? 'bad' : undefined} />
        <Stat label="sold / wanted at our prices" value={t.willing ? `${Math.round((100 * t.sold) / t.willing)}%` : '—'} sub={`${fmtInt(t.sold)} of ${fmtInt(t.willing)} units`} />
        <Stat label="store-ticks out of stock" value={fmtInt(t.stockoutTicks)} sub={`${fmtInt(t.zeroDemandTicks)} with no demand`} />
        {stores.map(s => (
          <div key={s.name} className="col-span-2 rounded-lg border px-3 py-2 text-xs">
            <div className="flex justify-between font-medium"><span>{s.name}</span><span className={s.profit < 0 ? 'text-[#eb6263]' : ''}>profit {fmtCompact(s.profit)}</span></div>
            <div className="mt-1 text-muted-foreground">paid {fmtCompact(s.paid)} · supply {fmtCompact(s.supply)} · revenue {fmtCompact(s.revenue)} · {s.zones} zone{s.zones > 1 ? 's' : ''} · rating {fmtNum(s.rating, 2)}{s.leaderRating ? ` (best rival ${fmtNum(s.leaderRating, 2)})` : ''}</div>
          </div>
        ))}
      </div>
    </div>
  )
}
