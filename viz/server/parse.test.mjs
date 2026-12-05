// node --test viz/server/parse.test.mjs  (also run by tests/test_viz.py in the lab check)
import assert from 'node:assert/strict'
import test from 'node:test'
import { parseLog } from './parse.mjs'
import { splitArgs } from './sim.mjs'

const LEAGUE = `[gorun] league --lineup spice:1+whale:3 --games 2 --game-lines 2
2 games in 0.4s on 4 workers (5 games/s)
settings: 60 ticks x 2000 ms, auction SEQUENTIAL 10 s rounds, game length told: false, map visible: false, latency 20-120 ms + jitter 10, clock skew ±10 ms

strategy                          n      score     ±95%   rank   win%   dnq%  stores  auction  rating vs best
spice                             2     273823    36793   4.75    0.0    0.0    2.00    13550    3.23    0.62
whale                             6     312381    11111   3.00   50.0   16.7    1.75    64854    3.18    1.01

LAB_METRIC net_worth=273823
LAB_METRIC rank=4.750
LAB_GAME {"g":0,"seed":1,"map":"finals40-01","t":60,"replay":"league --lineup=spice:1,whale:3 --seed 1 --only 0","h":[{"s":"spice","sc":1,"r":1,"st":2,"a":5,"rv":9,"rt":3.2,"c":[0,1]}],"au":[[1,0,500]],"ct":[1,60]}
LAB_GAME {"g":1,"seed":2,"map":"finals40-02","t":60,"replay":"x","h":[],"au":[]}

per suite map, for us (vs best = our score / best other house's; field = mean of the others)
map                     n          us       field vsbest   rank   win%   dnq% stores rating   auction
finals40-01             1      300000      200000   0.57   3.70   20.0    0.0   2.00   4.78     83728
#finals40               2      300000      200000   0.57   3.70   20.0    0.0   2.00   4.78     83728
ALL                     2      300000      200000   0.57   3.70   20.0    0.0   2.00   4.78     83728
`

test('league log: table, settings, per-map rows, games, metrics', () => {
  const r = parseLog(LEAGUE)
  assert.equal(r.tables.length, 1)
  const t = r.tables[0]
  assert.equal(t.rows.length, 2)
  const { dnq, ...rest } = t.rows[1]
  assert.ok(Math.abs(dnq - 0.167) < 1e-9)
  assert.deepEqual(rest, { strategy: 'whale', n: 6, score: 312381, ci: 11111, rank: 3, win: 0.5, stores: 1.75, auction: 64854, rating: 3.18, vsBest: 1.01 })
  assert.equal(t.settings.ticks, 60)
  assert.equal(t.settings.ticksTold, false)
  assert.equal(t.run.games, 2)
  assert.equal(t.perMap.length, 3)
  assert.equal(t.perMap[0].map, 'finals40-01')
  assert.equal(r.games.length, 2)
  assert.equal(r.games[0].h[0].c.length, 2)
  assert.equal(r.metrics.net_worth, 273823)
  assert.equal(r.command, 'league --lineup spice:1+whale:3 --games 2 --game-lines 2')
  assert.equal(r.tune, null)
})

const TUNE = `space: 19 dims from tune/space-spice.json; base params/default.json; 16 workers
mixed15/finals/T500       11.8%     2    43  spice:1+vanilla-gemini-v2:2 · finals40 preset=finals ticks=[500]
gen  0  base  obj 0.4814  ratio 0.635  cvar10 0.123  dnq 0.000  win 0.062  rank 6.56  score 1331866  (3s)
gen  1  top   obj 0.5000  ratio 0.640  cvar10 0.130  dnq 0.000  win 0.070  rank 6.10  score 1400000  best 0.5000  (10s)
BEST_SO_FAR {"alpha":0.5,"cancelLast":true}

held-out  base obj 0.4800  ratio 0.630  cvar10 0.120  dnq 0.000  win 0.060  rank 6.50  score 1300000
          best obj 0.4900  ratio 0.640  cvar10 0.125  dnq 0.000  win 0.065  rank 6.40  score 1350000
TUNED_PARAMS {"alpha":0.5,"cancelLast":true}
`

test('tune log: generations, best params, held-out, rooms', () => {
  const r = parseLog(TUNE)
  assert.equal(r.tune.gens.length, 2)
  assert.equal(r.tune.gens[1].best, 0.5)
  assert.equal(r.tune.gens[0].kind, 'base')
  assert.deepEqual(r.tune.best[0], { gen: 1, params: { alpha: 0.5, cancelLast: true } })
  assert.equal(r.tune.heldout.base.obj, 0.48)
  assert.equal(r.tune.heldout.best.rank, 6.4)
  assert.equal(r.tune.rooms.length, 1)
  assert.equal(r.tune.rooms[0].ticks, '500')
  assert.deepEqual(r.tune.tuned, { alpha: 0.5, cancelLast: true })
})

test('replay command lines split like a shell', () => {
  assert.deepEqual(splitArgs("league --lineup=spice:1,whale:3 --set='a b' --only 7"), ['league', '--lineup=spice:1,whale:3', '--set=a b', '--only', '7'])
  assert.deepEqual(splitArgs("x 'it'\\''s'"), ['x', "it's"])
})

test('showcaseRooms: every strategy plays, anchors in every room, rooms of 20, us first', async () => {
  const { showcaseRooms, SHOWCASE_ANCHORS } = await import('./sim.mjs')
  const others = Array.from({ length: 29 }, (_, i) => `bot${String(i).padStart(2, '0')}`)
  const names = [...others, ...SHOWCASE_ANCHORS].reverse()
  const rooms = showcaseRooms(names)
  assert.equal(rooms.length, 3)
  const seen = new Set()
  for (const lineup of rooms) {
    const entries = lineup.split('+').map(e => e.replace(/:1$/, ''))
    assert.equal(entries.length, 20)
    assert.equal(new Set(entries).size, 20, 'no strategy twice in a room')
    assert.equal(entries[0], 'spice')
    for (const a of SHOWCASE_ANCHORS) assert.ok(entries.includes(a), `${a} in every room`)
    entries.forEach(e => seen.add(e))
  }
  assert.equal(seen.size, names.length, 'every strategy plays')
  // few strategies: one room with all of them
  assert.deepEqual(showcaseRooms(['whale', 'spice', 'sniper']), ['spice:1+sniper:1+whale:1'])
  // anchors missing from the build are skipped
  assert.equal(showcaseRooms(['a', 'b'], { size: 20 })[0], 'a:1+b:1')
})
