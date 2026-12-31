"""Check-runner contracts, using owned temporary trees and command shims."""

import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
GATES = [
    ["gofmt", "-l", "cmd", "internal"],
    ["go", "vet", "./..."],
    ["go", "test", "-race", "-timeout", "20m", "./..."],
    ["python3", "-m", "unittest", "discover", "-s", "scripts", "-p", "test_*.py"],
    ["npm", "--prefix", "web", "run", "typecheck"],
    ["npm", "--prefix", "web", "run", "test"],
    ["npm", "--prefix", "web", "run", "build"],
    ["git", "diff", "--check"],
]
VERSIONS = [["go", "version"], ["node", "--version"], ["npm", "--version"]]
SHIM = r'''
import json
import os
import sys
from pathlib import Path

name = Path(sys.argv[0]).name
args = sys.argv[1:]
if name == "python3" and args == ["scripts/check.py"]:
    os.execv(sys.executable, [sys.executable, *args])
command = [name, *args]
with open(os.environ["CHECK_LOG"], "a") as log:
    log.write(json.dumps(command) + "\n")
versions = {
    "go": "go version go1.26.1 synthetic/fixture",
    "node": "v24.15.0",
    "npm": "11.9.0",
}
if args in (["version"], ["--version"]):
    print(os.environ.get("CHECK_VERSION_" + name, versions[name]))
    sys.exit(0)
if json.dumps(command) == os.environ.get("CHECK_FAIL"):
    print("synthetic command failure", file=sys.stderr)
    sys.exit(7)
if name == "gofmt" and os.environ.get("CHECK_FORMAT_DIFF"):
    print("cmd/fixture.go")
if name == "npm" and args == ["--prefix", "web", "run", "typecheck"] and os.environ.get("CHECK_REAL_NPM"):
    os.execv(os.environ["CHECK_REAL_NPM"], [os.environ["CHECK_REAL_NPM"], *args])
'''


class CheckTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        for directory in ("scripts", "cmd", "internal", "web/node_modules/.bin", "tools"):
            (self.root / directory).mkdir(parents=True, exist_ok=True)
        for name in ("Makefile", "scripts/check.py", "go.mod"):
            shutil.copyfile(ROOT / name, self.root / name)
        (self.root / "cmd/fixture.go").write_text("package main\n\nfunc main() {}\n")
        for name in ("vue-tsc", "vitest", "vite"):
            (self.root / "web/node_modules/.bin" / name).touch()
        for name in ("go", "gofmt", "node", "npm", "git", "python3"):
            path = self.root / "tools" / name
            path.write_text(f"#!{sys.executable}\n" + SHIM)
            path.chmod(0o755)
        self.env = dict(os.environ)
        # Isolate nested make invocations from the caller's flags/jobserver.
        for key in ("MAKEFLAGS", "MFLAGS", "MAKELEVEL"):
            self.env.pop(key, None)
        self.env.update(
            PATH=str(self.root / "tools") + os.pathsep + os.environ["PATH"],
            CHECK_LOG=str(self.root / "commands.jsonl"),
        )

    def run_check(self):
        return subprocess.run(
            ["make", "-j4", "check"], cwd=self.root, env=self.env,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
        )

    def commands(self):
        path = self.root / "commands.jsonl"
        return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []

    def test_exact_order_no_install_or_format_and_source_unchanged(self):
        sources = {name: (self.root / name).read_bytes() for name in (
            "Makefile", "scripts/check.py", "go.mod", "cmd/fixture.go",
        )}
        result = self.run_check()
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertEqual(self.commands(), VERSIONS + GATES)
        for name, content in sources.items():
            self.assertEqual((self.root / name).read_bytes(), content)

    def test_each_gate_failure_stops_later_commands(self):
        for index, command in enumerate(GATES):
            with self.subTest(command=command):
                Path(self.env["CHECK_LOG"]).unlink(missing_ok=True)
                self.env["CHECK_FAIL"] = json.dumps(command)
                result = self.run_check()
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertIn("synthetic command failure", result.stdout)
                self.assertEqual(self.commands(), VERSIONS + GATES[:index + 1])

    def test_gofmt_output_is_a_failure_even_with_zero_exit(self):
        self.env["CHECK_FORMAT_DIFF"] = "1"
        result = self.run_check()
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn("cmd/fixture.go", result.stdout)
        self.assertIn("Go formatting differs", result.stdout)
        self.assertEqual(self.commands(), VERSIONS + GATES[:1])

    def test_real_gofmt_failure_does_not_format_source(self):
        path = self.root / "tools/gofmt"
        path.unlink()
        gofmt = shutil.which("gofmt")
        assert gofmt, "gofmt is required for the check-runner regression tests"
        path.symlink_to(gofmt)
        source = self.root / "cmd/fixture.go"
        for content, diagnostic in (
            ("package main\nfunc main(){println(1)}\n", "Go formatting differs"),
            ("package main\nfunc main(\n", "check failed:"),
        ):
            with self.subTest(content=content):
                source.write_text(content)
                Path(self.env["CHECK_LOG"]).unlink(missing_ok=True)
                result = self.run_check()
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertIn(diagnostic, result.stdout)
                self.assertEqual(source.read_text(), content)
                self.assertEqual(self.commands(), VERSIONS)

    def test_toolchain_floors_fail_before_gates(self):
        for tool, version, floor in (
            ("go", "go version go1.26.0 synthetic/fixture", "1.26.1"),
            ("node", "v24.14.0", "24.15.0"),
            ("npm", "10.9.0", "11.0.0"),
            ("node", "v24.15.0-rc.1", "24.15.0"),
        ):
            with self.subTest(tool=tool, version=version):
                Path(self.env["CHECK_LOG"]).unlink(missing_ok=True)
                key = "CHECK_VERSION_" + tool
                self.env[key] = version
                result = self.run_check()
                del self.env[key]
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertIn(f">= {floor} required", result.stdout)
                self.assertFalse(any(command in GATES for command in self.commands()))

    def test_go_floor_follows_go_mod(self):
        (self.root / "go.mod").write_text("module synthetic\n\ngo 1.27.2\n")
        result = self.run_check()
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn("Go >= 1.27.2 required", result.stdout)
        self.assertEqual(self.commands(), VERSIONS[:1])

    def test_newer_toolchains_are_accepted(self):
        self.env.update(CHECK_VERSION_go="go version go1.27.0 synthetic/fixture",
                        CHECK_VERSION_node="v25.0.0", CHECK_VERSION_npm="12.0.0")
        result = self.run_check()
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertEqual(self.commands(), VERSIONS + GATES)

    def test_missing_web_dependencies_require_explicit_setup(self):
        shutil.rmtree(self.root / "web/node_modules")
        result = self.run_check()
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn("run npm --prefix web ci explicitly first", result.stdout)
        self.assertEqual(self.commands(), VERSIONS)
        self.assertFalse((self.root / "web/node_modules").exists())

    def test_real_type_error_stops_before_vitest_and_build(self):
        # The real compiler reads a tiny owned project, never application state.
        shutil.rmtree(self.root / "web/node_modules")
        (self.root / "web/node_modules").symlink_to(ROOT / "web/node_modules", target_is_directory=True)
        (self.root / "tools/node").unlink()
        npm = shutil.which("npm")
        assert npm, "npm is required for the check-runner regression tests"
        self.env["CHECK_REAL_NPM"] = npm
        (self.root / "web/package.json").write_text(json.dumps({
            "private": True, "scripts": {"typecheck": "vue-tsc --build"},
        }))
        (self.root / "web/tsconfig.json").write_text(json.dumps({
            "compilerOptions": {"noEmit": True, "types": [], "strict": True},
            "include": ["fixture.ts"],
        }))
        source = self.root / "web/fixture.ts"
        content = 'const count: number = "not a number";\n'
        source.write_text(content)
        result = self.run_check()
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn("error TS2322", result.stdout)
        self.assertEqual(source.read_text(), content)
        self.assertEqual(self.commands(), [VERSIONS[0], VERSIONS[2]] + GATES[:5])

    def test_ci_and_documented_gates_share_make_check(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        verify = workflow.split("  verify:\n", 1)[1].split("\n  docker:\n", 1)[0]
        runs = [line.strip() for line in verify.splitlines() if line.strip().startswith("run:")]
        self.assertEqual(runs, ["run: npm --prefix web ci", "run: make check", "run: |"])
        self.assertIn("web/node_modules/.bin/playwright install --with-deps --only-shell chromium", verify)
        self.assertIn("make build\n          npm --prefix web run test:nfo", verify)
        scripts = json.loads((ROOT / "web/package.json").read_text())["scripts"]
        for scenario in ("e2e/movie-nfo.mjs", "e2e/tv-edit.mjs"):
            self.assertIn(scenario, scripts["test:nfo"].split())
        self.assertIn("npm --prefix web run test:rename\n          npm --prefix web run test:password", verify)
        self.assertIn("e2e/rename.mjs", scripts["test:rename"].split())
        self.assertIn("npm --prefix web run test:password", verify)
        self.assertIn("e2e/password.mjs", scripts["test:password"].split())
        self.assertIn("name: Go and web checks", verify)
        self.assertIn('node-version: "24.15.0"', verify)
        self.assertIn("go-version-file: go.mod", verify)
        docs = (ROOT / "docs/development.md").read_text().split("## Checks\n", 1)[1]
        self.assertIn("make check", docs)
        self.assertIn("npm --prefix web run test:nfo", docs)
        self.assertIn("npm --prefix web run test:rename", docs)
        self.assertIn("npm --prefix web run test:password", docs)
        previous = -1
        for command in (
            "files=$(gofmt -l cmd internal)", "go vet ./...", "go test -race -timeout 20m ./...",
            "python3 -m unittest discover -s scripts -p 'test_*.py'",
            "npm --prefix web run typecheck", "npm --prefix web run test",
            "npm --prefix web run build", "git diff --check",
        ):
            position = docs.index(command)
            self.assertGreater(position, previous)
            previous = position


if __name__ == "__main__":
    unittest.main()
