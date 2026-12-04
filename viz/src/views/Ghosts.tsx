import { Pause, Play } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { OTHER, base, isKey, strategyColor } from '@/lib/colors'
import type { GameLine } from '@/lib/types'
import { fmtNum } from '@/lib/format'
import { Empty, Panel, Swatch } from './common'

type Norm = 'best' | 'raw'

/**
 * Every house of every game as a faint line (score over the game), the mean per strategy bold on top. Games pile up
 * one by one while it plays, like the runs of a training video: the bold means settle as evidence accumulates.
 */
export function Ghosts({ games, sourcePicker }: { games: GameLine[] | null; sourcePicker: React.ReactNode }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const wrap = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(1000)
  const [shown, setShown] = useState(0)
  const [playing, setPlaying] = useState(true)
  const [norm, setNorm] = useState<Norm>('best')
  const [focus, setFocus] = useState<string | null>(null)
  const height = 460
  const list = useMemo(() => (games ?? []).filter(g => g.h.some(h => h.c?.length)), [games])

  useEffect(() => { setShown(0); setPlaying(true) }, [games])
  useEffect(() => {
    const ro = new ResizeObserver(e => setWidth(e[0].contentRect.width))
    if (wrap.current) ro.observe(wrap.current)
    return () => ro.disconnect()
  }, [])
  useEffect(() => {
    if (!playing || shown >= list.length) return
    const t = setTimeout(() => setShown(s => Math.min(list.length, s + Math.max(1, Math.ceil(list.length / 120)))), 60)
    return () => clearTimeout(t)
  }, [playing, shown, list.length])

  const strategies = useMemo(() => {
    const s = new Set<string>()
    for (const g of list) for (const h of g.h) s.add(base(h.s))
    return [...s].sort((a, b) => (isKey(b) ? 1 : 0) - (isKey(a) ? 1 : 0) || a.localeCompare(b))
  }, [list])

  const { means, yMax } = useMemo(() => {
    const acc = new Map<string, { sum: number[]; n: number }>()
    let yMax = norm === 'best' ? 1 : 1
    for (const g of list.slice(0, shown)) {
      const best = Math.max(1, ...g.h.map(h => h.sc))
      for (const h of g.h) {
        const c = h.c!
        const k = base(h.s)
        if (!acc.has(k)) acc.set(k, { sum: new Array(c.length).fill(0), n: 0 })
        const a = acc.get(k)!
        if (a.sum.length !== c.length) continue
        c.forEach((v, i) => { const y = norm === 'best' ? v / best : v; a.sum[i] += y; if (y > yMax) yMax = y })
        a.n++
      }
    }
    const means = new Map<string, number[]>()
    for (const [k, a] of acc) means.set(k, a.sum.map(v => v / a.n))
    return { means, yMax: norm === 'best' ? Math.max(1, Math.min(1.2, yMax)) : yMax }
  }, [list, shown, norm])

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
    const m = { l: 56, r: 16, t: 12, b: 28 }
    const W = width - m.l - m.r, H = height - m.t - m.b
    const X = (f: number) => m.l + f * W
    const Y = (v: number) => m.t + H - (v / yMax) * H
    // grid (recessive)
    ctx.strokeStyle = '#262626'
    ctx.fillStyle = '#737373'
    ctx.font = '11px ui-sans-serif, system-ui'
    ctx.lineWidth = 1
    for (let i = 0; i <= 4; i++) {
      const v = (yMax * i) / 4
      ctx.beginPath(); ctx.moveTo(m.l, Y(v)); ctx.lineTo(width - m.r, Y(v)); ctx.stroke()
      ctx.textAlign = 'right'
      ctx.fillText(norm === 'best' ? fmtNum(v, 2) : v >= 1e6 ? (v / 1e6).toFixed(1) + 'M' : Math.round(v / 1e3) + 'k', m.l - 6, Y(v) + 4)
    }
    ctx.textAlign = 'center'
    for (let i = 0; i <= 4; i++) ctx.fillText(i === 0 ? 'start' : i === 4 ? 'end' : `${i * 25}%`, X(i / 4), height - 8)
    ctx.textAlign = 'left'

    const games = list.slice(0, shown)
    const alpha = Math.max(0.025, Math.min(0.3, 6 / Math.max(1, games.length)))
    // ghosts: grey ones first, coloured on top
    for (const pass of [0, 1]) {
      for (const g of games) {
        const best = Math.max(1, ...g.h.map(h => h.sc))
        for (const h of g.h) {
          const col = strategyColor(h.s)
          const k = base(h.s)
          if ((col === OTHER) !== (pass === 0)) continue
          const dim = focus && focus !== k
          ctx.strokeStyle = col
          ctx.globalAlpha = dim ? alpha * 0.15 : col === OTHER ? alpha * 0.6 : alpha * 1.6
          ctx.lineWidth = 1
          const cc = h.c!
          ctx.beginPath()
          cc.forEach((v, i) => { const x = X(i / (cc.length - 1)), y = Y(norm === 'best' ? v / best : v); if (i) ctx.lineTo(x, y); else ctx.moveTo(x, y) })
          ctx.stroke()
        }
      }
    }
    ctx.globalAlpha = 1
    // means, then their end labels pushed apart so they never overlap
    const labels: { k: string; y: number }[] = []
    for (const [k, mv] of means) {
      const col = strategyColor(k)
      if (col === OTHER && focus !== k) continue
      if (focus && focus !== k) continue
      ctx.strokeStyle = '#0a0a0a'
      ctx.lineWidth = 5
      ctx.beginPath()
      mv.forEach((v, i) => { const x = X(i / (mv.length - 1)), y = Y(v); if (i) ctx.lineTo(x, y); else ctx.moveTo(x, y) })
      ctx.stroke()
      ctx.strokeStyle = col === OTHER ? '#d4d4d4' : col
      ctx.lineWidth = 2.5
      ctx.stroke()
      labels.push({ k, y: Y(mv[mv.length - 1]) - 6 })
    }
    labels.sort((a, b) => a.y - b.y)
    for (let i = 1; i < labels.length; i++) labels[i].y = Math.max(labels[i].y, labels[i - 1].y + 13)
    ctx.fillStyle = '#e5e5e5'
    ctx.font = '11px ui-sans-serif, system-ui'
    ctx.textAlign = 'right'
    for (const l of labels) ctx.fillText(l.k, width - m.r - 4, l.y)
    ctx.textAlign = 'left'
  }, [list, shown, width, means, yMax, norm, focus])

  if (games && list.length === 0) return <Panel title="Ghost curves" actions={sourcePicker}><Empty>No score curves in this source (needs <code>league --game-lines</code>).</Empty></Panel>
  return (
    <Panel
      title="Ghost curves"
      description={norm === 'best' ? 'Each faint line is one house in one game: its score over the game, divided by the winner’s final score (1.0 = the winner’s final). Bold = mean per strategy.' : 'Each faint line is one house in one game: its score over the game. Bold = mean per strategy.'}
      actions={sourcePicker}
    >
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <Button size="sm" variant="outline" onClick={() => { if (shown >= list.length) setShown(0); setPlaying(p => !p || shown >= list.length) }}>{playing && shown < list.length ? <Pause /> : <Play />}{playing && shown < list.length ? 'Pause' : 'Replay'}</Button>
        <span className="text-sm tabular-nums">game <b>{shown}</b> / {list.length}</span>
        <ToggleGroup type="single" value={norm} onValueChange={v => v && setNorm(v as Norm)} variant="outline" size="sm">
          <ToggleGroupItem value="best">÷ winner</ToggleGroupItem>
          <ToggleGroupItem value="raw">raw score</ToggleGroupItem>
        </ToggleGroup>
      </div>
      <div ref={wrap} className="w-full"><canvas ref={canvas} /></div>
      <div className="mt-3 flex flex-wrap gap-1.5">
        {strategies.map(s => (
          <button key={s} onClick={() => setFocus(f => (f === s ? null : s))}
            className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs ${focus === s ? 'border-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <Swatch color={strategyColor(s)} />{s}
            {means.get(s) && <span className="tabular-nums text-muted-foreground">{norm === 'best' ? fmtNum(means.get(s)!.at(-1)!, 2) : ''}</span>}
          </button>
        ))}
        <span className="self-center text-xs text-muted-foreground">click a strategy to isolate it</span>
      </div>
    </Panel>
  )
}
