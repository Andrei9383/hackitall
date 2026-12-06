package spice

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"

	"hackitall/bot/internal/core"
)

// Params are every tunable number of the strategy, in one JSON object (bot/params/*.json).
// A missing field keeps its default; an unknown field is an error (a typo in a tuned file must not pass).
// The defaults are first guesses from team/strategy.md: the experiment cards (#19-#21) and the tuner set them.
type Params struct {
	// ---- world model ----

	// Game length assumed when the operator gave no hint and the duration cap is not known yet.
	DefaultTicks int `json:"defaultTicks"`
	// Share of the textbook store profit (everyone at the monopoly price, equal ratings) we expect to realize.
	ValueRealization float64 `json:"valueRealization"`
	// Zone average price assumed before we measured it, as a fraction of the reservation price.
	PriorAvgFrac float64 `json:"priorAvgFrac"`
	// Weight of a new zone-average measurement in its running estimate (0..1).
	AvgSmooth float64 `json:"avgSmooth"`
	// Rival stores assumed in a zone whose members we do not know yet.
	AssumedZoneRivals float64 `json:"assumedZoneRivals"`

	// ---- auction ----

	// Bid cap for a store = Alpha x its value V (before the cash limits).
	Alpha float64 `json:"alpha"`
	// A store is "wanted" when it is in the top (free slots x Greed / stores left) of what is still for sale.
	Greed float64 `json:"greed"`
	// Cap multiplier for stores that are not wanted: we still take them when they are cheap.
	BargainFactor float64 `json:"bargainFactor"`
	// Share of the bidding budget the first store may take while we still want a second one.
	FirstStoreBudgetFrac float64 `json:"firstStoreBudgetFrac"`
	// Cap multiplier while more stores remain than every house's free slots together (prices collapse later).
	CollapseFactor float64 `json:"collapseFactor"`
	// The decisive bid is sent this many ms (server clock) before the round's deadline.
	SnipeLeadMs int64 `json:"snipeLeadMs"`
	// Where the decisive bid sits between "high bid + 1" (0) and our cap (1).
	SnipeShade float64 `json:"snipeShade"`
	// Early insurance bid as a fraction of the cap, placed once when a round opens; 0 = none.
	// Off by default: the leader cannot raise, so leading with a low bid blocks our own late bid.
	EarlyBidFrac float64 `json:"earlyBidFrac"`
	// With no store yet and at most this many stores still to come, bid everything we can afford, at once.
	DNQSafetyRounds int `json:"dnqSafetyRounds"`
	// Cash kept per store for its first contracts: this many ticks of expected purchases.
	WorkingCapitalTicks int `json:"workingCapitalTicks"`
	// Cap the game length used for auction bid caps at this many ticks (T-invariant once T >= AuctionRefTicks;
	// preserves short-T protection while preventing --ticks 500 from flattening caps to the budget ceiling). 0 = off.
	AuctionRefTicks int `json:"auctionRefTicks"`
	// Discount applied to marginal customers when overlapping a contested zone we already serve (rating concavity).
	OverlapDiscount float64 `json:"overlapDiscount"`
	// Bonus applied to marginal customers when buying a store completes a 100% zone monopoly.
	MonopolyBonus float64 `json:"monopolyBonus"`
	// Multiplier on measured bid RTT (ms above 100 ms baseline) added to SnipeLeadMs.
	SnipeRTTMult float64 `json:"snipeRTTMult"`
	// Consecutive late snipe misses (ROUND_EXPIRED / unrecoverable BID_TOO_LOW) before widening lead; 0 = off.
	SnipeFailsafeN int `json:"snipeFailsafeN"`
	// Card #137: > 0 = SnipeFailsafeN counts the ROUND_EXPIRED misses among our last SnipeMissWindow snipe
	// results, and an accepted bid sent before its snipe window (insurance, failsafe, flag, early recovery) no
	// longer clears them; 0 = consecutive misses, cleared by any accepted bid (before card #137: on the
	// drifting scrimmage host the early bids' OKs kept the failsafe off while ~1 bid in 3 landed late).
	SnipeMissWindow int `json:"snipeMissWindow"`

	// ---- auction guard (card #49, auction_guard.go): rules 1, 2 and 3 are on by default (card #61: the
	// defaults = bot/params/guard2.json); guard-r13.json = rules 1 and 3 only (the defaults of card #57),
	// guard-off.json = every rule off ----

	// Rule 1: panic only when the stores left could all go to rivals' free slots: with no store, stay calm
	// while (stores left - rivals' free slots) >= GuardSlotMargin.
	GuardSlotPanic  bool `json:"guardSlotPanic"`
	GuardSlotMargin int  `json:"guardSlotMargin"`
	// Rule 1 failsafe: with no store and at most this many other rounds left, bid the minimum at once on a
	// round nobody has bid on (0 = off).
	GuardFailsafeRounds int `json:"guardFailsafeRounds"`
	// Rule 2: do not buy a store outside the best (free slots) of what is still for sale (within GuardWantTol of
	// the k-th best) while the slots can still be filled later. GuardDisciplineSlack = slots we may leave at risk
	// (0: only when the leftovers can fill every slot; never at the risk of ending with no store).
	GuardDiscipline      bool    `json:"guardDiscipline"`
	GuardWantTol         float64 `json:"guardWantTol"`
	GuardDisciplineSlack int     `json:"guardDisciplineSlack"`
	// Rule 3: predict the top rival bid from the bid standing on the store and each rival's highest bid on stores
	// of comparable quality; for a wanted store raise the cap to (1 + GuardMu) x that, at most GuardAlphaMax x V
	// and the budget, and bid at least that much.
	GuardRoomPrice bool    `json:"guardRoomPrice"`
	GuardMu        float64 `json:"guardMu"`
	GuardAlphaMax  float64 `json:"guardAlphaMax"`
	// Rule 3: a store is comparable when its expected customers are within this factor (1+x) of the store's.
	GuardCompTol float64 `json:"guardCompTol"`
	// Rules 2 and 3: "the best still for sale" leaves out the stores to come that a rival with a free slot has
	// shown (on comparable stores, within its cash) it would outbid us on.
	GuardReach bool `json:"guardReach"`
	// Rule 2, round 3 of card #49 (each 0/false = as before):
	// GuardHeldStrict: with a store held, veto only on the strict guarantee (stores no rival can take even if
	// this one goes unsold >= our free slots; no slack, no cash argument): the second slot is never put at risk.
	GuardHeldStrict bool `json:"guardHeldStrict"`
	// GuardEndReserve: with no store, no veto in the last max(DNQSafetyRounds, GuardFailsafeRounds) +
	// GuardEndReserve rounds, so that many rounds are bid at the normal cap before #47's desperate window.
	GuardEndReserve int `json:"guardEndReserve"`
	// GuardLossLimit: no veto at all once this many wanted rounds that we bid on went to a rival.
	GuardLossLimit int `json:"guardLossLimit"`

	// ---- auction v2 (card #60, auction.go + auction_guard.go); each switch off = main + #57 ----

	// N2: send the decisive bid so the server accepts it about HiddenTargetMs before the deadline: after the
	// last broadcast poll (~250 ms before it) and before the deadline, so no rival sees it in time to answer.
	// lead = one-way latency x SnipeRTTMult + HiddenTargetMs (one-way = RTT/2 once measured, else a prior).
	HiddenWindowSnipe bool  `json:"hiddenWindowSnipe"`
	HiddenTargetMs    int64 `json:"hiddenTargetMs"`
	// Card #65 (with HiddenWindowSnipe): a tail-aware lead. lead = max(on time, hidden): on time = a high
	// one-way estimate (p90 of the recent bid RTT/2, at least mean + the jitter of the auction broadcasts'
	// arrival) + SnipeTailMarginMs; hidden = the card #60 lead, capped so a median arrival stays after the last
	// broadcast poll. Before any bid RTT, the broadcast jitter alone widens the lead (snipeTail in auction.go).
	SnipeTailLead     bool  `json:"snipeTailLead"`
	SnipeTailMarginMs int64 `json:"snipeTailMarginMs"`
	// N3b: a store sells at most its shelf per tick: its profit rate is capped by the shelf (storeProfitPerTick).
	AuctionShelfCap bool `json:"auctionShelfCap"`
	// N3 + N4: opportunity-cost cap (value over horizon H minus the surplus of the k-th best alternative) and a
	// log-normal first-price sealed-bid optimizer; replaces Alpha/Greed/BargainFactor/CollapseFactor and rule 3.
	AuctionOptV2 bool `json:"auctionOptV2"`
	// Horizon H (ticks) when the game length is not given (PlayingTicks clamped to [30, 300] when it is).
	AuctionHorizon float64 `json:"auctionHorizon"`
	// Log-normal sigma of a rival's bid around its prediction.
	SealedBidSigma float64 `json:"sealedBidSigma"`
	// Initial probability of winning a contested alternative store (learned from our own rounds).
	WinProbPrior float64 `json:"winProbPrior"`

	// ---- pricing ----

	// Weight of the reputation discount (0 = monopoly price, 1 = the formula of strategy.md 4.3).
	RepWeight float64 `json:"repWeight"`
	// Ticks of future profit a rating point is credited with (at most the ticks left): at most RepHorizonCap,
	// and at most RepHorizonGame x the game's length (0 = no such limit). A rating lead fades as rivals climb
	// too, faster in short games. League, card #20 with the #21 supply (finals40 and the Default mixed room,
	// 50-1000 ticks): 200 and 0.5 are the best tried at every length; a fixed 100 loses to main from 500 ticks
	// on, 250-300 ticks of horizon gain less at 500 and 1000 ticks.
	RepHorizonCap  int     `json:"repHorizonCap"`
	RepHorizonGame float64 `json:"repHorizonGame"`
	// true: a rating gain is credited only until the rating would have reached its cap at that pace
	// (value = min(gain x horizon, cap - rating)), which plans every climb to take exactly the horizon and
	// stalls it when the rating change is overestimated. false (default since #21): gain x horizon, the cap
	// clamping this tick's rating only (league: +60-90k at 500-1000 ticks on finals40, equal below 300).
	RepTimeToCap bool `json:"repTimeToCap"`
	// After this many ticks with stock left, a selling price and no sale, the demand line and the rivals'
	// average are relearned and the price is capped at the monopoly price of the default demand line (0 = off).
	NoSaleRescue int `json:"noSaleRescue"`
	// Never price more than this fraction below the zone average.
	MaxUndercut float64 `json:"maxUndercut"`
	// Never price below unit cost x (1 + MinMargin).
	MinMargin float64 `json:"minMargin"`
	// Shield price = ceil(ShieldFactor x estimated reservation price) + ShieldMargin (covers a wrong k).
	ShieldFactor float64 `json:"shieldFactor"`
	ShieldMargin int64   `json:"shieldMargin"`
	// Unused since the exact price search (#20) weighs short stock itself; kept so older files still load.
	ClearMaxOverAvg float64 `json:"clearMaxOverAvg"`
	// Rivals' units sold in a zone = this x their customers' willing demand at their average price
	// (below 1 when rivals often run out of stock).
	RivalVolFactor float64 `json:"rivalVolFactor"`
	// Selling ticks per store used to probe the demand line, alternating price x (1 -/+ ProbeSpread).
	ProbeTicks  int     `json:"probeTicks"`
	ProbeSpread float64 `json:"probeSpread"`

	// ---- supply ----

	// Cancel an ACTIVE contract after tick endTick-1 (refund of 2 ticks for 1 delivery) when stock covers the tick.
	CancelLast bool `json:"cancelLast"`
	// Offer = listed price + OfferPremium (queue priority on the cheap drill).
	OfferPremium int64 `json:"offerPremium"`
	// Target shelf stock after shopping, in ticks of expected sales.
	BufferTicks float64 `json:"bufferTicks"`
	// The gap to the target stock is closed over this many ticks.
	BufferAdjustTicks float64 `json:"bufferAdjustTicks"`
	// Contracted flow = expected sales x (1 + SupplyMargin).
	SupplyMargin float64 `json:"supplyMargin"`
	// Contracts signed per store per tick, at most; smallest contract worth signing (units per tick).
	MaxTranches int `json:"maxTranches"`
	MinTranche  int `json:"minTranche"`
	// Longest contract we sign, in ticks; 0 = the server's cap.
	DurCap int `json:"durCap"`
	// Duration used while the server's cap is unknown (the probe failed and no hint).
	FallbackDur int `json:"fallbackDur"`
	// Cash never spent on contracts.
	CashReserve int64 `json:"cashReserve"`
	// A drill that left us queued is avoided for this many ticks (doubled at each repeat, at most 16x).
	AvoidTicks int `json:"avoidTicks"`
	// After this many ticks with no stock, no incoming contract and no visible free capacity, queue anyway.
	BlindAfterTicks int `json:"blindAfterTicks"`

	// ---- supply tactics (card #21) ----

	// Cancel penalty (percent) assumed until our own cancels measured it (it is not readable). Only one small
	// "probe" cancel is ever decided on it; every later cancel uses the measured value.
	PenaltyPrior int `json:"penaltyPrior"`
	// Premium over the listed price at tick 0 on drills cheaper than the estimated clearing price (everyone
	// signs at once there). Elsewhere OfferPremium applies to contested drills and UncontestedPremium to the rest.
	Tick0Premium       int64 `json:"tick0Premium"`
	UncontestedPremium int64 `json:"uncontestedPremium"`
	// On a contested drill at least BusyUtil full, offer BusyPremium (the crowd there offers +1/+2).
	BusyPremium int64   `json:"busyPremium"`
	BusyUtil    float64 `json:"busyUtil"`
	// Shortest contract when cash is short (below it the quantity shrinks instead).
	MinCashDur int `json:"minCashDur"`
	// Highest premium over the listed price ever offered (learned escalation after being queued).
	MaxPremium int64 `json:"maxPremium"`
	// A learned premium falls back by one after this many ticks without being queued at that drill.
	PremDecayTicks int `json:"premDecayTicks"`
	// Share of the population's demand pool the whole room buys: sets the clearing drill price
	// (drills cheaper than it are contested).
	RoomDemandFrac float64 `json:"roomDemandFrac"`
	// Never take more than (1 - FreeSlack) of a drill's visible free capacity in one contract (a "pebble"
	// signed ahead of us would make an exact fit queue, all or nothing); contracts are split above TrancheQty.
	FreeSlack  float64 `json:"freeSlack"`
	TrancheQty int     `json:"trancheQty"`
	// A queued contract that missed its activation is no longer counted as supply (a replacement is signed);
	// it is kept as an option and cancelled only when it can no longer deliver (or cash is needed), at most
	// MaxQueueCancels such early cancels per store in 10 ticks.
	MaxQueueCancels int `json:"maxQueueCancels"`
	// Last contracts of the game end at T+1 (refund value counted in the score) when the penalty is below 50%.
	EndOverrun bool `json:"endOverrun"`
	// When the measured penalty is at most FreeCancelPct, a queued contract costs (almost) nothing to cancel:
	// a missed one is cancelled at once and offers carry no busy premium or escalation (queueing is free).
	FreeCancelPct int `json:"freeCancelPct"`

	// ---- supply leaks (card #56) ----

	// OverflowSizing: size the lasting flow on the realized sales (qLo, no permanent SupplyMargin on long
	// contracts), close the gap to a shelf-capped buffer symmetrically with short top-ups, and never sign a
	// contract whose projected shelf trajectory overflows (pricing also looks 3 ticks ahead).
	OverflowSizing bool `json:"overflowSizing"`
	// ActiveOverflowCancel: with a full shelf and a persistent active surplus, cancel the smallest overflowing
	// tranche when the units it would destroy are worth more than the penalty (one per store per tick).
	ActiveOverflowCancel bool `json:"activeOverflowCancel"`
	// Tick0PenProbe: at tick 0 sign one tiny 2-tick contract and cancel it at once: its refund measures the
	// cancel penalty before any real cancel decision (and caps tick-0/1 commitments when it is high).
	Tick0PenProbe bool `json:"tick0PenProbe"`
	// FreedSlotRenew: when the cheap drill of an expiring contract is full, renew on the capacity its own
	// endTick-1 cancel frees (same call) instead of overlapping on a dearer drill, when the shelf covers the gap.
	FreedSlotRenew bool `json:"freedSlotRenew"`
	// FreedSlotPLose: prior chance that the freed slot is taken by someone queued there (learned upward).
	FreedSlotPLose float64 `json:"freedSlotPLose"`
	// ExactQueueCancel: cancel a queued contract once the ticks it has waited exceed penalty x duration
	// (from then on re-signing elsewhere beats any late activation).
	ExactQueueCancel bool `json:"exactQueueCancel"`
	// SoftEndgame: with the game length hidden, truncate contracts (and drop the buffer) at the length the
	// duration cap implies, until the game outlives it.
	SoftEndgame bool `json:"softEndgame"`
	// QueuedVisibility: when the game exposes the demand queued at each drill, a drill with a queue is
	// contested (busy premium) and its queued units are not counted as free capacity.
	QueuedVisibility bool `json:"queuedVisibility"`

	// ---- pricing & world model v2 (card #59) ----

	// N1: a game length that is only an estimate (no hint, or the drivers' "10 x the duration cap") never makes
	// a tick the last one (no stock dump, shield kept), and once play runs past it the horizon expands.
	SoftHiddenHorizon bool `json:"softHiddenHorizon"`
	// At the rating cap (or floor) a rating that did not move is a censored measurement: it still bounds the
	// zone average from below (cap) or above (floor); the rivals' average is moved toward that bound.
	CensoredRatingUpdate bool `json:"censoredRatingUpdate"`
	// At the rating cap a small price-induced dip (everyone served) is valued as the area of its refill,
	// gain^2 / (2 x drift), not gain x horizon (never worse than linear; stockouts stay linear).
	AsymCapDip bool `json:"asymCapDip"`
	// N5: our own stores in a shared zone are not rivals: the reputation value counts only customers taken
	// from other houses, the zone average includes our other store's price, and stores sharing a zone are
	// priced jointly (coordinate descent on the sum of their scores).
	JointOwnZones bool `json:"jointOwnZones"`
	// An empty shelf is priced at 1,000,000 (nobody willing whatever k is: no stockout rating hit).
	ZeroStockMaxShield bool `json:"zeroStockMaxShield"`
	// Rivals' public prices (when the game shows them) set the zone average directly.
	UsePublicPrice bool `json:"usePublicPrice"`
	// A zero-sale tick at a selling price caps the reservation price at that price; a confirmed stockout
	// rating drop is inverted to the real willing demand (dpc raised) and followed by one upward probe.
	StockoutInvertCal bool `json:"stockoutInvertCal"`
	// N4: the rating scales are calibrated from every store's public rating (tick-1 drops = stockout penalty,
	// monopolies' rises = fulfillment reward) and rivals' prices are inferred from their revenue.
	PublicCalibrate bool `json:"publicCalibrate"`
	// N6: at the rating cap, step the price up toward the edge of the free band (+1 a tick while the rating
	// stays pinned), lock on the measured edge after a dip.
	EdgeRiding bool `json:"edgeRiding"`
	// Weight of the rivals' rating loss (our lower price drags their zone average down) counted as our own
	// rating gain, converted through the customer split; 0 = off.
	RivalDrainWeight float64 `json:"rivalDrainWeight"`

	// ---- super-bot polish (card #63) ----

	// Wait for tick-0 penProbe to resolve before signing real tick-0 contracts (when tickMs>=500), and keep
	// high-penalty protection active until at least one active contract is delivering.
	HighPenGuard bool `json:"highPenGuard"`
	// LowCashT0 (part of HighPenGuard): at tick 0, before the penalty is measured, with post-auction cash
	// below 30 % of the starting balance, commit only 55 % of the cash and keep contracts short (card #104 A/B).
	LowCashT0 bool `json:"lowCashT0"`
	// Enforce FirstStoreBudgetFrac whenever k>=2 and >k+2 stores remain (not only g<k-1), preventing 80k
	// store-1 overpays that leave us stuck with 1 store.
	Slot1BudgetGuard bool `json:"slot1BudgetGuard"`
	// Scale unseen-rival participation in v2Amount by store rank (high on top remaining stores, low on
	// mediocre stores) so we don't shade away top stores to unseen snipers.
	RankAwarePart bool `json:"rankAwarePart"`

	// ---- settings robustness (card #125); both inert at the server defaults (100k start, 2 stores) ----

	// LowCashRef > 0: with a starting balance below it, the working capital the auction keeps per store (the
	// map-derived reserve, absolute credits: 4-10k on finals40 maps) shrinks to wc x (startingBalance /
	// LowCashRef)^LowCashWCExp. At or above LowCashRef, or with the balance unknown, it is unchanged.
	LowCashRef   int64   `json:"lowCashRef"`
	LowCashWCExp float64 `json:"lowCashWCExp"`
	// SlotEndRounds > 0: with more than 2 store slots per house, once we hold a store and at most SlotEndRounds
	// other stores are still to be sold (chancesLeft), v2Worth stops setting cash aside to fill our further slots at
	// the rivals' predicted prices, and the FirstStoreBudgetFrac cap is off: the next store may take all the
	// spendable cash (every slot's working capital is still kept). Main's reserve for the third slot, priced at the
	// flat bidders' ~30k, left store 2 a negative budget at the end of the sale: one store in 16-23 of 128 games.
	SlotEndRounds int `json:"slotEndRounds"`

	// ---- pricing robustness (card #83) ----

	// Calibrate the hidden rating scales (stockoutPenaltyScale from the tick-1 drops, fulfillmentRewardScale
	// from sole sellers' rises) from public ratings, without PublicCalibrate's rival price inference.
	ScaleCalibrate bool `json:"scaleCalibrate"`
	// Priors of the hidden settings, used until (or instead of) a measurement; 0 = the engine default. For an
	// operator who is told the round's settings (also how the value of knowing them is measured).
	RewardScalePrior   float64 `json:"rewardScalePrior"`   // fulfillmentRewardScale (default 0.02)
	PenScalePrior      float64 `json:"penScalePrior"`      // stockoutPenaltyScale (default 0.05)
	DeltaScalePrior    float64 `json:"deltaScalePrior"`    // ratingDeltaScale (default 0.05)
	ElasticityKPrior   float64 `json:"elasticityKPrior"`   // demandElasticityK (default 3)
	DemandPerCustPrior float64 `json:"demandPerCustPrior"` // demandPerCustomer (default 1.5)
	// A stocked tick that sold nothing at our confirmed price is a censored observation (reservation <= price):
	// kept out of the demand-line fit, the store's price stays below it, and the price descends toward the
	// cheapest supplier price after each such tick until something sells (learn.go).
	NoSaleDescent bool `json:"noSaleDescent"`
	// With NoSaleDescent: start the descent after this many consecutive no-sale ticks (0 or 1 = the first).
	NoSaleDescentAfter int `json:"noSaleDescentAfter"`
	// With NoSaleDescent: also keep the store's price below the lowest price nobody bought at, after the descent.
	NoSaleBoundCap bool `json:"noSaleBoundCap"`
	// Calibrate fulfillmentRewardScale from stores that were the only seller of their zones this tick (every
	// other owned store's rating change says it sold nothing); use with ScaleCalibrate (learn.go).
	RewardCalibrate bool `json:"rewardCalibrate"`

	// ---- whale flag (card #96, whaleflag.go): an offense switch for between rounds, OFF by default ----

	// Show a visible bid of WhaleFlagFrac x the starting balance at once on a target round in the first half of
	// the sale (stores to come >= max(10, stores/2)): some LLM bots walk away from a round whose early high is
	// >= 22 % of the starting balance ("let the whale overpay", tuned against the reference bot's 30 % bid). If
	// the flag is outbid before our snipe time, the normal hidden snipe still fires. 0 = off.
	WhaleFlagFrac float64 `json:"whaleFlagFrac"`
	// Only on a round whose bid cap is >= this x the flag.
	WhaleFlagCapMult float64 `json:"whaleFlagCapMult"`
	// Only when the sealed snipe we would send (the card #60 optimizer, without its jitter) is at most this x
	// the flag (0 = no check): a held flag makes us the leader, the leader cannot raise, and a late sniper takes
	// the store at flag + its jump where our hidden snipe would have won; this keeps that window narrow.
	WhaleFlagMaxSnipe float64 `json:"whaleFlagMaxSnipe"`
	// Only when that sealed snipe is at least this x the flag (0 = no check): below, the flag overpays a store
	// the optimizer expects to win for less.
	WhaleFlagMinSnipe float64 `json:"whaleFlagMinSnipe"`
	// Stop flagging for the rest of the sale once a flagged round is lost (a rival that answers flags is here).
	WhaleFlagStopOnLoss bool `json:"whaleFlagStopOnLoss"`

	// ---- card #78: price of the stores still for sale (auction_ladder.go) ----

	// LadderPrice: 0 = auction v2 (every alternative at its top predicted bid now); 1 = depletion ladder in value
	// order (each predicted winner loses a slot and its bid); 2 = the ladder over LadderOrders random sale orders.
	LadderPrice  int `json:"ladderPrice"`
	LadderOrders int `json:"ladderOrders"`
	// RivalCond: 0 = auction v2's rival bid; 1 = conditioned on the rival's store count; 2 = the room's top bid
	// fitted on customers (log-log), the same for every rival; 3 = a share of the rival's cash (the room's median
	// share for winners with its store count); 4 = inflation: the room's price per customer x rivals' cash / the
	// customers still for sale, calibrated on the rounds closed; 5 = the room's top bid fitted on customers and on the
	// share of rivals owning a store (log-log + phase), which rises along the ladder walk; 6 = a rival that won
	// before bids its own median share of the cash it holds (learned from closed rounds), else auction v2's;
	// 7 = 3 for rivals seen leading or winning a round, auction v2's bid for the others.
	RivalCond int `json:"rivalCond"`
	// LadderFitFloor > 0 (card #113): the room fit of RivalCond 2 (log price on log customers) leaves out the wins
	// whose price per customer is below LadderFitFloor x the upper quartile of the rivals' prices per customer:
	// stores nobody contested (taken at about the minimum bid) say nothing about what a contest for a store costs,
	// and in log space one 4-coin win pulls the fit down as hard as a 40k one holds it up. With fewer than 4 wins
	// left the fit is not used (auction v2's bid applies). 0 = every win above 1 coin, as before.
	// LadderFitScope: where that fit applies: 0 = everywhere, 1 = the decisive bid only (v2Best, so v2Amount's
	// win probability), 2 = the alternatives' prices only (so the cap: the ladder walk, or v2Rivals from v2Cap /
	// ladderPrices when ladderPrice is 0). Holds with any ladderPrice.
	LadderFitFloor float64 `json:"ladderFitFloor"`
	LadderFitScope int     `json:"ladderFitScope"`
	// LadderMinSph > 0 (card #147): the whole ladder (LadderPrice, RivalCond, the fit) is off for a game whose map has
	// fewer than LadderMinSph stores per house when the auction starts (stores / houses at the first auction call,
	// from the map: nothing hardcoded), and spice plays auction v2 as with ladderPrice 0 and rivalCond 0. Card #139:
	// with 20 houses on the 24-26-store scrim maps the ladder gives up the second store twice as often (-2.7 %).
	// 0 = the ladder always plays.
	LadderMinSph float64 `json:"ladderMinSph"`

	// ---- supply premiums (card #95) ----

	// Premium over the listed price the world model assumes we pay per unit (unit cost, hence pricing, store
	// values and the auction's working capital). Until card #95 this was OfferPremium itself; it is a separate
	// number so that a change of the offers alone does not also move the auction.
	CostPremium int64 `json:"costPremium"`
	// PremEvidence: the learned premium of a drill (raised after a missed activation there) is evidence of a
	// crowd at that drill's activation, and is paid only while the evidence holds: (1) within PremDecayTicks
	// of our last miss there (then it is dropped, not decayed by one per PremDecayTicks), and (2) on a contract
	// that would not fit beside the demand that got ahead of us at that miss (free capacity at its signing
	// minus our quantity, plus one): a smaller one goes at the premium-free offer. Tick0Premium is separate.
	PremEvidence bool `json:"premEvidence"`

	// ---- card #100: an early store rush (auction_rush.go); every switch off = main's auction ----

	// RoomLiveOnly: the room's price per customer (v2Rivals, v2Worth, the ladder) is the median over the wins of
	// rivals that can still bid (a free slot and the minimum bid in cash), not over every win (lead 1b).
	RoomLiveOnly bool `json:"roomLiveOnly"`
	// EndgameKeep: with no store at the end of the sale (the DNQSafetyRounds+2 rounds before the desperate
	// window), a store worse than one still to come no longer gets "at least the standing high": its cap stays
	// within the first-store budget, so one weak store cannot take the cash of the second slot (lead 2).
	EndgameKeep bool `json:"endgameKeep"`
	// SealFloorMu > 0: with no store, after two contested rounds lost in a row, the decisive bid on a wanted
	// store is at least (1 + SealFloorMu) x the standing high, within the cap (lead 3).
	SealFloorMu float64 `json:"sealFloorMu"`
	// TopLiftFrac > 0: with no store, when a rival already stands at or above our cap on a wanted store, the cap
	// may rise to (1 + GuardMu) x that bid, within TopLiftFrac x the cash for two stores and the store's worth
	// (the first-store budget is what stops us otherwise).
	TopLiftFrac float64 `json:"topLiftFrac"`

	// ---- card #131: a dominant store (auction_dominant.go); DomLiftMax 0 and DomKeepRatio 0 = main ----

	// Dominance rho of the best unsold store = its profit per tick (v2Pi) / the best other unsold store's.
	// DomLiftMax > 0: with two or more free slots, that store's share of the cash for the free slots (v2Worth's
	// first-store budget) rises from FirstStoreBudgetFrac at rho <= DomRatioLo to DomLiftMax at rho >= DomRatioHi,
	// linearly between; while it is unsold, any other store may take at most 1 - that share (cash kept for it).
	DomLiftMax float64 `json:"domLiftMax"`
	DomRatioLo float64 `json:"domRatioLo"`
	DomRatioHi float64 `json:"domRatioHi"`
	// DomKeepRatio > 0: holding a store, with one free slot left, no bid on another store while an unsold store
	// with rho >= DomKeepRatio is still to come (the slot is kept for it; never with no store held).
	DomKeepRatio float64 `json:"domKeepRatio"`
	// DomFullBid: on the best unsold store, the decisive bid is at least base + t x (cap - base), t the DomRatioLo ->
	// DomRatioHi ramp of its rho (the sealed-bid optimizer prices rivals by the room's price per customer, learned
	// on far smaller stores).
	DomFullBid bool `json:"domFullBid"`
	// DomFirstLeadMs > 0: on the best unsold store with rho >= DomLeadRatio (and > DomRatioLo), while no bid round
	// trip has been measured yet, the decisive bid fires at least this many ms before the deadline (the prior
	// one-way latency of 60 ms makes a first bid from a slow network arrive late; with the cash kept for it, the
	// dominant store is often our first bid).
	DomFirstLeadMs int64 `json:"domFirstLeadMs"`
	// DomLeadRatio: DomFirstLeadMs only from this rho (strong dominance, as DomKeepRatio; the m3 super-store it was
	// added for is at rho 18). The rho 1.25-3 gains of the wide ramp owe nothing to it: the ramp from 2 with and
	// without it was identical off m3 (review #425).
	DomLeadRatio float64 `json:"domLeadRatio"`

	// ---- card #148: top1SealedCap (auction_top1.go); Top1Frac 0 = off (the auction is the base's, bit for bit) ----

	// Top1Frac > 0: holding no store with two slots, on the best unsold store, when it stands out (pi_1/pi_3 >=
	// Top1Standout), an acceptable second store (pi >= Top1AccFrac x pi_3) is predicted at <= Top1Slot2Frac x
	// (free - 2 wc), and the room is hot (>= Top1HeatK distinct rivals, +1 in rooms of >= 15 houses, won or led a
	// round at >= Top1HeatFrac x the starting cash, and >= 2 rivals with a free slot hold >= Top1HeatCash x it):
	// v2Worth's slot-cap share for it rises to Top1Frac and the decisive bid is at least min(cap, Top1FloorFrac x
	// the starting cash). On-values (team/reports/trial/top1.md): top1Frac 0.835, the others as below.
	Top1Frac      float64 `json:"top1Frac"`
	Top1FloorFrac float64 `json:"top1FloorFrac"`
	Top1Standout  float64 `json:"top1Standout"`
	Top1Slot2Frac float64 `json:"top1Slot2Frac"`
	Top1AccFrac   float64 `json:"top1AccFrac"`
	Top1HeatFrac  float64 `json:"top1HeatFrac"`
	Top1HeatCash  float64 `json:"top1HeatCash"`
	Top1HeatK     int     `json:"top1HeatK"`
	// Top1CheapN > 0: condition 2 also needs >= Top1CheapN closed rounds of an acceptable store that went unsold
	// or sold within what a top store won at the floor leaves for slot 2 (auction_top1.go top1CheapGate).
	Top1CheapN int `json:"top1CheapN"`
	// Top1MinG > 0: condition 2 also needs >= Top1MinG guaranteed leftovers (stores left - 1 - the rivals' free
	// slots: stores that go unsold even if every rival fills both slots), i.e. a room too small to buy them all.
	Top1MinG int `json:"top1MinG"`

	// ---- card #159: concentrate on a premium store (auction_conc.go); ConcFrac 0 = off (bit for bit) ----

	// ConcFrac > 0: holding no store, on a premium store (v2Pi >= ConcPremMult x the map's median v2Pi and >=
	// ConcTopFrac x the best unsold store's), when >= ConcHeatN of the last ConcWindow premium closes went to a rival
	// at >= ConcHeatFrac x the starting cash and rivals with a free slot and >= ConcRichFrac x the starting cash are
	// >= ConcRichPer x the premium stores left: premium alternatives cost the clearing level (ConcFloorQ quantile of
	// those prices), the slot cap becomes free - ConcReserveWC x wc - min(cheapest alternative, ConcLeftMax x the
	// starting cash), at most ConcFrac x free, and the decisive bid is at least min(cap, level + 1).
	ConcFrac      float64 `json:"concFrac"`
	ConcPremMult  float64 `json:"concPremMult"`
	ConcTopFrac   float64 `json:"concTopFrac"`
	ConcRichFrac  float64 `json:"concRichFrac"`
	ConcRichPer   float64 `json:"concRichPer"`
	ConcHeatFrac  float64 `json:"concHeatFrac"`
	ConcHeatN     int     `json:"concHeatN"`
	ConcWindow    int     `json:"concWindow"`
	ConcFloorQ    float64 `json:"concFloorQ"`
	ConcReserveWC float64 `json:"concReserveWC"`
	ConcLeftMax   float64 `json:"concLeftMax"`
	// ConcJitterFrac: the floor's random increment, up to this x the starting cash, drawn once per round (two copies
	// of the rule do not tie; a rival at the level + 2 does not win every time). 0 = the exact level + 1.
	ConcJitterFrac float64 `json:"concJitterFrac"`
	// ConcHeatTopK > 0: the heat window counts only closes of the K best stores of the map (by v2Pi). 0 = every
	// premium store.
	ConcHeatTopK int `json:"concHeatTopK"`
	// ConcSnipeHeat (card #169, anti-snipe; #91 weakness 1): the heat window counts a premium close as hot only when
	// it was a late sealed snipe: the highest bid we saw with >= ConcSnipeAnswerMs still to go was < ConcSnipeSeen x
	// the price paid (a 76k bid landing ~100 ms before the deadline leaves no time to answer it). false = #159's heat
	// (any close at >= ConcHeatFrac x the starting cash).
	ConcSnipeHeat     bool    `json:"concSnipeHeat"`
	ConcSnipeSeen     float64 `json:"concSnipeSeen"`
	ConcSnipeAnswerMs float64 `json:"concSnipeAnswerMs"`

	// ---- card #166: the cheap partner and shading on non-premium stores (auction_partner.go); 0 = off ----

	// PartnerCapFrac > 0: holding no store (two slots, sequential rounds), on a non-premium store with v2Pi >=
	// PartnerShare x the map's median v2Pi while premium stores are still to come, once >= PartnerHeatN of the last
	// PartnerWindow premium closes went to a rival at >= ConcHeatFrac x the starting cash: bid max(1.12 x the
	// visible high + 25, PartnerFloorFrac x start) if that is <= PartnerCapFrac x start, else pass. After it, #159's
	// gate may act on slot 2 with free cash >= PartnerFreeFrac x start, spending free - PartnerReserveWC x wc.
	PartnerCapFrac   float64 `json:"partnerCapFrac"`
	PartnerShare     float64 `json:"partnerShare"`
	PartnerHeatN     int     `json:"partnerHeatN"`
	PartnerWindow    int     `json:"partnerWindow"`
	PartnerFloorFrac float64 `json:"partnerFloorFrac"`
	PartnerFreeFrac  float64 `json:"partnerFreeFrac"`
	PartnerReserveWC float64 `json:"partnerReserveWC"`
	// PartnerRichPer > 0: the partner rule also needs rivals with a free slot and >= ConcRichFrac x start >=
	// PartnerRichPer x the premium stores left (in Sunday40 the rich rivals run out and late premium stores go cheap).
	PartnerRichPer float64 `json:"partnerRichPer"`
	// Slot2HeatN > 0 (neon's slot-2 sniper-breaker): holding one non-premium store (however bought) with free cash >=
	// PartnerFreeFrac x start, #159's gate acts on slot 2 once >= Slot2HeatN of the last PartnerWindow premium closes
	// were hot (cash free - PartnerReserveWC x wc, the two-slot reference alternative).
	Slot2HeatN int `json:"slot2HeatN"`
	// ShadeMult > 0: on a non-premium store with >= free slots + ShadeSpare comparable stores left, the decisive bid
	// is at most ShadeMult x the ShadeQ quantile of the rivals' price per expected customer on the last ShadeK closes
	// of stores within ShadeBand of its expected customers (>= ShadeMinN of them), times its expected customers.
	ShadeMult  float64 `json:"shadeMult"`
	ShadeQ     float64 `json:"shadeQ"`
	ShadeK     int     `json:"shadeK"`
	ShadeBand  float64 `json:"shadeBand"`
	ShadeMinN  int     `json:"shadeMinN"`
	ShadeSpare int     `json:"shadeSpare"`

	// ---- card #168: anti-anchor floor and cheap premium harvest (auction_harvest.go); all off by default ----

	// HarvFloorLo > 0 (1a): on a premium store the sealed bid is at least min(cap, F + jitter), F =
	// clamp(max(HarvFloorLo x start, HarvFloorMul x the dearest cheap rival win on a premium store), HarvFloorLo,
	// HarvFloorHi x start). HarvSweep (1b): rule 2's veto is lifted on a good premium store (v2Pi >= HarvGoodFrac x
	// the median of the premium stores for sale) whose standing bid is <= HarvFloorHi x start, with the cap at F.
	// HarvPatience (1c): holding one of two, skip a non-premium store while better premium stores to come outnumber
	// the rivals with a free slot who hold our spendable cash.
	HarvFloorLo  float64 `json:"harvFloorLo"`
	HarvFloorHi  float64 `json:"harvFloorHi"`
	HarvFloorMul float64 `json:"harvFloorMul"`
	HarvGoodFrac float64 `json:"harvGoodFrac"`
	HarvSweep    bool    `json:"harvSweep"`
	HarvPatience bool    `json:"harvPatience"`

	// ---- card #170: fixes of the #166 x #168 interactions (neon turn 8), a bit mask; 0 = off ----
	// 1: the cheap-partner rule never takes a two-zone store (#168's premium); 2: the partner bid gets #168's jitter
	// (1 + rand(max(19, 0.002 x start)), once per round); 4: 1c's patience counts the rivals' free slots they can
	// fill at our spendable cash, not rival teams; 8: a 1b sweep round is not #159's (no early lead, no concBid);
	// 16: no partner cap in the no-store endgame (bidCap's safety decides) and the cap is clamped to MaxBid.
	Fix170 int `json:"fix170"`

	// ---- premium only where priority pays (card #101) ----

	// PremSwitch: a map-level switch read at the first supply call: on a map where supply is the binding
	// constraint, the Scarce* premiums replace OfferPremium, BusyPremium and MaxPremium for the whole game.
	// Scarce = the drills' total capacity is below what the served population buys at the monopoly price over
	// the clearing drill's cost ((R + pc) / 2); or the cheap capacity is a sliver whose loss costs more than the
	// margin left: the clearing drill is further above the cheapest drill than below the reservation price
	// (pc - min > R - pc). Scarce* defaults: the premiums before card #95 (bot/params/c95-pre.json, tick 0 apart).
	// On by default since card #101 (fires on starved and avg-trap-low only among the 84 suite maps; finals40,
	// likely and the 21 gauntlet rooms play exactly as without it): team/reports/2026-12-05-101-premium-switch.md.
	PremSwitch         bool  `json:"premSwitch"`
	ScarceOfferPremium int64 `json:"scarceOfferPremium"`
	ScarceBusyPremium  int64 `json:"scarceBusyPremium"`
	ScarceMaxPremium   int64 `json:"scarceMaxPremium"`

	// ---- conditional engine settings (card #97); both inert unless the game turns the setting on ----

	// PhantomPriceGuard (publicStoreVisibility): a rival's posted price counts in the zone average only as far
	// as its house actually sold last tick. The engine averages over SALES, but UsePublicPrice weights a
	// posted price by its willing demand whether or not the store has stock: each rival house's weight is
	// scaled by min(1, its revenue change / the revenue its posted prices would have made).
	PhantomPriceGuard bool `json:"phantomPriceGuard"`
	// StuckQueueGuard (exposeQueuedDemand): units queued at a drill that stayed queued through the last tick
	// although capacity was free (same queued total, no activation, free capacity > 0 then and no more now)
	// are contracts too big for the free capacity (a contract activates whole or not at all); the queue
	// skips them, so they are neither queued ahead of us nor a sign of a busy drill.
	StuckQueueGuard bool `json:"stuckQueueGuard"`

	// ---- card #107: shield against a zone dump (pricing.go, model.go); off = main ----

	// DumpShield: while the rivals' average price our rating measured is below DumpShieldFrac x our unit cost (a
	// rival selling below cost drags the zone's sales-weighted average under every price we can sell at, and the
	// engine's price term has no lower bound), the shield (a price nobody pays: no sale, no rating change, the
	// stock kept) is a candidate of the price search even with stock to spare. It wins only when it scores more
	// than the best selling price (rating loss x its value against the margin and the units a full shelf would
	// destroy); during the dump the rating is valued at the margin of the reference price from before the dump
	// (without that the shield seldom won). After DumpShieldMaxRun consecutive shield ticks one tick sells at the search's best price: its
	// rating change measures the zone average again. A measurement that crosses the threshold, or the first sale
	// after a shield run, replaces the running estimate instead of being smoothed into it (the dump's start and
	// end are steps). A store held at the dump shield signs no new contracts, and its shield ticks do not count
	// toward NoSaleRescue (the run cap is their freeze guard; every other no-sale tick still counts).
	DumpShield       bool    `json:"dumpShield"`
	DumpShieldFrac   float64 `json:"dumpShieldFrac"`
	DumpShieldMaxRun int     `json:"dumpShieldMaxRun"`

	// ---- card #135: auction counterplays (auction_cp.go); CheapPartnerFrac 0 and Slot2Fill false = main ----

	// CheapPartnerFrac > 0 (cheap partner): holding no store, with more than DNQSafetyRounds other rounds left, a
	// round on which no rival stands at or above L = CheapPartnerFrac x (free cash - 2 x working capital) and whose
	// store is worth at least CheapPartnerTol x the second-best store still for sale is wanted (slot discipline does
	// not veto it), with L as the cap. It fills one slot for almost nothing and keeps the cash for one dear store.
	CheapPartnerFrac float64 `json:"cheapPartnerFrac"`
	CheapPartnerTol  float64 `json:"cheapPartnerTol"`
	// Slot2Fill: with one free slot left, a round no rival stands on when we look is taken at the minimum bid
	// unless a better store still to come is affordable (priced as v2Worth prices alternatives, within cash minus
	// working capital for every store): the last slot is never left empty for a store we cannot pay.
	Slot2Fill bool `json:"slot2Fill"`
	// ---- card #153: supply on tight cheap drills (supply.go); TightSupply false = main ----

	// TightSupply: a drill listed below the clearing price pc (clearingPrice) is "tight" when its used capacity is at
	// least TightUtil of its capacity, or a contract of ours missed its first activation there within TightMissTicks.
	// On a tight drill: (1) tranches of at most TightTrancheQty (an order is split into equal parts), up to
	// TightMaxTranches per store and call there (the other drills keep MaxTranches); (2) the offer is listed + the
	// drill's tight premium: TightBumpStart while the drill is at TightUtil, raised by TightBumpStep over the missed
	// offer at each miss there, stepped down by one after TightDecayTicks ticks without a miss; never above pc - 1
	// (the pc drill at its list price is the better buy) nor below the offer the other rules give without their
	// learned premium; (3) a miss below that cap raises the premium instead of avoiding the drill (AvoidTicks); at the
	// cap the drill is avoided as before. The learned premium of noteMiss (bump, MaxPremium) is not used on a tight
	// drill. Off on a map PremSwitch flagged scarce (its Scarce* premiums stay in force there, unchanged).
	TightSupply      bool    `json:"tightSupply"`
	TightUtil        float64 `json:"tightUtil"`
	TightMissTicks   int     `json:"tightMissTicks"`
	TightTrancheQty  int     `json:"tightTrancheQty"`
	TightMaxTranches int     `json:"tightMaxTranches"`
	TightBumpStart   int64   `json:"tightBumpStart"`
	TightBumpStep    int64   `json:"tightBumpStep"`
	TightDecayTicks  int     `json:"tightDecayTicks"`

	// ---- card #163: fixes to TightSupply (review of #153); TightFix false = #153 as merged ----

	// TightFix (with TightSupply): (1) a drill's avoidance spell doubles at most once per tick, however many of our
	// contracts there miss on that tick (several tight tranches at the cap, or the queued contracts a restart sees);
	// (2) the doubling count (avoidN) returns to zero once TightMissTicks ticks have passed after the end of the last
	// avoidance spell without a miss there, on every drill: it no longer waits for a learned premium to decay (a miss
	// at a premium >= MaxPremium never armed one, so the count stayed up for the whole game); (3) the tight premium
	// steps down by the ticks elapsed (one per TightDecayTicks), also while the drill is not tight: a premium learned
	// once no longer comes back when the drill is tight again 50 ticks later; (4) a miss on a drill listed below pc
	// takes the tight path even when the contract was not signed as tight (tick 0, a top-up signed before the drill
	// filled, a contract signed before a restart); (5) with a contract duration cap below TightMinDur, orders on a
	// tight drill are not split (short contracts multiply the number of contracts; the server allows 5,000).
	TightFix    bool `json:"tightFix"`
	TightMinDur int  `json:"tightMinDur"`
	// TightDecayMax > TightDecayTicks (with TightSupply): adaptive decay. A tight miss at an offer we already missed
	// at on that drill (the decay walked us back under a rival that holds that price) doubles the drill's decay
	// period, up to TightDecayMax; it returns to TightDecayTicks after TightMissTicks + period ticks without a tight
	// miss there. 0: a fixed TightDecayTicks. Measured at 8 (card #163): -0.63 % +- 0.30 vs TightFix alone on the s40
	// stress room, -0.16 % +- 0.34 on the gauntlet: the premium it keeps is idle most of the time (#95). Off.
	TightDecayMax int `json:"tightDecayMax"`
}

// DefaultParams are the values used without a parameter file (also bot/params/default.json).
func DefaultParams() Params {
	return Params{
		DefaultTicks:      50,
		ValueRealization:  0.8,
		PriorAvgFrac:      0.55,
		AvgSmooth:         0.5,
		AssumedZoneRivals: 3,

		Alpha:                0.5,
		Greed:                3,
		BargainFactor:        0.3,
		FirstStoreBudgetFrac: 0.50,
		CollapseFactor:       0.5,
		SnipeLeadMs:          350,
		SnipeShade:           0.5,
		EarlyBidFrac:         0,
		DNQSafetyRounds:      3,
		WorkingCapitalTicks:  3,
		AuctionRefTicks:      50,
		OverlapDiscount:      1.0,
		MonopolyBonus:        0.0,
		SnipeRTTMult:         1.5,
		SnipeFailsafeN:       2,
		SnipeMissWindow:      6,

		GuardSlotPanic:       true,
		GuardSlotMargin:      2,
		GuardFailsafeRounds:  3,
		GuardDiscipline:      true,
		GuardWantTol:         0.1,
		GuardDisciplineSlack: 1,
		GuardRoomPrice:       true,
		GuardMu:              0.1,
		GuardAlphaMax:        0.8,
		GuardCompTol:         0.25,
		GuardReach:           true,
		GuardHeldStrict:      false,
		GuardEndReserve:      5,
		GuardLossLimit:       0,

		HiddenWindowSnipe: true,
		HiddenTargetMs:    175,
		SnipeTailLead:     true,
		SnipeTailMarginMs: 75,
		AuctionShelfCap:   true,
		AuctionOptV2:      true,
		AuctionHorizon:    70,
		SealedBidSigma:    0.30,
		WinProbPrior:      0.50,

		RepWeight:       1,
		RepHorizonCap:   200,
		RepHorizonGame:  0.5,
		RepTimeToCap:    false,
		NoSaleRescue:    3,
		MaxUndercut:     0.15,
		MinMargin:       0.05,
		ShieldFactor:    2,
		ShieldMargin:    1,
		ClearMaxOverAvg: 0.3,
		RivalVolFactor:  1,
		ProbeTicks:      2,
		ProbeSpread:     0.08,

		CancelLast:        true,
		OfferPremium:      0, // card #95: was 1
		BufferTicks:       1,
		BufferAdjustTicks: 3,
		SupplyMargin:      0.05,
		MaxTranches:       3,
		MinTranche:        5,
		DurCap:            0,
		FallbackDur:       5,
		CashReserve:       200,
		AvoidTicks:        3,
		BlindAfterTicks:   2,

		PenaltyPrior:       core.DefCancelPenaltyPct,
		Tick0Premium:       3, // card #95: was 2
		UncontestedPremium: 0,
		BusyPremium:        0, // card #95: was 2
		BusyUtil:           0.6,
		MinCashDur:         5,
		MaxPremium:         2, // card #95: was 6
		PremDecayTicks:     10,
		RoomDemandFrac:     0.5,
		FreeSlack:          0.1,
		TrancheQty:         80,
		MaxQueueCancels:    2,
		EndOverrun:         true,
		FreeCancelPct:      5,

		OverflowSizing:       true,
		ActiveOverflowCancel: false,
		Tick0PenProbe:        true,
		FreedSlotRenew:       false,
		FreedSlotPLose:       0.08,
		ExactQueueCancel:     false,
		SoftEndgame:          false,
		QueuedVisibility:     true,

		SoftHiddenHorizon:    true,
		CensoredRatingUpdate: true,
		AsymCapDip:           true,
		JointOwnZones:        true,
		ZeroStockMaxShield:   true,
		UsePublicPrice:       true,
		StockoutInvertCal:    false,
		PublicCalibrate:      false,
		EdgeRiding:           false,
		RivalDrainWeight:     0,

		HighPenGuard:     true,
		LowCashT0:        true,
		Slot1BudgetGuard: true,
		RankAwarePart:    true,

		LowCashRef:    100_000, // card #125: inert at the server default (100k start)
		LowCashWCExp:  1,
		SlotEndRounds: 5, // card #125: inert at the server default (2 stores per house)

		ScaleCalibrate: false,

		WhaleFlagFrac:    0,
		WhaleFlagCapMult: 1.5,
		LadderOrders:     48,
		// I18 (card #139 gauntlet): ladder-sq-v2 on by default (= params/ladder-sq-v2.json): +2.41 % [1.55, 3.27]
		// paired total score at T=500 over 30 rooms (3,404 episodes), no room loss.
		LadderPrice:    2,
		RivalCond:      2,
		LadderFitFloor: 0.1,
		LadderFitScope: 1,
		// card #147: the ladder off on maps with fewer than 1.75 stores per house (card #139's sweep: I18 -1.5 % at
		// 1.25, -1.7 % at 1.5, +0.4 % at 2.0, +2.8 %* at 3.0 stores per house; -2.7 %* on the 20-house scrim maps).
		LadderMinSph: 1.75,

		CostPremium:  1,
		PremEvidence: false,

		PremSwitch:         true,
		ScarceOfferPremium: 1,
		ScarceBusyPremium:  2,
		ScarceMaxPremium:   6,

		DomLiftMax:     0.95, // card #131 (team/reports/trial/dominant-store.md): on by default
		DomRatioLo:     1.25,
		DomRatioHi:     4,
		DomKeepRatio:   3,
		DomFullBid:     true,
		DomFirstLeadMs: 700,
		DomLeadRatio:   3,

		Top1Frac:      0, // card #148: off by default (a between-round switch: --set top1Frac=0.835)
		Top1FloorFrac: 0.72,
		Top1Standout:  1.25,
		Top1Slot2Frac: 0.17,
		Top1AccFrac:   0.5,
		Top1HeatFrac:  0.48,
		Top1HeatCash:  0.55,
		Top1HeatK:     2,
		Top1CheapN:    0,
		Top1MinG:      0,

		ConcFrac:          0, // card #159: off by default (params/c159-*.json turn it on)
		ConcPremMult:      1.6,
		ConcTopFrac:       0.75,
		ConcRichFrac:      0.7,
		ConcRichPer:       1,
		ConcHeatFrac:      0.65,
		ConcHeatN:         1,
		ConcWindow:        3,
		ConcFloorQ:        0.5,
		ConcReserveWC:     1,
		ConcLeftMax:       0.05,
		ConcJitterFrac:    0,
		ConcHeatTopK:      0,
		ConcSnipeHeat:     false, // card #169: off = #159 as merged; params/antisnipe*.json turn it on
		ConcSnipeSeen:     0.5,
		ConcSnipeAnswerMs: 400,

		HarvFloorLo:  0, // card #168: off by default (params/c168-*.json turn it on)
		HarvFloorHi:  0.05,
		HarvFloorMul: 1.15,
		HarvGoodFrac: 0.8,

		PartnerCapFrac:   0, // card #166: off by default (params/c166-*.json turn it on)
		PartnerShare:     0.95,
		PartnerHeatN:     3,
		PartnerWindow:    4,
		PartnerFloorFrac: 0.03,
		PartnerFreeFrac:  0.82,
		PartnerReserveWC: 1,
		PartnerRichPer:   0,
		Slot2HeatN:       0,
		ShadeMult:        0, // card #166: off by default
		ShadeQ:           0.75,
		ShadeK:           4,
		ShadeBand:        0.5,
		ShadeMinN:        3,
		ShadeSpare:       2,

		DumpShield:       false,
		DumpShieldFrac:   1.0,
		DumpShieldMaxRun: 4,

		CheapPartnerTol:  0.65,
		TightSupply:      false, // card #153: off = main; bot/params/c153-*.json turn it on
		TightUtil:        0.8,
		TightMissTicks:   10,
		TightTrancheQty:  20,
		TightMaxTranches: 8,
		TightBumpStart:   0, // card #153: +1 up front measured -3.3 % vs 0 on the s40 stress room (premiums mostly idle, #95)
		TightBumpStep:    1,
		TightDecayTicks:  2, // card #153: s40 stress +6.1 % at 2, +5.5 % at 5, +4.7 % at 10 (a long-lived premium is mostly idle, #95)

		TightFix:      false, // card #163: off = #153 as merged; bot/params/c163-*.json turn it on
		TightMinDur:   10,
		TightDecayMax: 0,
	}
}

// ParseParams reads a parameter object on top of the defaults.
func ParseParams(raw json.RawMessage) (Params, error) {
	p := DefaultParams()
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return p, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("spice params: %w", err)
	}
	return p, p.validate()
}

func (p Params) validate() error {
	switch {
	case p.Alpha < 0, p.SnipeShade < 0, p.SnipeShade > 1, p.RepWeight < 0, p.MaxUndercut < 0, p.MaxUndercut >= 1,
		p.AvgSmooth < 0, p.AvgSmooth > 1, p.ShieldFactor < 1, p.BufferAdjustTicks <= 0, p.MaxTranches < 1,
		p.MinTranche < 1, p.DefaultTicks < 1, p.FallbackDur < 2, p.WorkingCapitalTicks < 1, p.SnipeLeadMs < 0,
		p.PriorAvgFrac <= 0, p.PriorAvgFrac >= 1, p.ValueRealization <= 0, p.FirstStoreBudgetFrac <= 0,
		p.FirstStoreBudgetFrac > 1, p.RivalVolFactor < 0, p.RepHorizonGame < 0, p.NoSaleRescue < 0, p.PenaltyPrior < 0, p.PenaltyPrior > 100, p.Tick0Premium < 0,
		p.UncontestedPremium < 0, p.MaxPremium < 0, p.CostPremium < 0, p.PremDecayTicks < 1,
		p.ScarceOfferPremium < 0, p.ScarceBusyPremium < 0, p.ScarceMaxPremium < 0, p.RoomDemandFrac <= 0, p.FreeSlack < 0,
		p.FreeSlack >= 1, p.TrancheQty < 1, p.MaxQueueCancels < 0, p.AvoidTicks < 0,
		p.FreeCancelPct < 0, p.FreeCancelPct > 100,
		p.AuctionRefTicks < 0, p.OverlapDiscount < 0, p.OverlapDiscount > 1.5,
		p.MonopolyBonus < 0, p.MonopolyBonus > 1, p.SnipeRTTMult < 0, p.SnipeFailsafeN < 0, p.SnipeMissWindow < 0, p.SnipeMissWindow > 50,
		p.GuardSlotMargin < 1, p.GuardFailsafeRounds < 0, p.GuardWantTol < 0, p.GuardWantTol >= 1,
		p.GuardDisciplineSlack < 0, p.GuardMu < 0, p.GuardAlphaMax < 0, p.GuardCompTol < 0,
		p.GuardEndReserve < 0, p.GuardLossLimit < 0,
		p.HiddenTargetMs < 0, p.HiddenTargetMs > 2000, p.SnipeTailMarginMs < 0, p.SnipeTailMarginMs > 2000, p.AuctionHorizon <= 0, p.SealedBidSigma <= 0,
		p.WinProbPrior <= 0, p.WinProbPrior > 1,
		p.FreedSlotPLose < 0, p.FreedSlotPLose > 1,
		p.RivalDrainWeight < 0, p.RivalDrainWeight > 1, math.IsNaN(p.RivalDrainWeight),
		p.RewardScalePrior < 0, p.NoSaleDescentAfter < 0, p.PenScalePrior < 0, p.DeltaScalePrior < 0, p.ElasticityKPrior < 0, p.DemandPerCustPrior < 0,
		p.WhaleFlagFrac < 0, p.WhaleFlagFrac >= 1, p.WhaleFlagCapMult < 0, p.WhaleFlagMaxSnipe < 0, p.WhaleFlagMinSnipe < 0,
		p.LadderPrice < 0, p.LadderPrice > 2, p.LadderOrders < 0, p.RivalCond < 0, p.RivalCond > 7,
		p.LadderFitFloor < 0, p.LadderFitFloor >= 1, math.IsNaN(p.LadderFitFloor), p.LadderFitScope < 0, p.LadderFitScope > 2,
		p.LadderMinSph < 0, math.IsNaN(p.LadderMinSph),
		p.SealFloorMu < 0, p.SealFloorMu > 1, math.IsNaN(p.SealFloorMu), p.TopLiftFrac < 0, p.TopLiftFrac > 1,
		math.IsNaN(p.TopLiftFrac),
		p.DomLiftMax < 0, p.DomLiftMax > 1, math.IsNaN(p.DomLiftMax), p.DomRatioLo < 1, math.IsNaN(p.DomRatioLo),
		p.DomRatioHi < p.DomRatioLo, math.IsNaN(p.DomRatioHi), p.DomKeepRatio < 0, math.IsNaN(p.DomKeepRatio),
		p.DomKeepRatio > 0 && p.DomKeepRatio < 1, p.DomFirstLeadMs < 0, p.DomFirstLeadMs > 5000,
		p.DomLeadRatio < 1, math.IsNaN(p.DomLeadRatio),
		!(p.Top1Frac >= 0 && p.Top1Frac <= 1), !(p.Top1FloorFrac >= 0 && p.Top1FloorFrac <= 1),
		!(p.Top1Standout >= 1), !(p.Top1Slot2Frac >= 0 && p.Top1Slot2Frac <= 1),
		!(p.Top1AccFrac >= 0 && p.Top1AccFrac <= 1), !(p.Top1HeatFrac >= 0 && p.Top1HeatFrac <= 1),
		!(p.Top1HeatCash >= 0 && p.Top1HeatCash <= 1), p.Top1HeatK < 0, p.Top1CheapN < 0, p.Top1MinG < 0,
		!(p.ConcFrac >= 0 && p.ConcFrac <= 1), !(p.ConcPremMult >= 0), !(p.ConcTopFrac >= 0 && p.ConcTopFrac <= 1),
		!(p.ConcRichFrac >= 0 && p.ConcRichFrac <= 1), !(p.ConcRichPer >= 0), !(p.ConcHeatFrac >= 0 && p.ConcHeatFrac <= 1),
		p.ConcHeatN < 0, p.ConcWindow < 1, !(p.ConcFloorQ >= 0 && p.ConcFloorQ <= 1), !(p.ConcReserveWC >= 0),
		!(p.ConcLeftMax >= 0 && p.ConcLeftMax <= 1), !(p.ConcJitterFrac >= 0 && p.ConcJitterFrac <= 0.1), p.ConcHeatTopK < 0,
		!(p.PartnerCapFrac >= 0 && p.PartnerCapFrac <= 1), !(p.PartnerShare >= 0), p.PartnerHeatN < 0, p.PartnerWindow < 1,
		!(p.PartnerFloorFrac >= 0 && p.PartnerFloorFrac <= 1), !(p.PartnerFreeFrac >= 0 && p.PartnerFreeFrac <= 1),
		!(p.PartnerReserveWC >= 0), !(p.PartnerRichPer >= 0), p.Slot2HeatN < 0, !(p.ShadeMult >= 0), !(p.ShadeQ >= 0 && p.ShadeQ <= 1), p.ShadeK < 1,
		!(p.ShadeBand >= 0), p.ShadeMinN < 1, p.ShadeSpare < 0,
		!(p.HarvFloorLo >= 0 && p.HarvFloorLo <= 0.5), !(p.HarvFloorHi >= 0 && p.HarvFloorHi <= 0.5), !(p.HarvFloorMul >= 0),
		!(p.HarvGoodFrac >= 0), p.Fix170 < 0 || p.Fix170 > 31,
		p.LowCashRef < 0, p.LowCashWCExp < 0, math.IsNaN(p.LowCashWCExp), p.SlotEndRounds < 0,
		p.DumpShieldFrac <= 0, p.DumpShieldFrac > 10, math.IsNaN(p.DumpShieldFrac), p.DumpShieldMaxRun < 1,
		p.TightUtil < 0, p.TightUtil > 1, math.IsNaN(p.TightUtil), p.TightMissTicks < 0, p.TightTrancheQty < 1,
		p.TightMaxTranches < 1, p.TightBumpStart < 0, p.TightBumpStep < 0, p.TightDecayTicks < 1,
		p.TightMinDur < 0, p.TightDecayMax < 0:
		return fmt.Errorf("spice params: a value is out of range: %+v", p)
	}
	if p.CheapPartnerFrac < 0 || p.CheapPartnerFrac >= 1 || math.IsNaN(p.CheapPartnerFrac) || // card #135
		p.CheapPartnerTol < 0 || p.CheapPartnerTol > 1 || math.IsNaN(p.CheapPartnerTol) {
		return fmt.Errorf("spice params: cheapPartnerFrac must be in [0, 1), cheapPartnerTol in [0, 1]: %+v", p)
	}
	return nil
}
