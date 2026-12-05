// Shapes of viz/server's JSON (see server/parse.mjs and server/sim.mjs).

export interface StratRow {
  strategy: string; n: number; score: number; ci: number; rank: number; win: number; dnq: number
  stores: number; auction: number; rating: number; vsBest: number
}
export interface MapRow {
  map: string; n: number; us: number; field: number; vsBest: number; rank: number; win: number; dnq: number
  stores: number; rating: number; auction: number
}
export interface Settings { ticks: number; tickMs: number; auction: string; roundS: number; ticksTold: boolean; mapVisible: boolean }
export interface Table { settings: Settings | null; run: { games: number; seconds: number; workers: number } | null; rows: StratRow[]; perMap: MapRow[] }

export interface TuneGen { gen: number; kind: 'base' | 'top'; obj: number; ratio: number; cvar10: number; dnq: number; win: number; rank: number; score: number; best: number | null; seconds: number }
export interface TuneRes { obj: number; ratio: number; cvar10: number; dnq: number; win: number; rank: number; score: number }
export interface Tune {
  gens: TuneGen[]; best: { gen: number; params: Record<string, number | boolean> }[]
  heldout: Partial<Record<'base' | 'best' | 'mean' | 'eval', TuneRes>>
  rooms: { name: string; share: number; train: number; held: number; lineup: string; maps: string; preset: string; ticks: string }[]
  tuned: Record<string, number | boolean> | null; space: string | null
}

export interface Run {
  id: number; card: number; type: string; status: string; params: Record<string, string>; metrics: Record<string, number>
  submitter: string; worker: string; commit: string; branch: string; cmd: string
  created: number; started: number | null; ended: number | null; submission: number
  tables?: Table[]; tune?: Tune | null; command?: string | null; gameCount?: number
}
export interface Card { id: number; title: string; status: string; proposer: string; taker: string | null; merge: string; updated: number; branch: string }

export interface ShowcaseRoom { room: number; lineup: string }
export interface Showcase { status: 'idle' | 'running' | 'done' | 'failed'; label: string; error: string | null; started: number | null; ended?: number; commit?: string; gameCount?: number; tables: Table[]; combined?: Table | null; rooms?: ShowcaseRoom[]; games?: GameLine[] }

export interface LabState {
  status: { connected: boolean; lastPoll: number | null; error: string | null; server: string | null }
  cards: Card[]; runs: Run[]; version: number; head: string; showcase: Showcase
}

/** One game from league --game-lines. */
export interface GameLine {
  g: number; seed: number; map: string; t: number; replay: string; room?: number
  h: { s: string; sc: number; r: number; d?: boolean; st: number; a: number; rv: number; rt: number; c?: number[] }[]
  au: [number, number, number][] // [zones, winner house index or -1, price]
  ct?: number[]
}

export interface StoreResult {
  name: string; zones: number; shelf: number; customers: number; paid: number; supply: number; revenue: number
  endRefund: number; stockValue: number; endStock: number; profit: number; sold: number; willing: number; pool: number
  delivered: number; overflow: number; deliveryValue: number; stockoutTicks: number; zeroDemandTicks: number; soldTicks: number
  rating: number; leaderRating: number
}
export interface Telemetry {
  auctionSpend: number; contractSpend: number; refunds: number; cancelPenalty: number; expiredInQueue: number; delivered: number
  overflow: number; sold: number; willing: number; stockoutTicks: number; zeroDemandTicks: number; freeUnits: number
  queuedTicks: number; deliveryValue: number; rejected: number; panics: number; finalRating: number
}
export interface ReplayGame {
  game: number; seed: number; map: string; replay: string; ticks: number
  config: Record<string, number | string | boolean>
  wholesale: number; minPrice: number; reservation: number
  stores: { name: string; shelf: number }[]
  zones: { name: string; population: number; stores: string[] }[]
  houses: { name: string; strategy: string; score: number; rank: number; dnq: boolean; balance: number; revenue: number; stockValue: number; refundValue: number; stores: number; telemetry: Telemetry; storeResults: StoreResult[] }[]
  rounds: { store: string; zones: number; winner?: string; price: number; bids: number }[]
  trace: { tick: number[]; balance: number[][]; score: number[][]; rating: number[][]; stock: number[][] }
}
export interface Replay { exact: boolean; note: string | null; game: ReplayGame }
