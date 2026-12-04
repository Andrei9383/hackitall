# Map suite

We are scored on **3 maps we have never seen** (all different from Default, one per round). Tuning on one map
over-fits it. The map suite has 44 named maps that together cover every way a map can differ.
A bot change is judged on all of them, and the per-map table shows **where** it breaks, not only the mean.
Card #29. Co-designed with andrei/neon (`bridge-pump`, `one-drill-scarce`, `mixed-density`, the dead-store fix).

- Code: `bot/internal/mapgen/suite.go` (`Suite()`, `BuildSpec`, `Validate` = the server's upload rules, `Describe`).
- Files: `bot/maps/suite/<name>.json` (simulator, `core.MapDef`) and `<name>.zip` (server upload), variant 1.
  `tests/test_suite.py` checks that they match the generator and that a real server accepts every ZIP.
- Each map is a recipe plus a variant number: `Build(variant)` gives as many random instances as wanted.
  Never tune on variant 1 alone.

## Use it

```sh
cd bot
go run ./cmd/mapgen --suite list                         # the catalogue with numbers (below)
go run ./cmd/league --lineup spice:1,vanilla-opus-v2:5,vanilla-gemini-v2:5,baseline:3,whale:2,sniper:2,filler:2 \
   --suite all --games 440 --ticks 100                   # 10 variants of each map; per-map table for "us"
go run ./cmd/league --lineup spice:1,baseline:19 --suite likely,trap --games 200   # tags and names mix
go run ./cmd/mapgen --suite hub,supply --variant 4 --dir /tmp/v4   # other instances as files
```

On the real engine (arena): `lab submit <card> --run sim --grid seed=1..4 --grid map=bot/maps/suite/org-20.zip,bot/maps/suite/scarce.zip`.

The two kinds of tool answer different questions. The **league** (fast sim) shows which maps break a strategy.
The **arena** (real engine) confirms one finding on one map. Scores of different maps are not comparable
(`penny` makes 100k, `big-numbers` makes 70M), so compare suite runs by `vs best` (our score / best other
house), rank, win% and the per-map rows. The league prints `LAB_METRIC suite_vs_best`, `likely_vs_best`,
`suite_rank` and `suite_worst_vs_best` for `lab top --metric …`.

Game settings (ticks, max stores, balance, demand parameters) are separate from the map: cross them with
`--ticks` and `--set` (e.g. `--set auctionMaxStoresPerTeam=1`), or use `--scenarios` for random settings.

## Tags

- **likely**: the organizers' generator (`generation.json`: 3 stores and 335 people per player, ~4 stores per
  zone, 79/21 % one/two-zone stores, 7 drills at 22 ± 20 %, capacity 1.13 × pop × 1.66, shelf ≈ zone
  population as on Default) for 8–30 players. The finals most likely look like these. `org-8` with a
  20-house room is the case where they reuse the 8-player settings.
- **scale**: houses vs stores, from 4 stores to 240.
- **supply**: drill capacity (9 % to 4×), structure (1 drill, 60 drills, cheap pebble, two tiers), price level (1–3, ~400).
- **topology**: who serves whom: overlap, hubs, duopolies, monopolies, islands, one mega-zone, junk stores.
- **shelf**: shelf sizes not in line with demand.
- **trap**: a map where a natural assumption loses money (see below).
- **robust**: names and numbers that break naive code.

## Engine facts the suite is built on (checked in the Java code)

- **Reservation price = k × the plain average of drill prices** (`SimulationEngine.simulateShopping`:
  `averagingDouble(Supplier::getPricePerUnit)`), not weighted by capacity. A few tiny cheap drills pull the price
  ceiling down below the big drills' cost (`avg-trap-low`: ceiling ≈ 46 against big drills at 40). A few tiny
  expensive ones push it up 2–3× (`avg-trap-high`).
- **A store that serves no zone is not in the game** (`GameService.resolveMapStores` builds the auction from
  zone members only; found by andrei/neon). Worthless stores must therefore sit in zones with population 0
  (`dead-weight`, `hidden-junk`). Their zone's population is readable in `/game/state`.
- **Names collide across every map on a server** (`MapUploadService.uniqueNames`): a competition map uploaded to a
  server that already holds Default gets `"<name> 2"`. Match nothing by remembered names (`org-20-renamed`).
- The server accepts monopoly zones, zones with population 0, stores in 3+ zones, and 1-unit shelves or
  drills. The organizers' generator avoids monopolies; a hand-made map need not.
- With the organizers' settings the drills supply 1.25× the demand at price 0. Only part of that demand buys
  at a normal price (willing demand falls linearly to 0 at the reservation price), so `likely` maps have a
  supply surplus. `scarce` (0.33×) and `starved` (0.11×) are the real shortages.

## Catalogue

| map | tags | what it is | what it tests |
|---|---|---|---|
| `org-8` | likely | organizers' generator for 8 players: Default-sized (24 stores) but a new draw | a 20-house room on a map made for 8: 24 stores, max 2 each, so the auction is a fight; DNQ risk |
| `org-12` | likely | organizers' generator, 12 players (36 stores) | moderate store scarcity |
| `org-16` | likely | organizers' generator, 16 players (48 stores) | slightly scarce stores |
| `org-20` | likely | organizers' generator, 20 players (60 stores, ~15 zones, 6,700 people) | the most likely final: one map per house count |
| `org-24` | likely | organizers' generator, 24 players (72 stores) | some stores stay cheap or unsold |
| `org-30` | likely | organizers' generator, 30 players (90 stores) | plenty of stores: picking well beats paying more |
| `org-20-renamed` | likely, robust | org-20 with names as a server that already holds Default would rename them ("X 2", Default's own names) | name collisions are renamed on upload: never match stores/zones/drills by a remembered name |
| `org-20-tight` | likely, topology | organizers' generator with 3 stores per zone and 30 % two-zone stores | fewer rivals per zone, more shared shelves |
| `crowded` | scale | 12 stores, ~4 zones, 6,700 people, for a room of 20 | most houses get nothing: DNQ avoidance, bidding wars, 8+ houses with 100k and no store |
| `tiny` | scale | 4 stores, 2 zones, 1 drill | extreme scarcity: 16 of 20 houses DNQ; a bot that waits to snipe may never win |
| `sparse` | scale | 120 stores, 30 zones, 13,400 people, 10 drills | stores go for the minimum bid; store choice matters more than price; long auction (120 rounds) |
| `huge` | scale | 240 stores, 60 zones, 26,800 people, 30 drills | performance: bot loops over stores, zones, drills every tick; long auction |
| `scarce` | supply | org-20 with drills at 27 % of the organizers' capacity (≈ a third of the demand at price 0, about what is willing at a normal price) | queue fights: offer premiums, all-or-nothing activation, stockouts and rating |
| `starved` | supply | org-20 with drills at 9 % of the organizers' capacity | most stores never get stock; prepaid contracts that never activate; cancel/refund logic |
| `glut` | supply | org-20 with 4× the capacity | no queues: the game is pricing and shelves; overflow destruction if over-ordering |
| `one-drill` | supply | org-20 with a single drill (organizers' capacity) | every house in one queue: offered price decides everything; no drill choice |
| `one-drill-scarce` | supply, trap | org-20 with a single drill at 44 % of the organizers' capacity | single all-or-nothing queue that cannot serve everyone: offer escalation, 1-unit pebble blockers, queued money expiring (andrei/neon) |
| `many-small-drills` | supply | org-20 with 60 small drills | orders must be split over many drills; 256 live-contract limit; per-drill loops |
| `cheap-pebble` | supply | org-20 drills plus one drill at ~40 % of the price with tiny capacity | everyone rushes the cheap drill at tick 0; collisions, queued money expiring |
| `avg-trap-low` | supply, trap | six tiny drills at 6–10 and two big drills at 40: the reservation price uses the PLAIN average of drill prices | reservation k×avg ≈ 3×16 = 48, barely above the big drills' 40: once the cheap capacity is gone, selling is break-even or a loss |
| `avg-trap-high` | supply, trap | normal drills plus two tiny drills at 150: the plain average jumps, so the reservation price is ~3× the usual | customers accept very high prices: a bot that caps prices from the cheapest drill leaves money on the table |
| `two-tier` | supply | one cheap drill with a quarter of the capacity, three expensive ones (×1.8) with the rest | who gets the cheap drill wins; renewal overlap and offer premiums on a contested drill |
| `wide-spread` | supply | 9 drills priced 5 to 60 | cost ranking, which drills are worth using at all |
| `flat-prices` | supply | 7 drills all priced exactly 22 | ties everywhere: equal offers have no documented queue order; drill choice by capacity only |
| `penny` | supply, robust | org-20 with drill prices 1–3 | integer rounding: reservation ~6, margins of 1–2 credits, price steps of 1 are 20 % |
| `rich` | supply | org-20 with drill prices ~400 | contracts cost 18× more: 100k buys little stock, auction spend vs working capital, cash-limited ordering |
| `no-overlap` | topology | org-20, every store in exactly one zone | no shared shelves |
| `heavy-overlap` | topology | org-20 with 30 % one-zone, 40 % two-zone, 30 % three-zone stores | shelf shared by several zones, one price and rating for all of them; zone value of multi-zone stores |
| `hub` | topology | org-20 plus two hub stores that serve every zone | a super-store worth far more than the rest: does the bot value it right, and outbid for it? |
| `duopolies` | topology | every zone has exactly 2 stores, every store 1 zone (60 stores, 30 zones) | head-to-head pricing in every zone, rating war with one rival |
| `monopolies` | topology | half the zones have a single store (organizers' generator forbids it; the server accepts it) | a monopoly store's rating has no price term (needs ≥ 2 sellers): price at the monopoly optimum |
| `islands` | topology | every store is alone in its own zone (60 zones) | no competition after the auction: pure monopoly pricing; store value = its zone's population |
| `mega-zone` | topology | one zone with all 40 stores | every owned store competes with every other; zone average price is the whole market |
| `skewed-pop` | topology | org-20 where one zone holds ~half the population | store values differ 10×: the auction must price by zone population, not uniformly |
| `dead-weight` | topology, trap | org-20 plus 6 junk stores (only in zones with population 0) and 3 empty zones among the normal ones | stores worth nothing (no customers ever) or less than they look (a two-zone store whose second zone is empty): never bid on them, never stock them |
| `hidden-junk` | topology, trap | org-12 plus 24 junk stores in zones with population 0 (40 % of the auction is worthless) | the round's zoneNames name a zone whose population is 0 (readable from /game/state): never pay for it; under DNQ pressure a 1-credit junk store does classify you |
| `bridge-pump` | topology, trap | 4 rich core zones (4 stores each) and 8 small feeder zones (2 stores each, ~1:5 population); each feeder shares one bridge store with a core zone | cross-zone rating pump (rating is per store, shared by its zones; the zone average counts stores, not houses): feeder pricing moves the bridge store's rating in the core zone (andrei/neon, I15) |
| `mixed-density` | topology | zones of very different sizes: 2, 3, 6, 8 and 12 stores, population not in proportion | rivals per zone vary 2–12: per-zone competition estimates, store value = population / rivals (andrei/neon) |
| `tiny-shelves` | shelf | org-20 with shelves of ~0.4 ticks of demand (min 10) | stock overflow is destroyed: deliveries must fit the shelf every tick; stockouts → rating |
| `huge-shelves` | shelf | org-20 with shelves of ~15 ticks of demand | stockpiling is possible: end-of-game stock valued at the cheapest drill price |
| `inverse-shelves` | shelf, trap | org-20 where small stores have big shelves and big stores small ones | shelf size is not a proxy for store value |
| `odd-names` | robust | org-12 with unicode, quotes, YAML-special characters, numbers and 100-char names | parsing and name handling (JSON, logs, maps keyed by name) |
| `big-numbers` | robust | org-8 scaled up: 2.7 million people, shelves 100k+, capacities millions | overflow and float precision in demand, money and quantities; quantities beyond int32 in bot maths |
| `minimal` | robust | org-8 shrunk: 8–20 people per zone, shelf ≥ 1, drill capacities of a few units | rounding to zero: zero customers, zero willing demand, 1-unit orders |

## Numbers (variant 1)

`cap/d` = drill capacity / demand at price 0. `avg×3` = the reservation price at k = 3. `multi` = stores in 2+ zones. `mono` = zones with one store. `dead` = stores with no customers.

```
map                tags             zones stores  drl  people capacity cap/d     price   avg×3 multi  mono  dead     shelves
org-8              likely               7     24    7    2680     5027  1.25   18–24        62     5     0     0   250–590  
org-12             likely              11     36    7    4020     7539  1.25   18–26        66     8     0     0   230–520  
org-16             likely              15     48    7    5360    10055  1.25   18–26        66    10     0     0   250–480  
org-20             likely              18     60    7    6700    12569  1.25   18–25        65    13     0     0   240–550  
org-24             likely              22     72    7    8040    15080  1.25   21–25        69    15     0     0   220–520  
org-30             likely              27     90    7   10050    18851  1.25   18–26        61    19     0     0   210–530  
org-20-renamed     likely,robust       18     60    7    6700    12567  1.25   18–26        64    13     0     0   210–480  
org-20-tight       likely,topology     26     60    7    6700    12569  1.25   18–26        68    18     0     0   150–360  
crowded            scale                4     12    7    6700    12568  1.25   18–26        62     3     0     0  1190–2250 
tiny               scale                2      4    1    1200     2251  1.25   22–22        66     0     0     0   550–650  
sparse             scale               36    120   10   13400    25136  1.25   18–26        65    25     0     0   240–580  
huge               scale               73    240   30   26800    50273  1.25   17–27        66    50     0     0   210–520  
scarce             supply              18     60    7    6700     3336  0.33   18–26        64    13     0     0   260–560  
starved            supply              18     60    7    6700     1111  0.11   18–24        63    13     0     0   240–520  
glut               supply              18     60    7    6700    50050  4.98   20–26        70    13     0     0   230–540  
one-drill          supply              18     60    1    6700    12568  1.25   22–22        66    13     0     0   230–530  
one-drill-scarce   supply,trap         18     60    1    6700     5561  0.55   22–22        66    13     0     0   250–600  
many-small-drills  supply              18     60   60    6700    12577  1.25   18–26        66    13     0     0   220–490  
cheap-pebble       supply              18     60    8    6700    12567  1.25    9–25        60    13     0     0   250–540  
avg-trap-low       supply,trap         18     60    8    6700    12566  1.25    7–42        47    13     0     0   220–500  
avg-trap-high      supply,trap         18     60    9    6700    12567  1.25   20–157      150    13     0     0   240–490  
two-tier           supply              18     60    4    6700    12568  1.25   15–32        81    13     0     0   240–560  
wide-spread        supply              18     60    9    6700    12568  1.25   25–48       113    13     0     0   250–540  
flat-prices        supply              18     60    7    6700    12565  1.25   22–22        66    13     0     0   250–520  
penny              supply,robust       18     60    7    6700    12567  1.25    1–3          6    13     0     0   240–540  
rich               supply              18     60    7    6700    12568  1.25  345–435     1215    13     0     0   240–540  
no-overlap         topology            15     60    7    6700    12569  1.25   20–26        69     0     0     0   280–670  
heavy-overlap      topology            30     60    7    6700    12569  1.25   18–25        64    42     0     0   140–300  
hub                topology            18     62    7    6700    12567  1.25   18–26        63    15     0     0   240–1500 
duopolies          topology            30     60    7    6700    12567  1.25   20–25        67     0     0     0   140–330  
monopolies         topology            40     60    7    6700    12568  1.25   20–25        68     0    20     0   100–240  
islands            topology            60     60    7    6700    12568  1.25   18–26        68     0    60     0    67–160  
mega-zone          topology             1     40    7    6700    12568  1.25   18–26        66     0     0     0   570–600  
skewed-pop         topology            18     60    7    6700    12567  1.25   18–26        69    13     0     0   140–2330 
dead-weight        topology,trap       24     66    7    6700    12568  1.25   19–26        68    13     0    13   230–500  
hidden-junk        topology,trap       18     60    7    4020     7540  1.25   18–22        61     8     0    24   260–550  
bridge-pump        topology,trap       12     32    7    6955    13047  1.25   19–25        66     8     0     0   200–1420 
mixed-density      topology            10     52    7    8998    16881  1.25   23–26        74     8     0     0   380–1460 
tiny-shelves       shelf               18     60    7    6700    12569  1.25   18–26        69    13     0     0    33–150  
huge-shelves       shelf               18     60    7    6700    12567  1.25   18–25        67    13     0     0  1080–5680 
inverse-shelves    shelf,trap          18     60    7    6700    12569  1.25   21–24        69    13     0     0   190–1060 
odd-names          robust              11     36    7    4020     7541  1.25   20–25        68     8     0     0   260–520  
big-numbers        robust               7     24    7 2680000  5027144  1.25   18–25        63     5     0     0 293430–497780
minimal            robust               7     24    7     100      187  1.25   18–24        65     5     0     0    11–18   
```
