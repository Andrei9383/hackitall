# Insights

What was tried and what we learned. One line each, with the card number.


- #5 Strategy v0 (team/strategy.md): operating profit dominates starting cash (one store ≈ 1,000–1,600 profit/tick on a Default-like map); 12 engine rules R1–R12 to build on; nothing measured yet.
- #8 Fast simulator: 20 houses x 300 ticks in ~4 ms; ~1,000 fifty-tick games/s on 8 cores (`bot/cmd/league`). Not yet checked against the real engine (#15).
- #8 First simulated numbers (Default map, 19 rivals pricing at half the reservation price, not fidelity-checked): one house pricing at the profit-maximizing price (0.68 x reservation) scores 107k vs the field's 77k in a 50-tick game (wins 30 % of games), but in a 300-tick game its rating falls to the 0.5 floor and it scores 285k vs 388k. Price for profit in short games, for reputation in long ones: the game length decides.
- #8 At tick 0 every drill looks empty to everyone: houses that all pick the cheapest one collide, the losers' prepaid contracts sit in the queue and expire (a baseline lost 41k that way and never got stock). Spread or pay a premium at tick 0; cancel a contract that is still queued after one tick.
- #12/#22 Forecast of the room (vanilla-opus in sim, not fidelity-checked): a room of bots like it collides on the cheapest drill at tick 0; a third of their contract money expires in the queue and they sell 40 % of the demand they could. Being the house that does not collide (spread, +premium, cancel what is still queued after a tick) is worth more than any pricing finesse in a short game.
- #12 vanilla-opus prices at the profit-maximizing price: wins short games against half-reservation pricers, loses long ones (its rating sinks to ~0.8). Our pricing must switch on the game length.
