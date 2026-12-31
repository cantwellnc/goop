#!/usr/bin/env python3
"""Run the phi-journey mutants. Usage, from examples/phi-journey:

    go build -o /tmp/phicheck github.com/cantwellnc/goop/cmd/phicheck   # the goop version go.mod requires
    python3 trial/run.py /tmp/phicheck [mutant-id ...]

For each mutant: apply it, require `go build ./...` and `go vet ./...` to pass, run
`phicheck ./...`, record the diagnostics, save the edit as trial/mutants/<id>.patch and
restore the files. Writes trial/results.json and trial/results.md. The working tree
must be clean in the files the mutants touch. An edit whose anchor is None creates a
new file (removed afterwards); a path may leave the module (../../trusted/...) to edit
goop itself through the replace directive.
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
        if anchor is None:
            if os.path.exists(p):
                raise SystemExit("%s: %s already exists" % (m["id"], f))
            touched[f] = repl
            continue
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
    created = [f for f, a, _ in m["edits"] if a is None]
    for f, src in touched.items():
        os.makedirs(os.path.dirname(os.path.join(ROOT, f)), exist_ok=True)
        open(os.path.join(ROOT, f), "w").write(src)
    sh("gofmt", "-w", *touched)
    if created:
        sh("git", "add", "-N", "--", *created)
    return list(touched), created


def restore(files, created):
    if created:
        sh("git", "rm", "-q", "--cached", "-f", "--", *created)
        for f in created:
            os.remove(os.path.join(ROOT, f))
            d = os.path.dirname(os.path.join(ROOT, f))
            if not os.listdir(d):
                os.rmdir(d)
    rest = [f for f in files if f not in created]
    if rest:
        sh("git", "checkout", "--", *rest)


def main():
    phicheck = os.path.abspath(sys.argv[1])
    only = set(sys.argv[2:])
    os.makedirs(os.path.join(HERE, "mutants"), exist_ok=True)
    results = []
    for m in MUTANTS:
        if only and m["id"] not in only:
            continue
        files, created = apply(m)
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
            # ./... minus the canary, whose deliberate violations are the gate's business.
            _, pkgs = sh("go", "list", "./...")
            pkgs = [p for p in pkgs.split() if not p.endswith("/internal/phicanary")]
            code, out = sh(phicheck, *pkgs)
            diags = [l for l in out.splitlines() if l.strip()]
            results.append(dict(m, diags=diags, exit=code))
            codes = sorted({d.split()[1] for d in diags if len(d.split()) > 1 and d.split()[1].startswith("PHI")})
            print("%-28s exit=%d %s" % (m["id"], code, ",".join(codes) or "-"))
        finally:
            restore(files, created)
    for r in results:
        r.pop("edits", None)
    if not only:
        json.dump(results, open(os.path.join(HERE, "results.json"), "w"), indent=1)
        with open(os.path.join(HERE, "results.md"), "w") as f:
            f.write("| Mutant | Leak | Expected | Rules fired | Diagnostics |\n| --- | --- | --- | --- | --- |\n")
            for r in results:
                codes = sorted({d.split()[1] for d in r["diags"] if len(d.split()) > 1 and d.split()[1].startswith("PHI")})
                text = "<br>".join(d.replace("|", "\\|") for d in r["diags"]) or ("build failed" if r.get("build") else "none")
                f.write("| %s | %s | %s | %s | %s |\n" % (r["id"], r["what"].replace("|", "\\|"), r["expect"],
                                                         ", ".join(codes) or "**none**", text))


if __name__ == "__main__":
    main()
