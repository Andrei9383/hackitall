import { useEffect, useMemo, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useGames, useLabState, useReplay } from '@/lib/api'
import { buildContexts, gameSources } from '@/lib/contexts'
import { ago } from '@/lib/format'
import { Evolution } from '@/views/Evolution'
import { Ghosts } from '@/views/Ghosts'
import { Leaderboard } from '@/views/Leaderboard'
import { Matrix } from '@/views/Matrix'
import { RealEngine } from '@/views/RealEngine'
import { Replay } from '@/views/Replay'
import { Wall } from '@/views/Wall'

type Tab = 'leaderboard' | 'matrix' | 'wall' | 'ghosts' | 'replay' | 'evolution' | 'engine'
const TABS: Tab[] = ['leaderboard', 'matrix', 'wall', 'ghosts', 'replay', 'evolution', 'engine']

/** Tab, result and game live in the URL hash, so a view can be linked in a lab note. */
function readHash() {
  const p = new URLSearchParams(location.hash.slice(1))
  const tab = p.get('tab') as Tab | null
  return { tab: tab && TABS.includes(tab) ? tab : 'leaderboard', ctx: p.get('ctx'), src: p.get('src'), game: p.get('game') }
}

export default function App() {
  const { state, live, error } = useLabState()
  const init = useMemo(readHash, [])
  const [tab, setTab] = useState<Tab>(init.tab as Tab)
  const [ctx, setCtx] = useState<string | null>(init.ctx)
  const [src, setSrc] = useState<string | null>(init.src)
  const [game, setGame] = useState<number | null>(init.game != null ? Number(init.game) : null)
  const contexts = useMemo(() => (state ? buildContexts(state) : []), [state])
  const sources = useMemo(() => (state ? gameSources(state) : []), [state])
  const source = src ?? sources[0]?.key ?? null
  const games = useGames(source, source === 'showcase' ? (state?.showcase.ended ?? 0) : 0)
  const { replay, loading, error: replayError } = useReplay(tab === 'replay' ? source : null, game)

  useEffect(() => {
    const p = new URLSearchParams()
    p.set('tab', tab)
    if (ctx) p.set('ctx', ctx)
    if (src) p.set('src', src)
    if (game != null) p.set('game', String(game))
    history.replaceState(null, '', `#${p}`)
  }, [tab, ctx, src, game])

  const sourcePicker = (
    <Select value={source ?? undefined} onValueChange={v => { setSrc(v); setGame(null) }}>
      <SelectTrigger className="w-96 max-w-full"><SelectValue placeholder="no games yet" /></SelectTrigger>
      <SelectContent className="max-h-[60vh]">
        {sources.map(s => <SelectItem key={s.key} value={s.key}><span className="max-w-[28rem] truncate">{s.label}</span> <span className="text-muted-foreground">({s.count})</span></SelectItem>)}
      </SelectContent>
    </Select>
  )
  const gamePicker = (
    <div className="flex flex-wrap gap-2">
      {sourcePicker}
      <Select value={game != null ? String(game) : undefined} onValueChange={v => setGame(Number(v))}>
        <SelectTrigger className="w-64"><SelectValue placeholder="pick a game" /></SelectTrigger>
        <SelectContent className="max-h-[60vh]">
          {(games ?? []).map(g => {
            const w = g.h.find(h => h.r === 1)
            const us = g.h.filter(h => /^spice/.test(h.s)).map(h => `#${h.r}`).join(' ')
            return <SelectItem key={g.g} value={String(g.g)}>game {g.g} · {g.map} · won by {w?.s.replace(/-\d+$/, '')}{us ? ` · spice ${us}` : ''}</SelectItem>
          })}
        </SelectContent>
      </Select>
    </div>
  )

  const sc = state?.showcase
  return (
    <div className="min-h-svh bg-background text-foreground">
      <header className="sticky top-0 z-20 border-b bg-background/85 backdrop-blur">
        <div className="mx-auto flex max-w-[1800px] flex-wrap items-center gap-x-6 gap-y-2 px-6 py-3">
          <div className="flex items-center gap-2.5">
            <div className="flex size-8 items-center justify-center rounded-lg bg-gradient-to-br from-[#e76624] to-[#d28e05] text-sm font-bold text-black">S</div>
            <div>
              <div className="text-sm font-semibold leading-none">Spice Rush · Lab viz</div>
              <div className="mt-0.5 text-xs text-muted-foreground">every strategy, every run, every game</div>
            </div>
          </div>
          <Tabs value={tab} onValueChange={v => setTab(v as Tab)}>
            <TabsList>
              <TabsTrigger value="leaderboard">Leaderboard</TabsTrigger>
              <TabsTrigger value="matrix">Matrix</TabsTrigger>
              <TabsTrigger value="wall">Wall of games</TabsTrigger>
              <TabsTrigger value="ghosts">Ghosts</TabsTrigger>
              <TabsTrigger value="replay">Replay</TabsTrigger>
              <TabsTrigger value="evolution">Tuner</TabsTrigger>
              <TabsTrigger value="engine">Real engine</TabsTrigger>
            </TabsList>
          </Tabs>
          <div className="ml-auto flex items-center gap-3 text-xs text-muted-foreground">
            {sc && sc.status === 'running' && <Badge variant="outline">playing the showcase…</Badge>}
            {sc && sc.status === 'failed' && <Badge variant="destructive" title={sc.error ?? ''}>showcase failed</Badge>}
            <span className="inline-flex items-center gap-1.5" title={state?.status.error ?? state?.status.server ?? ''}>
              <span className={`inline-block size-2 rounded-full ${live && state?.status.connected ? 'bg-[#0aac23]' : state?.status.error ? 'bg-[#eb6263]' : 'bg-neutral-500'}`} />
              {state?.status.connected ? `lab · ${state.runs.length} runs · polled ${ago(state.status.lastPoll)}` : state?.status.error ? 'lab not connected' : 'connecting…'}
            </span>
            {state?.head && <span>main {state.head.slice(0, 8)}</span>}
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-[1800px] px-6 py-5">
        {error && !state && <div className="rounded-lg border border-[#eb6263]/40 p-4 text-sm">Server not reachable: {error}</div>}
        {state && (
          <Tabs value={tab}>
            <TabsContent value="leaderboard"><Leaderboard contexts={contexts} selected={ctx} onSelect={setCtx} /></TabsContent>
            <TabsContent value="matrix"><Matrix contexts={contexts} onOpen={k => { setCtx(k); setTab('leaderboard') }} /></TabsContent>
            <TabsContent value="wall">{tab === 'wall' && <Wall games={games} sourcePicker={sourcePicker} onOpen={g => { setGame(g); setTab('replay') }} />}</TabsContent>
            <TabsContent value="ghosts">{tab === 'ghosts' && <Ghosts games={games} sourcePicker={sourcePicker} />}</TabsContent>
            <TabsContent value="replay"><Replay replay={replay} loading={loading} error={replayError} picker={gamePicker} /></TabsContent>
            <TabsContent value="evolution"><Evolution runs={state.runs} cards={state.cards} /></TabsContent>
            <TabsContent value="engine"><RealEngine runs={state.runs} cards={state.cards} /></TabsContent>
          </Tabs>
        )}
      </main>
    </div>
  )
}
