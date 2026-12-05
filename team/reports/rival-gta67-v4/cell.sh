#!/bin/sh
# Card #145: one benchmark cell of team/reports/rival-v3/bench.py, the #118 seeds and cells.
#   sh team/reports/rival-ra7van-v3/cell.sh <suite> <cell> [rooms]
# cells: s1 = strong field, 1 copy, T500 (seed 102100); g4 = gauntlet field, 4 copies, T500 (102400);
#        s1T = strong, 1 copy, T400 + T600 (102150); s1hid = s1 with the map hidden.
set -e
suite=$1; cell=$2; rooms=${3:-gta67-v3,gta67-v4,gta67-v4-adaptive}
case $cell in
  s1)    a="--field strong --copies 1 --seed 102100 --ticks 500" ;;
  g4)    a="--field gauntlet --copies 4 --seed 102400 --ticks 500" ;;
  s1T)   a="--field strong --copies 1 --seed 102150 --ticks 400,600" ;;
  s1hid) a="--field strong --copies 1 --seed 102100 --ticks 500 --map-hidden" ;;
  *) echo "unknown cell $cell" >&2; exit 2 ;;
esac
python3 arena/toolchain.py >/dev/null
exec python3 team/reports/rival-v3/bench.py $a --rooms "$rooms" --suite "$suite" --games 128 --out .lab-out/b
