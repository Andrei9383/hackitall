import { useEffect, useState } from 'react'
import type { GameLine, LabState, Replay, Showcase } from './types'

async function getJSON<T>(url: string): Promise<T> {
  const r = await fetch(url)
  const body = await r.json()
  if (!r.ok) throw new Error(body?.error || `HTTP ${r.status}`)
  return body as T
}

/** The lab state, refreshed whenever the server says something changed (server-sent events). */
export function useLabState() {
  const [state, setState] = useState<LabState | null>(null)
  const [live, setLive] = useState(false)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    let stop = false
    const load = () => getJSON<LabState>('/api/state').then(s => { if (!stop) { setState(s); setError(null) } }).catch(e => setError(String(e.message || e)))
    load()
    const es = new EventSource('/api/events')
    es.addEventListener('hello', () => setLive(true))
    es.addEventListener('state', () => load())
    es.onerror = () => setLive(false)
    const slow = setInterval(load, 60_000) // in case events are blocked by a proxy
    return () => { stop = true; es.close(); clearInterval(slow) }
  }, [])
  return { state, live, error }
}

/** Per-game lines of a source: 'showcase' or a run id. Reloads when `version` changes. */
export function useGames(source: string | null, version: number) {
  const [games, setGames] = useState<GameLine[] | null>(null)
  useEffect(() => {
    if (!source) { setGames(null); return }
    let stop = false
    const url = source === 'showcase' ? '/api/showcase' : `/api/runs/${source}/games`
    getJSON<GameLine[] | Showcase>(url)
      .then(r => { if (!stop) setGames(Array.isArray(r) ? r : r.games ?? []) })
      .catch(() => { if (!stop) setGames([]) })
    return () => { stop = true }
  }, [source, version])
  return games
}

export function useReplay(source: string | null, game: number | null) {
  const [replay, setReplay] = useState<Replay | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  useEffect(() => {
    if (!source || game == null) { setReplay(null); return }
    let stop = false
    setLoading(true)
    setError(null)
    const q = source === 'showcase' ? `showcase=1&game=${game}` : `run=${source}&game=${game}`
    getJSON<Replay>(`/api/replay?${q}`)
      .then(r => { if (!stop) setReplay(r) })
      .catch(e => { if (!stop) setError(String(e.message || e)) })
      .finally(() => { if (!stop) setLoading(false) })
    return () => { stop = true }
  }, [source, game])
  return { replay, error, loading }
}
