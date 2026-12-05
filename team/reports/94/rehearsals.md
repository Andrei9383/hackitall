# Card #94: real-engine rehearsals (arena/rehearse.py, 40 stores, 20 houses, 2 s ticks, 10 s rounds, 5 faults; lab --cpus 6 --mem 6G)

| run | variant | owns_stores | priced | no_blind_queue | clean_exit | recovered (slowest) | bids ok/refused/expired (faults) | expired calm/calm-b | net worth faults / calm / calm-b | score_gap |
|---|---|---|---|---|---|---|---|---|---|---|
| 7304 | RC0 s1 | PASS (2/2/2) | PASS | FAIL (5 contracts) | PASS | PASS (3.3s) | 2/0/0 | 0/0 | 215,983 / 241,712 / 245,517 | WARN -11.3% |
| 7305 | RC0 s2 | PASS (2/2/2) | PASS | FAIL (17 contracts) | PASS | PASS (3.3s) | 2/0/0 | 0/0 | 210,714 / 224,023 / 215,411 | WARN -4.1% |
| 7306 | RC0 s3 | PASS (2/2/2) | PASS | FAIL (10 contracts) | PASS | PASS (3.3s) | 2/0/0 | 0/0 | 205,481 / 248,330 / 225,290 | WARN -13.2% |
| 7307 | RC0 s1 spikes | PASS (2/2/2) | PASS | FAIL (11 contracts) | PASS | PASS (4.4s) | 2/0/0 | 0/0 | 192,992 / 234,172 / 200,527 | PASS -11.2% |
| 7308 | RC0 s2 spikes | PASS (2/2/2) | PASS | FAIL (9 contracts) | PASS | PASS (4.6s) | 2/0/0 | 0/0 | 198,273 / 229,821 / 215,895 | WARN -11.0% |
| 7309 | RC0 s3 spikes | PASS (2/2/2) | PASS | FAIL (2 contracts) | PASS | PASS (4.1s) | 2/0/0 | 0/0 | 203,677 / 205,667 / 212,760 | PASS -2.6% |
| 7336 | efde523 s1 | PASS (2/2/2) | PASS | PASS (0 contracts) | FAIL | FAIL (3.9s) | 2/0/0 | 0/0 | 123,904 / 165,474 / 231,671 | WARN -37.6% |
| 7338 | efde523 s2 | PASS (2/2/2) | PASS | FAIL (3 contracts) | FAIL | FAIL (3.7s) | 2/0/0 | 0/0 | 125,801 / 212,369 / 223,451 | WARN -42.3% |
| 7340 | efde523 s3 | PASS (2/2/2) | PASS | FAIL (6 contracts) | FAIL | FAIL (3.7s) | 2/0/0 | 0/0 | 100,825 / 217,861 / 214,788 | WARN -53.4% |
| 7337 | 00e813d s1 | PASS (2/2/2) | PASS | PASS (0 contracts) | PASS | PASS (3.8s) | 2/0/0 | 0/0 | 182,069 / 245,177 / 230,821 | WARN -23.5% |
| 7339 | 00e813d s2 | PASS (2/2/2) | PASS | FAIL (3 contracts) | PASS | PASS (3.6s) | 3/0/0 | 0/0 | 190,145 / 208,235 / 218,567 | WARN -10.9% |
| 7341 | 00e813d s3 | PASS (2/2/2) | PASS | FAIL (2 contracts) | PASS | PASS (3.7s) | 2/0/0 | 0/0 | 201,256 / 219,878 / 233,309 | WARN -11.2% |
| 7342 | ladder-sq-v2 s1 | PASS (2/2/2) | PASS | FAIL (11 contracts) | PASS | PASS (3.5s) | 2/0/0 | 0/0 | 221,181 / 197,718 / 226,089 | PASS +4.4% |
| 7343 | ladder-sq-v2 s2 | PASS (2/2/2) | PASS | FAIL (8 contracts) | PASS | PASS (3.4s) | 2/0/0 | 0/0 | 205,020 / 214,920 / 217,045 | WARN -5.1% |
| 7344 | ladder-sq-v2 s3 | PASS (2/2/2) | PASS | FAIL (8 contracts) | PASS | PASS (3.4s) | 2/0/0 | 0/0 | 234,257 / 232,962 / 228,175 | PASS +1.6% |
| 7345 | ladder-sq-v2 s1 spikes | PASS (2/2/2) | PASS | FAIL (7 contracts) | PASS | PASS (4.2s) | 2/0/0 | 0/0 | 188,819 / 231,012 / 232,565 | WARN -18.5% |
| 7346 | ladder-sq-v2 s2 spikes | PASS (2/2/2) | PASS | FAIL (5 contracts) | PASS | PASS (4.3s) | 2/0/0 | 0/1 | 188,587 / 209,867 / 155,015 | PASS +3.4% |
| 7347 | ladder-sq-v2 s3 spikes | PASS (2/2/2) | PASS | FAIL (3 contracts) | PASS | PASS (4.2s) | 2/0/0 | 0/0 | 184,593 / 220,887 / 217,851 | WARN -15.8% |

spikes = --spikes 0.05:300-800. efde523: second-stream and http-429 never recovered ("NEVER") and exit code None (no clean exit) in all 3 seeds.
