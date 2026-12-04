# The Spice Rush — competitor slides (English text)

Text of `spicerush/docs/slides-competitors.html` (the organizers' Friday kickoff deck, HackITall 2026), English only,
one section per slide, including the speaker notes and diagram labels. Open the HTML in a browser for the visuals.

---

<!-- slide 1 -->
HackITall 2026 · Introduction

Friday kickoff

## Build a house that trades for itself.

A spice-trading outpost in the desert basin

THE SPICE RUSH

~20 houses · autonomous bots · three final rounds

Build a house that trades for itself.

Each team builds an autonomous bot that manages a spice-trading house. The bot bids for outposts, contracts supply and sets prices. The standings sum the net worth earned across three rounds.

---

<!-- slide 2 -->
HackITall 2026 · Contents

Contents

### The competition challenge.

01Raise Your HouseLocal server, reference bot and your team’s bot.03–06

02Face the SandsMaps, game phases and local testing.07–11

03Master the SpiceBudget, contracts, capacity, sales and scoring.12–22

04Enter the WarThe shared server, three scored rounds and the top-7 pitches.23–27

05Weigh Your FortuneShared inventory, refunds and a worked example.28–31

The competition challenge.

Teams receive the local server, reference bot, manual and console. They build an autonomous bot, test it locally and connect it to the shared server for three scored rounds.

---

<!-- slide 3 -->
01 · Challenge and materials

01

### Raise Your House

Raise Your House

Local server, reference bot and your team’s bot.

---

<!-- slide 4 -->
01 · Challenge and materials

The world · The Spice Rush

### An unforgiving desert planet.

One rare spice.
Many rival houses.

Outposts. Supply.
The tribes’ trust.

Rare spice at the heart of the desert economy

Thrive and your influence grows. Hesitate and rivals take your place.

An unforgiving desert planet.

Set the scene before introducing the map or the rules. On an unforgiving desert planet, the economy revolves around one rare spice. Drills extract it, outposts trade it, and tribes buy it. Each competing team represents a rival house seeking outposts, a share of the limited supply, and the trust of the tribes. A successful house grows its reputation; rivals are always competing for the same buyers. This is the story behind the economic competition, not a separate set of weather or combat mechanics.

---

<!-- slide 5 -->
01 · Challenge and materials

Your starting materials

### You receive a complete practice environment.

What teams receive for development
Local server, test map, reference bot, documentation and console.
The game server

Run it on your laptop.

Includes the Default map

for local testing.

The reference bot

Plays a complete game.

Example code, a sparring

partner and a starting point.

Manual + console

Rules and API documentation.

Map, live state and a log

of requests and responses.

LOCAL · Demo API keys included for testing.

COMPETITION · Organizers provide the server URL and your team API key.

In a match, your house starts with cash. Outposts are won at auction.

You receive a complete practice environment.

The manual specifies two components supplied to teams: the server code, running the same rules locally as in the competition, and a reference bot with a simple strategy. Use the bot as an integration example, a sparring partner or a starting point for your own code. The project includes the Default map, documentation and a browser console for exploring the API.

Use the README demo keys locally. Competition teams are pre-registered by the organizers, who provide their identity, API key and shared server URL. Development materials are distinct from in-game resources: a house starts a match with the configured cash budget; its bot must win outposts, then contract spice and set prices.

---

<!-- slide 6 -->
01 · Challenge and materials

What the team builds

### You build your house’s autonomous bot.

An autonomous bot exchanges observations and decisions with the server

YOUR LAPTOP

GAME SERVER

Observe: phase · stock · trade

Act: bids · contracts · prices

Observe → decide → act

Refresh state after reconnecting

The bot bids, contracts spice and sets prices without intervention during a round.

You build your house’s autonomous bot.

The team’s deliverable is a program implementing its house strategy. The server, simulation and console are already supplied. Teams may build on the reference bot or write their own implementation. The program runs on the team laptop, authenticates, reads the map and current phase, makes decisions automatically and reconnects after a connection loss. First milestone: one complete match from lobby to final score.

REST reads: GET /teams/me, GET /game/state, GET /suppliers. Actions: POST /auction/bid, POST /contracts, DELETE /contracts/{id}, PUT /stores/{id}/pricing. Live events arrive through GET /stream (SSE). Send X-Api-Key in both REST and SSE requests. On reconnection refresh state and reconcile contracts; an uncertain write may already have succeeded. Handle authentication failures, conflicts and throttling, including Retry-After. Public API identifiers stay team/store/supplier and PRODUCE/STANDARD.

---

<!-- slide 7 -->
02 · Your first local match

02

### Face the Sands

Face the Sands

Maps, game phases and local testing.

---

<!-- slide 8 -->
02 · Your first local match

Reading the map

### The map defines demand and supply.

What a game map defines
Two tribes share an outpost. The map defines populations, outpost membership, storage and drills.
TRIBE A · 120

TRIBE B · 80

One outpost · two tribes

Schematic example · illustrative populations

Tribes (zones)

Populations and the outposts

that serve them.

Outposts

Access to one or more tribes;

limited storage capacity.

Drills

Spice cost and supply capacity

shared across all houses.

Read the map before bidding: each outpost has different potential.

Shared-stock example

The map defines demand and supply.

A map is the economic configuration of the world: tribes (zones and populations), outposts (zone membership and storage capacity) and drills (cost and capacity). The circles represent tribes; the outpost in their intersection serves both. The illustrated populations are not announced competition values.

Several outposts can compete for buyers from the same tribe. An outpost serving multiple tribes shares one inventory across them. Drawn positions and distances do not introduce transport, movement or distance costs; configured membership determines access to tribes. Drills are shared resources and are not tied to a tribe by proximity in the drawing.

---

<!-- slide 9 -->
02 · Your first local match

From practice to competition

### Your bot must adapt to the map it receives.

Practice and competition maps may differ
Two schematic maps show that the number and relationships of tribes and outposts may vary.
PRACTICE · DEFAULT

COMPETITION · SELECTED MAP

Included with the local server.

Repeat matches and measure strategy.

Organizers choose the configuration.

It is not known in advance.

Same

rules

Illustrative layouts · the competition configuration may differ.

Tribes, populations, outposts, storage and drills may change.

Discover IDs, populations, capacities and suppliers through the API.

Your bot must adapt to the map it receives.

Default is the test map bundled with the local server. Organizers may select another competition map with different zones, populations, outpost counts, capacities and suppliers. The competition configuration is not known in advance. Both drawings are explanatory schematics, not a reproduction of Default or a reveal of the final map.

Read the active world when connecting and after a game reset: GET /game/state for zones, outposts and settings; GET /stores/{id} for details and storage capacity; GET /suppliers for drills and capacities. Read auctionSettings too. Do not hardcode local names, IDs, populations or capacities. Before the auction, evaluate the accessible demand and actual limits of the map received.

---

<!-- slide 10 -->
02 · Your first local match

A complete match

### The server moves the world through four phases.

Four match phases

LOBBY

Connect

AUCTION

Win outposts

PLAYING

Trade autonomously

FINISHED

Record the score

automatic

After the auctions close, trading starts automatically.

The server moves the world through four phases.

In LOBBY, identify with the house key and open the event stream. The organizer starts AUCTION. Read current round IDs, deadlines, bid rules and configurable limits. Once every auction round closes, the server automatically enters PLAYING. Bots act autonomously throughout a live round. FINISHED records the result. Read the phase on startup and after reconnection rather than relying on a local timer.

---

<!-- slide 11 -->
02 · Your first local match

Local testing

### Run one local match from start to finish.

Local practice screen with three areas to inspect

1

Your house

2

Owned outposts

3

Stock + price

Watch the bot turn supply decisions into stock, sales, and cash.

Run one local match from start to finish.

Install Java 25 and Maven 3.9+. From game-server run: mvn spring-boot:run -Dspring-boot.run.profiles=localOpen http://localhost:8080/admin/dashboard.html with the local admin secret from the README. Create a game with the Default map and demo houses, then publish it. From the repository root run: cd playbot
go run ./cmd/bot --api-key alpha-key-0000000100000000000000Once bots are identified and connected, start the auction. Use the house console to inspect owned outposts, stock, prices, contracts and the request log. The screenshot is a real local practice match.

---

<!-- slide 12 -->
03 · Economy and scoring

03

### Master the Spice

Master the Spice

Budget, contracts, capacity, sales and scoring.

---

<!-- slide 13 -->
03 · Economy and scoring

The economic loop

### Turn spice into the wealth of your house.

Spice and money move in opposite directions

DRILLS

Finite supply

YOUR OUTPOST

Stock + selling price

TRIBES

Demand + revenue

spice

spice

prepayment

sales income

Your bot makes the decisions

Supply, storage, sales: your bot must keep the whole loop working.

Turn spice into the wealth of your house.

Trace the amber arrows from drill to outpost to tribe. Then trace the green arrows backward: buyer sales credit cash; supply contracts spend cash upfront. Buying spice alone creates no sales. An owned outpost, an active supply contract, stock, and a suitable selling price work together. API names remain team, supplier, store and zone; spice is PRODUCE / STANDARD.

---

<!-- slide 14 -->
03 · Economy and scoring

The economic objective

### Your score is the wealth still in your house.

Components of the net-worth score

AT THE END OF THE ROUND

Cash balance

Current cash

Stock at cost

Reference wholesale cost

Refund value

QUEUED / ACTIVE contracts

+

+

= NET WORTH

The price paid for an outpost is already an expense.

Your bot’s objective: maximize net worth at the end of the round.

Worked example

Your score is the wealth still in your house.

A round’s score is net worth: current cash + stock valued at reference wholesale cost + the current cancellation refund value of QUEUED/ACTIVE contracts. Highest net worth wins. Stock uses the cheapest listed supplier cost for the matching product and quality. Selling prices and contract bids do not revalue stock.

The refund includes the configured penalty. The outpost purchase has already reduced cash, and sales revenue is already included in cash. Competition standings sum the scores of three rounds.

---

<!-- slide 15 -->
03 · Economy and scoring

Three decisions

### Every commitment uses the same budget.

A starting budget split between outposts, contracts and cash

STARTING CASH

100,000

Outpost

5,000

Contracts

15,000

Cash available

80,000

Win a location

Secure future flow

Keep room to react

An expensive outpost leaves less cash for the spice that makes it useful.

Every commitment uses the same budget.

Illustrative allocation of 100,000 credits: 5,000 spent on an outpost, 15,000 committed to contracts, and 80,000 cash remaining. These are allocations, not a recommended strategy. The three choices are auction bid, supply offer/quantity/duration, and selling price. The auction purchase price is spent cash and does not count as an asset in final net worth. A leading auction bid cannot be raised or withdrawn by its current leader. Discover ownership caps, deadlines and cooldown settings from the server.

---

<!-- slide 16 -->
03 · Economy and scoring

Time and working capital

### You pay before the spice arrives.

A prepaid contract waits before it can deliver

10 × 10 × 10 = 1,000

units / tick × offer / unit × duration

SIGN

−1,000

QUEUED

0 delivered

ACTIVE

10 / tick

ENDS

Read endTick

Waiting locks up cash and can shorten the delivery window.

Refund example

You pay before the spice arrives.

The example prepays 10 units per tick × offer 10 × duration 10 ticks = 1,000. QUEUED delivers nothing; ACTIVE consumes drill capacity and delivers on subsequent ticks. In the current implementation, endTick is set from the signing tick, while startTick records activation. Waiting can consume part of the delivery window. Read both values and status; do not assume the full purchased duration will remain after activation. A queued contract can remain waiting until capacity appears or you cancel it.

---

<!-- slide 17 -->
03 · Economy and scoring

The supply bottleneck

### Everyone competes for the same drill.

Queued offers compete for shared drill capacity

100 units / tick

60 already committed

60

30

10

Offer 14 · asks 30

ACTIVATES

Offer 13 · asks 20

WAITS · needs 20 free

Offer 12 · asks 10

ACTIVATES

Offers are considered highest first. The whole quantity must fit.

A higher offer improves queue priority; available capacity still matters.

Everyone competes for the same drill.

The drill supplies at most 100 units per tick; 60 are already allocated. Of the queued offers, 14 credits for 30 units fits, leaving 10 free. The next offer, 13 credits for 20, cannot fit and waits. The offer of 12 credits for 10 then fits. The server considers higher offers first and admits a contract only when its entire quantity fits. All queued contracts have already been paid for. Higher offers do not displace an existing active contract. New activations begin deliveries on a later tick.

---

<!-- slide 18 -->
03 · Economy and scoring

Storage and waste

### Paid spice can disappear before a sale.

Overflow destroys paid stock before buyers arrive

INCOMING

40

+10

STORAGE LIMIT 100

90 → 100 stored

30 lost

Match the delivery rate to free storage and the demand your price attracts.

Paid spice can disappear before a sale.

This snapshot is at the delivery step, before buyers arrive. Capacity is 100, existing stock 90, and the delivery is 40. Only 10 can enter storage; 30 are discarded with no refund, although the contract was paid for all units. Later sales can free space, but cannot recover the discarded delivery. At the other extreme, insufficient stock loses sales and can hurt reputation.

---

<!-- slide 19 -->
03 · Economy and scoring

Reputation and trade

### Reputation earns your share of the tribe.

Reputation divides the tribe proportionally

90 buyers

Amber

★★★★

60

Ashfall

★★

30

One person symbol = five buyers

4 : 2 reputation → 60 : 30 buyers

Buyers are split first. Your price then shapes how many buy.

Reputation earns your share of the tribe.

With two owned outposts rated 4 and 2, the first gets two thirds of a 90-buyer tribe: 60 versus 30. One person symbol represents five buyers. This is buyer allocation before price elasticity, demand per buyer and stock limits. A rating is relative to the other owned outposts in that tribe. More houses entering the territory changes the denominator.

---

<!-- slide 20 -->
03 · Economy and scoring

Price and volume

### Move the price. Watch the basin react.

Price changes demand and revenue

Willing demand

0

50

100

Revenue

0

500

1000

0

10

20

30

40

Selling price

Choose a price20
Units sold50

Revenue1,000

Margin on sales500

Example: cost 10 · cap 40
Fixed patronage · enough stock

More per unit can mean fewer sales. Revenue and margin have different peaks.

Move the price. Watch the basin react.

Use the slider. This illustrative single-tick model has demand pool 100, reservation cap 40, cost per unit 10, and enough stock. Demand = round(100 × max(0, 1 − price/40)); revenue = price × units sold; margin on sales = (price − 10) × units sold. Try 10, 20, 25, 30 and 40. The drawn curves are continuous guides; metrics use whole units. Margin here is a teaching measure for the units sold, not the game score or the cash change after signing an entire prepaid contract. Real demand pools, supply offers, caps, storage and reputation vary. This does not establish a universal optimal price.

---

<!-- slide 21 -->
03 · Economy and scoring

The feedback loop

### Today’s service shapes tomorrow’s trade.

Two signals change reputation and next-tick buyer allocation

Tribe share

Demand fulfilled

Relative selling price

Reputation

NEXT TICK

two rating signals

Shortages hurt. Competitive selling prices can help.

Reputation combines fulfilled demand with your price against local actual sales.

Today’s service shapes tomorrow’s trade.

Two signals update reputation once per tick. First, units sold divided by willing demand is compared with the configured fulfillment target; shortages reduce rating. Second, compare the outpost’s price with the local average weighted by actual sales. Below-average selling prices contribute positively and above-average prices negatively. The price signal requires at least two selling outposts in a tribe; unsold listings do not set the average. The new rating changes buyer allocation on the next tick. A high price that attracts little demand is not a stockout if that willing demand is fulfilled.

---

<!-- slide 22 -->
03 · Economy and scoring

Bot decisions

### Every advantage has a cost.

Five game mechanics and the player’s dilemmas
Balance expansion against cash, supply commitments against flexibility, queue priority against margin, immediate profit against future demand, and stock reserves against waste.
GAME MECHANIC

THE PLAYER’S DILEMMA

Outpost

auctions

Expand territory

Keep cash for spice

Prepaid

contracts

Commit to supply

Keep cash flexible

Shared drill

capacity

Pay for priority

Protect your margin

Price +

reputation

Profit now

Future demand

Limited

storage

Keep stock reserves

Avoid excess stock

Your rivals change the value of every decision.

Every advantage has a cost.

Connect each mechanic to a decision the team must encode in its bot.

Outpost auctions: How much territory can I afford without starving the business of cash?
Prepaid contracts: Should I commit money to supply now, or preserve flexibility?
Shared drill capacity: Should I pay more for queue priority, or risk being squeezed out?
Pricing and reputation: Should I take profit now, or build demand for later?
Limited storage: Should I prepare for growth, or avoid losing money on excess inventory?

The balance beams show competing priorities, not numeric scales or universal strategies. A higher supply offer improves priority among queued contracts; it does not displace an active contract or guarantee capacity. A prepaid contract can still wait. Price-based reputation changes depend on local sales comparisons, and actual profit also depends on volume. These dilemmas interact through the same cash balance. Volunteers can use them to explain the mechanics while teams choose their own strategies.

---

<!-- slide 23 -->
04 · The live competition

04

### Enter the War

Enter the War

The shared server, three scored rounds and the pitches.

---

<!-- slide 24 -->
04 · The live competition

The Sunday final

### Your laptop joins one shared arena.

Every laptop connects to one shared production server

PRODUCTION · SUNDAY MORNING

Your bot runs on your laptop

Configure the provided URL + house key

Keep the laptop powered, the bot running, and the event stream connected.

Your laptop joins one shared arena.

The production server URL will be provided Sunday morning. Teams run their bots on their own laptops against that server. Configure the supplied URL and assigned API key; join the lobby, check identification and the live event stream, and discover the current map and effective settings. This is one authoritative shared world for the round. Follow the announced connection and auction times.

---

<!-- slide 25 -->
04 · The live competition

The competition

### Three rounds. One accumulated score.

Three round scores add to the final total

Vermillion

112,000

118,000

130,000

360,000

Ashfall

120,000

110,000

125,000

355,000

Round 1

Round 2

Round 3

Between rounds: edit → test → reconnect

Bots play autonomously during rounds. You may improve them between rounds.

Three rounds. One accumulated score.

The bars show illustrative net-worth results for three rounds, stacked at their actual relative sizes. Vermillion totals 360,000; Ashfall totals 355,000. Record the saved result after each round. Between rounds teams may change code and run local tests, then reconnect the updated bots to the next lobby. Break lengths and precise reconnection times come from the confirmed event schedule.

---

<!-- slide 26 -->
04 · The live competition

The final pitches

### The top 7 houses take the stage.

Final ranking: competition 70% + pitch 30%

COMPETITION RANK

× 0.70

PITCH RANK

× 0.30

FINAL SCORE

70 / 30

Final = 0.70 × comp points + 0.30 × pitch points

Top 7 → points: 100 · 90 · 80 · 70 · 60 · 50 · 40

Only the top 7 houses take the stage. A pitch can move one place; the bot stays the main event.

The top 7 houses pitch; the final score blends competition with pitch.

After the three rounds, the top 7 houses on the competition leaderboard advance to the pitch phase. Each team gets a 10-minute presentation + 5 minutes of Q&A to explain the bot’s strategy and reason us through its ranking. Pitches are scored separately on a rubric (strategy and reasoning, technical depth, results interpretation, Q&A handling); the rubric totals produce the pitch ranking, 1 to 7. Both the competition rank (among the 7 finalists) and the pitch rank map to points on the same ladder: 1st → 100, 2nd → 90, 3rd → 80, 4th → 70, 5th → 60, 6th → 50, 7th → 40. Final score = 0.70 × competition points + 0.30 × pitch points. So one competition place is worth 7 points and one pitch place is worth 3: a clearly stronger pitch (at least 3 ranks better) can overtake a single competition place, but a dominant bot cannot be toppled by one pitch rank. Final-point ties go to the better competition rank. Houses in 8th place and below keep their competition order. Rubric weights and exact thresholds are confirmed by the organizers.

---

<!-- slide 27 -->
04 · The live competition

Your first objective

### Finish a match. Then improve one decision.

Build, measure, compete

FRIDAY

One local match

End to end

WEEKEND

Measure one idea

Improve the bot

SUNDAY

Join production

Three scored rounds

Measure what changed: supply, sales, reputation, and net worth.

Back to contents

Finish a match. Then improve one decision.

On Friday, get the example server and bot through a complete local match. Over the weekend, test one economic idea at a time and compare observations. Log actions and server responses. Ask volunteers for setup, mechanics and troubleshooting support. On Sunday morning switch to the supplied production configuration and prepare for three scored rounds.

---

<!-- slide 28 -->
05 · Worked examples

05

### Weigh Your Fortune

Weigh Your Fortune

Shared inventory, refunds and a worked example.

---

<!-- slide 29 -->
05 · Worked examples

Location economics

### How one inventory serves two tribes.

Two tribes share the same outpost inventory

Demand 20

Demand 40

ONE STOCKPILE

30

10 sold

20 sold

10

20

Limited inventory is split in proportion to demand from both tribes.

Back to the map

How one inventory serves two tribes.

This snapshot assumes willing demand of 20 units from one tribe and 40 from another, but only 30 units in storage. Stock is shared proportionally: 10 units and 20 units are sold. The map determines which outposts serve which tribes. An outpost has one shared inventory and one rating across its territories. Integer rounding uses the server’s allocation rules; the example divides exactly.

---

<!-- slide 30 -->
05 · Worked examples

Recovering cash

### Cancellation recovers only the refundable part.

The refundable share shrinks as an active contract ages

PREPAID 1,000 · PENALTY 20%

While queued

800 refundable

200

After 5 elapsed ACTIVE ticks

500 elapsed

400 refundable

100

Cancellation turns refund value into cash. Stock stays yours.

A queued contract locks cash. An active contract’s refund falls with elapsed time.

Back to contracts

Cancellation recovers only the refundable part.

Example: prepaid value 1,000 and a configured penalty of 20%. While QUEUED, refundable value is 800 regardless of time waiting. If the contract is still ACTIVE after five elapsed ticks since activation, remaining value is 500, penalty 100 and refund 400. Refund uses duration minus elapsed ACTIVE ticks, with floor rounding on the penalty. The clock used for this refund is distinct from the scheduled endTick; always read current server state. Cancelling replaces refund value already counted in net worth with cash, releases active capacity, and leaves delivered stock in place.

---

<!-- slide 31 -->
05 · Worked examples

Worked example

### Calculating net worth.

From starting cash to a score of 95,100

EXAMPLE · AFTER FIVE DELIVERY TICKS

100,000

Start

95,000

Outpost

94,000

Contract

94,600

Sales

−5,000

−1,000

+600

50 delivered − 40 sold = 10 units in stock

94,600

Cash

100

Stock · 10 × 10

400

Refund

95,100

Net worth

+

+

=

Refund: 500 remaining × 80% = 400

The contract remains active; assume a 20% cancellation penalty.

Back to scoring

Calculating net worth.

Start with 100,000, buy an outpost for 5,000, and prepay 1,000 for a contract: 10 units per tick × cost 10 × 10 ticks. After five ACTIVE ticks, 50 units have arrived. Sell 40 at price 15 for revenue of 600. Cash is 94,600 and stock is 10 units. Assume no other actions, losses or sales, and that the contract remains active.

Stock is valued at reference cost 10: 10 × 10 = 100. The contract has 500 of unconsumed value; after the 20% penalty, its refund is 400. Score: 94,600 + 100 + 400 = 95,100. The 600 sales revenue is already in cash. These values are illustrative, not announced competition parameters.

