package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const canarySrc = `package canary

func bad() {} // want PHI001
`

const canaryOut = "canary/c.go:3:1: PHI001 canary leak\n"

const appSrc = `package app

func a() {
	leak()
	leak()
}

func b() {
}
`

// repo makes a throwaway module and changes into it.
func repo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	put(t, "go.mod", "module example\n\ngo 1.24\n")
	put(t, "canary/c.go", canarySrc)
	put(t, "app/a.go", appSrc)
	return dir
}

func put(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// diag is a checker line at column 2 of app/a.go.
func diag(line int) string { return fmt.Sprintf("app/a.go:%d:2: PHI001 leak\n", line) }

func phib(input string, args ...string) (int, string) {
	var out strings.Builder
	code := run(args, strings.NewReader(input), &out, &out)
	return code, out.String()
}

func gateCmd(input, cmd string, flags ...string) (int, string) {
	return phib(input, append([]string{cmd, "-canary", "canary"}, flags...)...)
}

func expect(t *testing.T, code int, out string, wantCode int, wantSubstr ...string) {
	t.Helper()
	if code != wantCode {
		t.Fatalf("exit %d, want %d\n%s", code, wantCode, out)
	}
	for _, s := range wantSubstr {
		if !strings.Contains(out, s) {
			t.Fatalf("output lacks %q:\n%s", s, out)
		}
	}
}

// seeded returns a repo whose baseline holds one violation (line 4, func a).
func seeded(t *testing.T) string {
	t.Helper()
	dir := repo(t)
	code, out := gateCmd(diag(4)+canaryOut, "write", "-init")
	expect(t, code, out, exitOK)
	return dir
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBaselinedPassesAndNewFails(t *testing.T) {
	seeded(t)
	code, out := gateCmd(diag(4)+canaryOut, "check")
	expect(t, code, out, exitOK, "1 baselined, 0 new")

	code, out = gateCmd(diag(4)+diag(5)+canaryOut, "check")
	expect(t, code, out, exitGate, "app/a.go:5:2", "baseline allows 1")

	code, out = gateCmd(diag(4)+"app/a.go:4:2: PHI002 other\n"+canaryOut, "check")
	expect(t, code, out, exitGate, "PHI002 other")
}

func TestSurvivesLineShiftsAndAbsolutePaths(t *testing.T) {
	dir := seeded(t)
	put(t, "app/a.go", "package app\n\n// new comment\n// and another\n\nfunc a() {\n\tleak()\n}\n")
	abs := fmt.Sprintf("# example/app\n# [example/app.test]\n%s/app/a.go:7:2: PHI001 leak\n%s", dir, canaryOut)
	code, out := gateCmd(abs, "check")
	expect(t, code, out, exitOK, "1 baselined, 0 new")

	code, out = gateCmd("./app/a.go:7:2: PHI001 leak\r\n\n"+canaryOut, "check")
	expect(t, code, out, exitOK)
}

// Fixing a leak in one function must not buy a leak in another.
func TestNoSwapAcrossDeclarations(t *testing.T) {
	seeded(t)
	put(t, "app/a.go", "package app\n\nfunc a() {\n}\n\nfunc b() {\n\tleak()\n}\n")
	code, out := gateCmd(diag(7)+canaryOut, "check")
	expect(t, code, out, exitGate, "app/a.go:7:2", "1 baseline entr(y/ies) now fixed")
}

func TestDuplicateFromTestVariantCountsOnce(t *testing.T) {
	seeded(t)
	code, out := gateCmd(diag(4)+diag(4)+canaryOut+canaryOut, "check")
	expect(t, code, out, exitOK, "1 violation(s)")
}

func TestFixedIsReportedAndStrictFails(t *testing.T) {
	seeded(t)
	code, out := gateCmd(canaryOut, "check")
	expect(t, code, out, exitOK, "1 baseline entr(y/ies) now fixed")
	code, out = gateCmd(canaryOut, "check", "-strict")
	expect(t, code, out, exitGate, "out of date")
	code, out = gateCmd(canaryOut, "write")
	expect(t, code, out, exitOK, "1 fixed")
	code, out = gateCmd(diag(4)+canaryOut, "check")
	expect(t, code, out, exitGate)
}

func TestUnrecognizedInputFailsClosed(t *testing.T) {
	seeded(t)
	for name, junk := range map[string]string{
		"type error":        "app/a.go:4:2: undefined: leak",
		"phicheck error":    "./app: app/a.go:4:2: undefined: leak",
		"go run status":     "exit status 2",
		"panic":             "panic: runtime error: index out of range",
		"goroutine":         "goroutine 1 [running]:",
		"not found":         "sh: phicheck: command not found",
		"comment-like":      "# go: something went wrong",
		"indented":          "  app/a.go:4:2: PHI001 leak",
		"unknown code":      "app/a.go:4:2: XYZ001 leak",
		"missing file":      "app/gone.go:4:2: PHI001 leak",
		"outside module":    os.Args[0] + ".go:4:2: PHI001 leak",
		"past end of file":  "app/a.go:400:2: PHI001 leak",
		"tab in message":    "app/a.go:4:2: PHI001 leak\tmore",
		"truncated message": "app/a.go:4:2: PHI001",
	} {
		t.Run(name, func(t *testing.T) {
			for _, cmd := range []string{"check", "write"} {
				code, out := gateCmd(diag(4)+junk+"\n"+canaryOut, cmd)
				expect(t, code, out, exitError, "FAIL")
			}
		})
	}
}

// Empty, truncated or neutered checker output must never look like "everything fixed".
func TestCheckerThatDidNotRun(t *testing.T) {
	seeded(t)
	before := read(t, defaultBaseline)
	for name, input := range map[string]string{
		"empty":           "",
		"blank":           "\n\n",
		"header only":     "# example/app\n",
		"truncated":       diag(4),
		"wrong code":      "canary/c.go:3:1: PHI002 x\n",
		"extra in canary": canaryOut + "canary/c.go:1:1: PHI001 x\n",
	} {
		t.Run(name, func(t *testing.T) {
			for _, cmd := range []string{"check", "write"} {
				code, out := gateCmd(input, cmd)
				expect(t, code, out, exitError, "canary")
			}
		})
	}
	if read(t, defaultBaseline) != before {
		t.Fatal("baseline changed")
	}
	code, out := phib(canaryOut, "check")
	expect(t, code, out, exitError, "-canary is required")
}

func TestCanaryMustBeAnnotatedAndUnimported(t *testing.T) {
	seeded(t)
	put(t, "app/use.go", "package app\n\nimport _ \"example/canary\"\n")
	code, out := gateCmd(diag(4)+canaryOut, "check")
	expect(t, code, out, exitError, "imports the canary")

	os.Remove("app/use.go")
	put(t, "canary/c.go", "package canary\n")
	code, out = gateCmd(diag(4), "check")
	expect(t, code, out, exitError, "no \"// want")
}

func TestWriteCannotSilentlyGrow(t *testing.T) {
	seeded(t)
	before := read(t, defaultBaseline)
	input := diag(4) + diag(5) + canaryOut
	code, out := gateCmd(input, "write")
	expect(t, code, out, exitGate, "REFUSED", "app/a.go:5:2")
	if read(t, defaultBaseline) != before {
		t.Fatal("refused write changed the baseline")
	}
	code, out = gateCmd(input, "write", "-init")
	expect(t, code, out, exitError, "already exists")

	os.Remove(defaultBaseline)
	code, out = gateCmd(input, "write")
	expect(t, code, out, exitError, "-init")
	code, out = gateCmd(input, "check")
	expect(t, code, out, exitError, "no baseline")

	code, out = gateCmd(diag(4)+canaryOut, "write", "-init")
	expect(t, code, out, exitOK)
	code, out = gateCmd(input, "write", "-allow-new")
	expect(t, code, out, exitOK, "1 added")
}

func TestDeterministicAndCanonical(t *testing.T) {
	repo(t)
	put(t, "app/b.go", "package app\n\nvar v = leak()\n\nfunc (s *S[T]) m() { leak() }\n")
	lines := []string{diag(5), diag(4), "app/b.go:3:9: PHI002 z\n", "app/b.go:5:22: PHI001 y\n", canaryOut}
	code, out := gateCmd(strings.Join(lines, ""), "write", "-init")
	expect(t, code, out, exitOK)
	first := read(t, defaultBaseline)
	os.Remove(defaultBaseline)
	code, out = gateCmd(lines[4]+lines[3]+lines[2]+lines[1]+lines[0], "write", "-init")
	expect(t, code, out, exitOK)
	want := header +
		"app/a.go\tfunc a\tPHI001\t2\tleak\n" +
		"app/b.go\tmethod S.m\tPHI001\t1\ty\n" +
		"app/b.go\tvar v\tPHI002\t1\tz\n"
	if got := read(t, defaultBaseline); got != want || first != want {
		t.Fatalf("got:\n%s\nfirst:\n%s\nwant:\n%s", got, first, want)
	}

	for name, bad := range map[string]string{
		"inflated twice": want + "app/a.go\tfunc a\tPHI001\t9\tleak\n",
		"merge marker":   want + "<<<<<<< HEAD\n",
		"zero count":     header + "app/a.go\tfunc a\tPHI001\t0\tleak\n",
		"no header":      "app/a.go\tfunc a\tPHI001\t2\tleak\n",
		"unsorted":       header + "app/b.go\tvar v\tPHI002\t1\tz\napp/a.go\tfunc a\tPHI001\t2\tleak\n",
	} {
		put(t, defaultBaseline, bad)
		code, out := gateCmd(strings.Join(lines, ""), "check")
		if code != exitError {
			t.Errorf("%s: exit %d\n%s", name, code, out)
		}
	}
}

func TestCheckedPackageIsNeverBaselined(t *testing.T) {
	seeded(t)
	put(t, "app/doc.go", "// Package app.\n//\n//phi:checked\npackage app\n")

	// Already baselined, still fails.
	code, out := gateCmd(diag(4)+canaryOut, "check")
	expect(t, code, out, exitGate, "does not apply", "app/a.go:4:2")

	before := read(t, defaultBaseline)
	code, out = gateCmd(diag(4)+canaryOut, "write", "-allow-new")
	expect(t, code, out, exitGate, "never baselined")
	if read(t, defaultBaseline) != before {
		t.Fatal("refused write changed the baseline")
	}
}

func TestOptInIsARatchet(t *testing.T) {
	seeded(t)
	put(t, "app/a_test.go", "package app\n\n//phi:checked // since March\n")
	code, out := gateCmd(canaryOut, "check")
	expect(t, code, out, exitGate, "does not record it")
	code, out = gateCmd(canaryOut, "write")
	expect(t, code, out, exitOK, "1 checked package")
	code, out = gateCmd(canaryOut, "check")
	expect(t, code, out, exitOK)

	// Removing the directive, or the package, is refused.
	for _, remove := range []func(){
		func() { put(t, "app/a_test.go", "package app\n") },
		func() { os.RemoveAll("app") },
	} {
		remove()
		code, out = gateCmd(canaryOut, "check")
		expect(t, code, out, exitGate, "no longer has")
		code, out = gateCmd(canaryOut, "write")
		expect(t, code, out, exitGate, "-allow-unchecked")
	}
	code, out = gateCmd(canaryOut, "write", "-allow-unchecked")
	expect(t, code, out, exitOK)
}

func TestSourceTricksFailClosed(t *testing.T) {
	for name, src := range map[string]string{
		"space":           "package app\n\n// phi:checked\n",
		"case":            "package app\n\n//PHI:Checked\n",
		"suffix":          "package app\n\n//phi:checked-not\n",
		"block":           "package app\n\n/*phi:checked*/\n",
		"line directive":  "package app\n\n//line ../other/x.go:1\n",
		"block directive": "package app\n\nvar x = /*line x.go:9:1*/ 1\n",
		"unparseable":     "package app\n\nfunc {\n",
	} {
		t.Run(name, func(t *testing.T) {
			seeded(t)
			put(t, "app/x.go", src)
			code, out := gateCmd(diag(4)+canaryOut, "check")
			expect(t, code, out, exitError, "app/x.go")
		})
	}
}

// A package "./..." does not list is never checked, so nothing may import one.
func TestImportOfUnlistedPackageFails(t *testing.T) {
	for _, imp := range []string{"example/testdata/leak", "example/app/_leak", "example/.x/leak"} {
		seeded(t)
		put(t, "app/x.go", "package app\n\nimport _ \""+imp+"\"\n")
		code, out := gateCmd(diag(4)+canaryOut, "check")
		expect(t, code, out, exitError, "would never see it")
	}
}

// A directory the gate excludes is not scanned, so a deliberately bad fixture may import
// an unlisted package; code outside it still may not.
func TestExcludedDirectoryNotScanned(t *testing.T) {
	seeded(t)
	put(t, "fixtures/bad/x.go", "package bad\n\nimport _ \"example/fixtures/bad/testdata/ext\"\n")
	code, out := gateCmd(diag(4)+canaryOut, "check", "-exclude", "fixtures/bad(/|$)")
	expect(t, code, out, exitOK)
	code, out = gateCmd(diag(4)+canaryOut, "check", "-exclude", "fixtures/other(/|$)")
	expect(t, code, out, exitError, "would never see it")
}

// A directive inside a string is not a directive.
func TestDirectiveInStringIgnored(t *testing.T) {
	seeded(t)
	put(t, "app/x.go", "package app\n\nvar s = `\n//phi:checked\n`\n")
	code, out := gateCmd(diag(4)+canaryOut, "check")
	expect(t, code, out, exitOK, "0 checked package(s)")
}

func TestDirectiveHonouredInDirectoriesTheWalkSkips(t *testing.T) {
	repo(t)
	put(t, "app/testdata/t.go", "//phi:checked\npackage t\n")
	code, out := gateCmd("app/testdata/t.go:2:1: PHI001 leak\n"+canaryOut, "write", "-init")
	expect(t, code, out, exitGate, "never baselined")
}

func TestCompare(t *testing.T) {
	seeded(t)
	old := read(t, defaultBaseline)
	put(t, "old", old)

	put(t, "new", header)
	code, out := phib("", "compare", "-old", "old", "-new", "new")
	expect(t, code, out, exitOK, "1 baseline entr(y/ies) fixed")

	// A hand-edited or -allow-new'd baseline is caught against the base branch.
	put(t, "new", strings.Replace(old, "\t1\t", "\t2\t", 1))
	code, out = phib("", "compare", "-old", "old", "-new", "new")
	expect(t, code, out, exitGate, "grew by 1")

	put(t, "old", header+"checked\tapp\n")
	put(t, "new", header)
	code, out = phib("", "compare", "-old", "old", "-new", "new")
	expect(t, code, out, exitGate, "removed from the checked")

	code, out = phib("", "compare", "-old", "missing", "-new", "new")
	expect(t, code, out, exitError)
}
