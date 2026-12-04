"""Java 25 + Maven + the built game-server jar, installed once per machine and cached.

Lab sandboxes have Python and uv but no Java. This downloads a JDK and Maven into a cache shared by
every job on the machine (/cache in the sandbox, ~/.cache elsewhere), then builds spicerush/game-server
once per source hash. Many jobs starting at once take a file lock, so only one of them downloads/builds.

Stdlib only: it runs before any venv exists.  python arena/toolchain.py  prints the jar path.
"""
from __future__ import annotations

import fcntl
import hashlib
import os
import platform
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
from contextlib import contextmanager
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
GAME_SERVER = REPO / "spicerush" / "game-server"
MAVEN_VERSION = "3.9.9"
MAVEN_URL = f"https://repo1.maven.org/maven2/org/apache/maven/apache-maven/{MAVEN_VERSION}/apache-maven-{MAVEN_VERSION}-bin.tar.gz"
JDK_ARCH = {"x86_64": "x64", "amd64": "x64", "aarch64": "aarch64", "arm64": "aarch64"}.get(platform.machine().lower(), "x64")
JDK_URL = f"https://api.adoptium.net/v3/binary/latest/25/ga/linux/{JDK_ARCH}/jdk/hotspot/normal/eclipse"

# Changes we make to the engine for the arena build only (the vendored source stays as upstream ships it).
# The arena runs games faster than the competition: upstream refuses ticks shorter than 500 ms.
# Game rules are untouched; only how fast the clock may run.
PATCHES = [
    ("src/main/java/com/hackathon/retail/dto/GameInitRequest.java",
     '@Min(value = 500, message = "tickIntervalMs must be at least 500")',
     '@Min(value = 20, message = "tickIntervalMs must be at least 20")'),
]
PATCH_VERSION = "1"


def private_bin_dir() -> Path:
    """A bin directory no other process uses. Lab sandboxes share /cache and all run as the same pid, so a
    directory named after the pid is shared and gets deleted under a run that is still starting."""
    import uuid
    d = tools_dir() / "bin" / f"{os.getpid()}-{uuid.uuid4().hex[:12]}"
    d.mkdir(parents=True, exist_ok=True)
    return d


def tools_dir() -> Path:
    if os.environ.get("SPICERUSH_TOOLS"):
        d = Path(os.environ["SPICERUSH_TOOLS"])
    elif os.path.isdir("/cache") and os.access("/cache", os.W_OK):
        d = Path("/cache/spicerush")  # the lab sandbox's per-machine cache
    else:
        d = Path(os.environ.get("XDG_CACHE_HOME", Path.home() / ".cache")) / "spicerush"
    d.mkdir(parents=True, exist_ok=True)
    return d


@contextmanager
def locked(name: str):
    with open(tools_dir() / f".{name}.lock", "w") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(f, fcntl.LOCK_UN)


def log(msg: str) -> None:
    print(f"[toolchain] {msg}", file=sys.stderr, flush=True)


def _fetch_tar(url: str, dest: Path) -> None:
    """Download a .tar.gz and unpack its single top folder as dest (atomically)."""
    log(f"downloading {url}")
    tmp = Path(tempfile.mkdtemp(dir=dest.parent))
    try:
        archive = tmp / "a.tar.gz"
        req = urllib.request.Request(url, headers={"User-Agent": "hackitall-arena"})
        with urllib.request.urlopen(req, timeout=600) as r, open(archive, "wb") as f:
            shutil.copyfileobj(r, f)
        with tarfile.open(archive) as t:
            try:
                t.extractall(tmp / "x", filter="data")
            except TypeError:  # Python < 3.11.4 (Debian bookworm's 3.11.2 in the lab sandbox); official archives only
                t.extractall(tmp / "x")
        (top,) = list((tmp / "x").iterdir())
        top.rename(dest)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def _java_major(java: str) -> int:
    try:
        out = subprocess.run([java, "-version"], capture_output=True, text=True, timeout=30).stderr
        v = out.split('"')[1]
        return int(v.split(".")[0])
    except Exception:
        return 0


def java_home() -> Path:
    """A JDK >= 25: JAVA_HOME or the system one if new enough, else a cached Temurin 25."""
    for cand in [os.environ.get("JAVA_HOME"), os.path.dirname(os.path.dirname(os.path.realpath(shutil.which("java") or "/x/x")))]:
        if cand and (Path(cand) / "bin" / "javac").exists() and _java_major(str(Path(cand) / "bin" / "java")) >= 25:
            return Path(cand)
    dest = tools_dir() / "jdk-25"
    with locked("jdk"):
        if not (dest / "bin" / "java").exists():
            _fetch_tar(JDK_URL, dest)
    return dest


def maven() -> Path:
    dest = tools_dir() / f"maven-{MAVEN_VERSION}"
    with locked("maven"):
        if not (dest / "bin" / "mvn").exists():
            _fetch_tar(MAVEN_URL, dest)
    return dest / "bin" / "mvn"


def source_hash() -> str:
    h = hashlib.sha256(PATCH_VERSION.encode())
    for p in sorted(GAME_SERVER.rglob("*")):
        rel = p.relative_to(GAME_SERVER)
        if p.is_file() and rel.parts[0] not in ("target", "logs"):
            h.update(str(rel).encode())
            h.update(p.read_bytes())
    return h.hexdigest()[:16]


def server_jar() -> Path:
    """The arena build of the game server, built once per source version."""
    jar = tools_dir() / "jars" / f"game-server-{source_hash()}.jar"
    if jar.exists():
        return jar
    jh, mvn = java_home(), maven()
    with locked("build"):
        if jar.exists():
            return jar
        build = Path(tempfile.mkdtemp(dir=tools_dir()))
        try:
            src = build / "game-server"
            shutil.copytree(GAME_SERVER, src, ignore=shutil.ignore_patterns("target", "logs"))
            for rel, old, new in PATCHES:
                f = src / rel
                text = f.read_text()
                if old not in text:
                    raise SystemExit(f"[toolchain] patch no longer applies to {rel}: upstream changed; update arena/toolchain.py PATCHES")
                f.write_text(text.replace(old, new))
            log("building the game server (first time on this machine takes a few minutes)")
            env = {**os.environ, "JAVA_HOME": str(jh), "PATH": f"{jh / 'bin'}:{os.environ.get('PATH', '')}"}
            subprocess.run([str(mvn), "-q", "-B", f"-Dmaven.repo.local={tools_dir() / 'm2'}", "-DskipTests", "package"],
                           cwd=src, env=env, check=True)
            built = [p for p in (src / "target").glob("*.jar") if not p.name.endswith("-plain.jar")]
            jar.parent.mkdir(parents=True, exist_ok=True)
            tmp = jar.with_suffix(".tmp")
            shutil.copy(built[0], tmp)
            tmp.rename(jar)
            log(f"built {jar}")
        finally:
            shutil.rmtree(build, ignore_errors=True)
    return jar


def java() -> Path:
    return java_home() / "bin" / "java"


def _go_minor(go: str) -> int:
    try:
        v = subprocess.run([go, "env", "GOVERSION"], capture_output=True, text=True, timeout=30).stdout.strip()
        return int(v.removeprefix("go").split(".")[1].split("-")[0])
    except Exception:
        return 0


def go() -> Path:
    """A Go >= 1.22: the system one if new enough, else the latest stable release, cached."""
    sys_go = shutil.which("go")
    if sys_go and _go_minor(sys_go) >= 22:
        return Path(sys_go)
    dest = tools_dir() / "go"
    with locked("go"):
        if not (dest / "bin" / "go").exists():
            version = GO_FALLBACK
            try:
                import json
                with urllib.request.urlopen("https://go.dev/dl/?mode=json", timeout=30) as r:
                    version = next(x["version"] for x in json.load(r) if x.get("stable"))
            except Exception as e:
                log(f"could not ask go.dev for the latest Go ({e}); using {version}")
            _fetch_tar(f"https://go.dev/dl/{version}.linux-{'arm64' if JDK_ARCH == 'aarch64' else 'amd64'}.tar.gz", dest)
    return dest / "bin" / "go"


GO_FALLBACK = "go1.25.5"


def go_env() -> dict:
    """Build caches shared by every job on the machine."""
    return {**os.environ, "GOCACHE": str(tools_dir() / "gocache"), "GOMODCACHE": str(tools_dir() / "gomod"),
            "GOFLAGS": "-mod=mod", "CGO_ENABLED": "0", "GOTOOLCHAIN": "local"}


def build_go(module_dir: Path, pkg: str, out: Path) -> Path:
    """go build module_dir/pkg into out (a few seconds once the cache is warm)."""
    out.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run([str(go()), "build", "-o", str(out), pkg], cwd=module_dir, env=go_env(), check=True)
    return out


if __name__ == "__main__":
    print(server_jar())
    print(java())
    print(go())
