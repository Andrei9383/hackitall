import { Pause, Play, RotateCcw } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Slider } from '@/components/ui/slider'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { OTHER, isUs, strategyColor } from '@/lib/colors'
import type { GameLine } from '@/lib/types'
import { fmtCompact } from '@/lib/format'
import { Empty, Panel, StrategyLegend } from './common'

// Each tile is one game: first its auction (stores light up in their buyer's colour, in sale order), then the
// playing phase as a bar race of every house's score. All tiles share one clock, like a wall of training runs.
const AUCTION = 0.18 // share of the clock spent on the auction

function scoreAt(h: GameLine['h'][number], p: number) {
  const c = h.c
  if (!c || c.length === 0) return h.sc * p
  const x = p * (c.length - 1)
  const i = Math.floor(x)
  if (i >= c.length - 1) return c[c.length - 1]
  return c[i] + (c[i + 1] - c[i]) * (x - i)
}

function drawTile(ctx: CanvasRenderingContext2D, g: GameLine, x: number, y: number, w: number, h: number, clock: number, hover: boolean) {
  ctx.save()
  ctx.translate(x, y)
  ctx.fillStyle = hover ? '#1f2937' : '#171717'
  ctx.strokeStyle = hover ? '#4b5563' : '#262626'
  ctx.lineWidth = 1
  ctx.beginPath()
  ctx.roundRect(0.5, 0.5, w - 1, h - 1, 6)
  ctx.fill()
  ctx.stroke()

  const pad = 6
  ctx.fillStyle = '#9ca3af'
  ctx.font = '10px ui-sans-serif, system-ui'
  ctx.textBaseline = 'top'
  ctx.fillText(`${g.map} · #${g.g}`, pad, pad, w - 2 * pad)

  // auction: one dot per store, in sale order
  const n = g.au.length
  const cols = Math.ceil(Math.sqrt(n * 3))
  const dot = Math.max(2, Math.min(6, (w - 2 * pad) / cols - 1))
  const sold = clock < AUCTION ? Math.floor((clock / AUCTION) * n) : n
  for (let i = 0; i < n; i++) {
    const cx = pad + (i % cols) * (dot + 1)
    const cy = pad + 14 + Math.floor(i / cols) * (dot + 1)
    const win = g.au[i][1]
    ctx.fillStyle = i < sold ? (win >= 0 ? strategyColor(g.h[win].s) : '#3f3f46') : '#262626'
    ctx.fillRect(cx, cy, dot, dot)
  }
  const top = pad + 14 + Math.ceil(n / cols) * (dot + 1) + 4

  // playing: bar race
  const p = clock <= AUCTION ? 0 : (clock - AUCTION) / (1 - AUCTION)
  const max = Math.max(1, ...g.h.map(hh => hh.sc))
  const order = g.h.map((hh, i) => ({ i, v: scoreAt(hh, p) })).sort((a, b) => b.v - a.v)
  const rows = g.h.length
  const bh = Math.max(1, (h - top - pad) / rows)
  order.forEach((o, k) => {
    const hh = g.h[o.i]
    const col = strategyColor(hh.s)
    const bw = Math.max(0, (o.v / max) * (w - 2 * pad))
    ctx.globalAlpha = col === OTHER ? 0.55 : 1
    ctx.fillStyle = hh.d ? '#52525b' : col
    ctx.fillRect(pad, top + k * bh, bw, Math.max(1, bh - 1))
    if (isUs(hh.s)) {
      ctx.globalAlpha = 1
      ctx.strokeStyle = '#ffffff'
      ctx.lineWidth = 1
      ctx.strokeRect(pad - 0.5, top + k * bh - 0.5, bw + 1, Math.max(1, bh - 1) + 1)
    }
  })
  ctx.globalAlpha = 1
  if (clock >= 1) {
    const w0 = g.h.find(hh => hh.r === 1)
    if (w0) {
      ctx.fillStyle = strategyColor(w0.s)
      ctx.font = 'bold 10px ui-sans-serif, system-ui'
      ctx.textAlign = 'right'
      ctx.fillText(`🏆 ${w0.s.replace(/-\d+$/, '')}`, w - pad, pad, w * 0.6)
      ctx.textAlign = 'left'
    }
  }
  ctx.restore()
}

export function Wall({ games, onOpen, sourcePicker }: { games: GameLine[] | null; onOpen: (g: number) => void; sourcePicker: React.ReactNode }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const wrap = useRef<HTMLDivElement>(null)
  const [playing, setPlaying] = useState(true)
  const [clock, setClock] = useState(0)
  const [speed, setSpeed] = useState(1)
  const [size, setSize] = useState<'s' | 'm' | 'l'>('m')
  const [hover, setHover] = useState<number | null>(null)
  const [width, setWidth] = useState(1200)
  const list = useMemo(() => (games ?? []).slice(0, size === 's' ? 256 : size === 'm' ? 96 : 36), [games, size])
  const tileW = size === 's' ? 120 : size === 'm' ? 170 : 260
  const tileH = Math.round(tileW * 1.1)
  const perRow = Math.max(1, Math.floor(width / (tileW + 8)))
  const height = Math.ceil(list.length / perRow) * (tileH + 8)

  useEffect(() => {
    const ro = new ResizeObserver(e => setWidth(e[0].contentRect.width))
    if (wrap.current) ro.observe(wrap.current)
    return () => ro.disconnect()
  }, [])

  useEffect(() => {
    if (!playing) return
    let raf = 0
    let last = performance.now()
    const step = (now: number) => {
      const dt = (now - last) / 1000
      last = now
      setClock(c => {
        const n = c + (dt * speed) / 12 // 12 s per game at 1×
        if (n >= 1.25) return 0 // hold the final standings a moment, then go again
        return n
      })
      raf = requestAnimationFrame(step)
    }
    raf = requestAnimationFrame(step)
    return () => cancelAnimationFrame(raf)
  }, [playing, speed])

  useEffect(() => {
    const c = canvas.current
    if (!c) return
    const dpr = window.devicePixelRatio || 1
    c.width = width * dpr
    c.height = height * dpr
    c.style.width = `${width}px`
    c.style.height = `${height}px`
    const ctx = c.getContext('2d')!
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, width, height)
    list.forEach((g, i) => drawTile(ctx, g, (i % perRow) * (tileW + 8), Math.floor(i / perRow) * (tileH + 8), tileW, tileH, Math.min(1, clock), hover === i))
  }, [list, clock, width, height, perRow, tileW, tileH, hover])

  const at = (e: React.MouseEvent) => {
    const r = canvas.current!.getBoundingClientRect()
    const col = Math.floor((e.clientX - r.left) / (tileW + 8))
    const row = Math.floor((e.clientY - r.top) / (tileH + 8))
    const i = row * perRow + col
    return col < perRow && i < list.length ? i : null
  }

  const winners = useMemo(() => {
    const m = new Map<string, number>()
    for (const g of games ?? []) {
      const w = g.h.find(h => h.r === 1)
      if (w) m.set(w.s, (m.get(w.s) ?? 0) + 1)
    }
    return [...m.entries()].sort((a, b) => b[1] - a[1]).slice(0, 6)
  }, [games])

  return (
    <Panel
      title="Wall of games"
      description="Every tile is one simulated game: the auction lights up the stores in their buyer's colour, then every house's score races. White outline = spice. Click a tile to replay it."
      actions={sourcePicker}
    >
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <Button size="sm" variant="outline" onClick={() => setPlaying(p => !p)}>{playing ? <Pause /> : <Play />}{playing ? 'Pause' : 'Play'}</Button>
        <Button size="sm" variant="ghost" onClick={() => setClock(0)}><RotateCcw />Restart</Button>
        <div className="flex w-56 items-center gap-2 text-xs text-muted-foreground">
          <span>time</span>
          <Slider value={[Math.min(1, clock)]} min={0} max={1} step={0.001} onValueChange={v => { setPlaying(false); setClock(v[0]) }} />
        </div>
        <ToggleGroup type="single" value={String(speed)} onValueChange={v => v && setSpeed(Number(v))} variant="outline" size="sm">
          {[0.5, 1, 2, 4].map(s => <ToggleGroupItem key={s} value={String(s)}>{s}×</ToggleGroupItem>)}
        </ToggleGroup>
        <ToggleGroup type="single" value={size} onValueChange={v => v && setSize(v as 's' | 'm' | 'l')} variant="outline" size="sm">
          <ToggleGroupItem value="s">256</ToggleGroupItem>
          <ToggleGroupItem value="m">96</ToggleGroupItem>
          <ToggleGroupItem value="l">36</ToggleGroupItem>
        </ToggleGroup>
        <span className="text-xs text-muted-foreground tabular-nums">{clock < AUCTION ? 'auction' : `tick ${Math.round(Math.min(1, (clock - AUCTION) / (1 - AUCTION)) * (list[0]?.t ?? 0))}`} · {list.length} of {games?.length ?? 0} games</span>
      </div>
      {winners.length > 0 && (
        <div className="mb-3 flex flex-wrap gap-3 text-xs text-muted-foreground">
          <span>wins:</span>
          {winners.map(([s, n]) => <span key={s} className="inline-flex items-center gap-1"><span className="inline-block size-2.5 rounded-sm" style={{ background: strategyColor(s) }} />{s} {n}</span>)}
        </div>
      )}
      <div ref={wrap} className="w-full">
        {!games ? <Empty>Loading games…</Empty> : list.length === 0 ? <Empty>No per-game data for this source. Runs made with <code>league --game-lines</code> carry it.</Empty> : (
          <canvas ref={canvas} className="cursor-pointer" onMouseMove={e => setHover(at(e))} onMouseLeave={() => setHover(null)} onClick={e => { const i = at(e); if (i != null) onOpen(list[i].g) }} />
        )}
      </div>
      {hover != null && list[hover] && (
        <div className="mt-2 text-xs text-muted-foreground">
          game {list[hover].g} · {list[hover].map} · winner {list[hover].h.find(h => h.r === 1)?.s} ({fmtCompact(list[hover].h.find(h => h.r === 1)?.sc)}) · spice {list[hover].h.filter(h => isUs(h.s)).map(h => `#${h.r}`).join(', ') || 'absent'}
        </div>
      )}
      <StrategyLegend className="mt-3" />
    </Panel>
  )
}
