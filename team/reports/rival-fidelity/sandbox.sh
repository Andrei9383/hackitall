#!/bin/sh
# Run a rival's ORIGINAL code against our port, locally, never on the lab (cards #118-#120; recipe of #102 §3).
#
#   sandbox.sh build-go <their-go-module-dir> <pkg> <out-binary>
#       go build their module inside bubblewrap: network unshared, no module downloads (GOPROXY=off,
#       -mod=readonly or -mod=vendor), only the module copied in read-only, empty /tmp, cleared environment, no
#       $HOME. The binary's directory must be new or empty (not the repo or $HOME): it is the only writable bind.
#   sandbox.sh match <out-dir> [fidelity.py args...]
#       stage the server jar, our bot binary, the harness and the maps into <out-dir>/stage, then run
#       fidelity.py inside bubblewrap: every namespace unshared (network = loopback only), no home directory,
#       empty /run /var /tmp, cleared environment. The game server, their bot and ours all run in there.
#       fidelity.py first checks that TCP, UDP and DNS to the outside fail, and stops if any succeeds.
#
# Their code is read through `gh api` only and copied OUTSIDE our repo (a scratch directory); it is never cloned
# into the repo or a worktree, and their install scripts are never run. No keys or secrets of ours go inside.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../../.." && pwd)

base_bwrap() {
	# Shared read-only system; nothing from $HOME except what is bound explicitly by the caller.
	echo bwrap --unshare-all --die-with-parent --new-session --clearenv \
		--ro-bind /usr /usr --symlink usr/lib /lib --symlink usr/lib64 /lib64 --symlink usr/bin /bin \
		--symlink usr/sbin /sbin --ro-bind-try /etc/alternatives /etc/alternatives --ro-bind-try /etc/java-openjdk /etc/java-openjdk \
		--proc /proc --dev /dev --tmpfs /tmp --tmpfs /run --tmpfs /var \
		--setenv PATH /usr/bin --setenv LANG C.UTF-8
}

case "${1:-}" in
build-go)
	src=$(cd "$2" && pwd); pkg=$3; outbin=$4
	# The only read-write bind: a dedicated output directory, created here or already empty.
	d=$(dirname "$outbin")
	outdir=$(cd "$(dirname "$d")" && pwd)/$(basename "$d")
	case "$outdir" in "$REPO"|"$REPO"/*) echo "refusing output dir $outdir (inside the repo)" >&2; exit 2 ;; esac
	mkdir -p "$outdir"; outdir=$(cd "$outdir" && pwd)
	case "$outdir" in /|"$REPO"|"$REPO"/*|"${HOME:-/}") echo "refusing output dir $outdir (use an empty scratch dir)" >&2; exit 2 ;; esac
	[ -z "$(ls -A "$outdir")" ] || { echo "output dir $outdir is not empty" >&2; exit 2; }
	modflag=-mod=readonly; [ -d "$src/vendor" ] && modflag=-mod=vendor
	# shellcheck disable=SC2046
	$(base_bwrap) --ro-bind "$src" /src --bind "$outdir" /out --chdir /src \
		--setenv GOCACHE /tmp/gocache --setenv GOPATH /tmp/gopath --setenv GOPROXY off --setenv GOFLAGS "$modflag" \
		--setenv GOTOOLCHAIN local --setenv CGO_ENABLED 0 --setenv GOTELEMETRY off \
		go build -o "/out/$(basename "$outbin")" "$pkg"
	;;
match)
	out=$(mkdir -p "$2" && cd "$2" && pwd); shift 2
	stage="$out/stage"
	mkdir -p "$stage/arena" "$stage/maps" "$out/run"
	tc() { python3 -c "import sys; sys.path.insert(0, sys.argv[1]); import toolchain; print(toolchain.$1())" "$REPO/arena"; }
	cp "$(tc server_jar)" "$stage/game-server.jar"
	# the toolchain's JDK (>= 25: the system one or the cached Temurin), bound read-only at /jdk
	jdk=$(cd "$(tc java_home)" && pwd -P)
	(cd "$REPO/bot" && go build -o "$stage/ourbot" ./cmd/bot)
	cp "$REPO/arena/arena.py" "$REPO/arena/toolchain.py" "$stage/arena/"
	cp "$HERE/fidelity.py" "$stage/"
	cp "$REPO"/bot/maps/suite/*.zip "$stage/maps/"
	# their binaries/packages: put them in $out/their before calling (build-go writes there)
	[ -d "$out/their" ] || { echo "missing $out/their (their built bot)" >&2; exit 2; }
	# shellcheck disable=SC2046
	$(base_bwrap) --ro-bind "$stage" /stage --ro-bind "$out/their" /their --bind "$out/run" /out --chdir /out \
		--ro-bind "$jdk" /jdk --setenv FIDELITY_JAVA /jdk/bin/java \
		python3 -I /stage/fidelity.py --out /out "$@"
	;;
*)
	sed -n 2,15p "$0"; exit 2
	;;
esac
