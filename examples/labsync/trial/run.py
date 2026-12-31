#!/usr/bin/env python3
"""Run the labsync mutants (copied from branch phi-journey-trial). Usage, from examples/labsync:

    go build -o /tmp/phicheck github.com/cantwellnc/goop/cmd/phicheck
    python3 trial/run.py /tmp/phicheck [mutant-id ...]

Changes from the phi-journey copy: phicheck runs on every package except the canary,
whose deliberate violations would otherwise appear in every result; `go test ./...`
must also pass for the mutant to count as working code.

For each mutant: apply it, require `go build ./...` and `go vet ./...` to pass, run
`phicheck ./...`, record the diagnostics, save the edit as trial/mutants/<id>.patch and
restore the files. Writes trial/results.json and trial/results.md. The working tree
must be clean in the files the mutants touch.
"""
import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, HERE)
from mutants import MUTANTS  # noqa: E402


def sh(*args):
    p = subprocess.run(args, cwd=ROOT, capture_output=True, text=True)
    return p.returncode, (p.stdout + p.stderr).strip()


def add_import(src, path):
    if re.search(r'^\s*(\w+\s+)?"%s"$' % re.escape(path), src, re.M):
        return src
    return src.replace("import (\n", 'import (\n\t"%s"\n' % path, 1)


def apply(m):
    touched = {}
    for f, anchor, repl in m["edits"]:
        p = os.path.join(ROOT, f)
        src = touched.get(f) or open(p).read()
        n = src.count(anchor)
        if n != 1:
            raise SystemExit("%s: anchor occurs %d times in %s" % (m["id"], n, f))
        touched[f] = src.replace(anchor, repl)
    for f, imps in m.get("imports", {}).items():
        src = touched.get(f) or open(os.path.join(ROOT, f)).read()
        for i in imps:
            src = add_import(src, i)
        touched[f] = src
    for f, src in touched.items():
        open(os.path.join(ROOT, f), "w").write(src)
    sh("gofmt", "-w", *touched)
    return list(touched)


def main():
    phicheck = os.path.abspath(sys.argv[1])
    only = set(sys.argv[2:])
    os.makedirs(os.path.join(HERE, "mutants"), exist_ok=True)
    results = []
    for m in MUTANTS:
        if only and m["id"] not in only:
            continue
        files = apply(m)
        try:
            _, patch = sh("git", "diff", "--", *files)
            open(os.path.join(HERE, "mutants", m["id"] + ".patch"), "w").write(patch + "\n")
            code, out = sh("go", "build", "./...")
            if code == 0:
                code, out = sh("go", "vet", "./...")
            if code != 0:
                results.append(dict(m, build=out, diags=[], exit=None))
                print("%-28s BUILD FAILED\n%s" % (m["id"], out))
                continue
            code, out = sh("go", "test", "-count=1", "./...")
            tests = "pass" if code == 0 else "fail"
            _, pk = sh("go", "list", "./...")
            pkgs = ["./" + p[len("example.com/labsync/"):] for p in pk.split() if not p.endswith("/phicanary")]
            code, out = sh(phicheck, *pkgs)
            diags = [l for l in out.splitlines() if l.strip()]
            results.append(dict(m, diags=diags, exit=code, tests=tests))
            codes = sorted({d.split()[1] for d in diags if len(d.split()) > 1 and d.split()[1].startswith("PHI")})
            print("%-34s exit=%d tests=%s %s" % (m["id"], code, tests, ",".join(codes) or "-"))
        finally:
            sh("git", "checkout", "--", *files)
    for r in results:
        r.pop("edits", None)
    if not only:
        json.dump(results, open(os.path.join(HERE, "results.json"), "w"), indent=1)
        with open(os.path.join(HERE, "results.md"), "w") as f:
            f.write("| Mutant | Leak | Leaks at run time | Expected | Rules fired | Tests | Diagnostics |\n| --- | --- | --- | --- | --- | --- | --- |\n")
            for r in results:
                codes = sorted({d.split()[1] for d in r["diags"] if len(d.split()) > 1 and d.split()[1].startswith("PHI")})
                text = "<br>".join(d.replace("|", "\\|") for d in r["diags"]) or ("build failed" if r.get("build") else "none")
                f.write("| %s | %s | %s | %s | %s | %s | %s |\n" % (r["id"], r["what"].replace("|", "\\|"), r["leaks"], r["expect"],
                                                         ", ".join(codes) or "**none**", r.get("tests", "-"), text))


if __name__ == "__main__":
    main()
