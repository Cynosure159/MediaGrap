"""The shared, sequential local/CI gate; never installs or formats source."""

import re
import shlex
import shutil
import subprocess
import sys
from pathlib import Path

COMMANDS = (
    ("gofmt", "-l", "cmd", "internal"),
    ("go", "vet", "./..."),
    # Race-instrumented SQLite packages can exceed the 10m default on a loaded
    # CI runner while still making progress.
    ("go", "test", "-race", "-timeout", "20m", "./..."),
    ("python3", "-m", "unittest", "discover", "-s", "scripts", "-p", "test_*.py"),
    ("npm", "--prefix", "web", "run", "typecheck"),
    ("npm", "--prefix", "web", "run", "test"),
    ("npm", "--prefix", "web", "run", "build"),
    ("git", "diff", "--check"),
)


def require_version(command, pattern, minimum, label):
    output = subprocess.check_output(command, text=True).strip()
    print(f"{label}: {output}", flush=True)
    match = re.fullmatch(pattern, output)
    if not match or tuple(int(part or 0) for part in match.groups()) < minimum:
        floor = ".".join(map(str, minimum))
        raise RuntimeError(f"{label} >= {floor} required; select a supported toolchain on PATH")


def preflight():
    for tool in ("go", "gofmt", "node", "npm", "git"):
        if not shutil.which(tool):
            raise RuntimeError(f"missing {tool}; install prerequisites explicitly (docs/development.md)")
    go_version = re.search(r"^go ([0-9]+)\.([0-9]+)(?:\.([0-9]+))?$", Path("go.mod").read_text(), re.M)
    if not go_version:
        raise RuntimeError("cannot read the Go version floor from go.mod")
    require_version(
        ("go", "version"), r"go version go([0-9]+)\.([0-9]+)(?:\.([0-9]+))? \S+",
        tuple(int(part or 0) for part in go_version.groups()), "Go",
    )
    require_version(("node", "--version"), r"v([0-9]+)\.([0-9]+)\.([0-9]+)", (24, 15, 0), "Node")
    require_version(("npm", "--version"), r"([0-9]+)\.([0-9]+)\.([0-9]+)", (11, 0, 0), "npm")
    print(f"Python: {sys.version.split()[0]}", flush=True)
    for tool in ("vue-tsc", "vitest", "vite"):
        if not (Path("web/node_modules/.bin") / tool).is_file():
            raise RuntimeError("missing web dependencies; run npm --prefix web ci explicitly first")


def main():
    try:
        preflight()
        for command in COMMANDS:
            print(f"+ {shlex.join(command)}", flush=True)
            if command[0] == "gofmt":
                # A parser/tool error must fail too, even if stdout is empty.
                result = subprocess.run(command, check=True, text=True, stdout=subprocess.PIPE)
                if result.stdout:
                    print(result.stdout, end="", flush=True)
                    raise RuntimeError("Go formatting differs; run make format deliberately, then review the diff")
            else:
                subprocess.run(command, check=True)
    except (OSError, RuntimeError, subprocess.CalledProcessError) as error:
        print(f"check failed: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
