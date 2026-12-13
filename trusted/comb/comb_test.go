package comb

import (
	"math"
	"reflect"
	"testing"
)

func eq[T any](t *testing.T, name string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

func big(n int) []int {
	xs := make([]int, n)
	for i := range xs {
		xs[i] = i
	}
	return xs
}

func isEven(x int) bool { return x%2 == 0 }

func TestOption(t *testing.T) {
	var zero Option[int]
	if !zero.IsNone() || zero.IsSome() || zero.Get(7) != 7 {
		t.Error("zero Option must be None")
	}
	s := Some(0)
	if !s.IsSome() || s.Get(7) != 0 {
		t.Error("Some(0) must be present and return 0")
	}
	eq(t, "MapOption some", MapOption(Some(2), func(i int) string { return "x" }), Some("x"))
	eq(t, "MapOption none", MapOption(None[int](), func(i int) string { return "x" }), None[string]())
}

func TestMapFilterFold(t *testing.T) {
	double := func(x int) int { return x * 2 }
	cases := []struct {
		name string
		in   []int
		want []int
	}{
		{"nil", nil, []int{}},
		{"empty", []int{}, []int{}},
		{"some", []int{1, 2, 3}, []int{2, 4, 6}},
	}
	for _, c := range cases {
		eq(t, "Map "+c.name, Map(c.in, double), c.want)
	}
	eq(t, "Map nil f", Map[int, int]([]int{1}, nil), []int{})
	eq(t, "Filter nil", Filter(nil, isEven), []int{})
	eq(t, "Filter", Filter([]int{1, 2, 3, 4}, isEven), []int{2, 4})
	eq(t, "Filter none", Filter([]int{1, 3}, isEven), []int{})
	eq(t, "Filter nil f", Filter([]int{1}, nil), []int{})
	add := func(a, x int) int { return a + x }
	eq(t, "Fold nil", Fold(nil, 5, add), 5)
	eq(t, "Fold", Fold([]int{1, 2, 3}, 10, add), 16)
	eq(t, "Fold nil f", Fold([]int{1}, 3, nil), 3)
	eq(t, "Fold order", Fold([]string{"a", "b"}, "", func(a string, x string) string { return a + x }), "ab")
}

func TestGroupBy(t *testing.T) {
	eq(t, "nil", GroupBy[int, int](nil, func(x int) int { return x }), []Group[int, int]{})
	eq(t, "nil key", GroupBy([]int{1}, (func(int) int)(nil)), []Group[int, int]{})
	got := GroupBy([]int{3, 1, 4, 1, 5, 9, 2, 6}, func(x int) bool { return x%2 == 0 })
	want := []Group[bool, int]{
		{false, []int{3, 1, 1, 5, 9}},
		{true, []int{4, 2, 6}},
	}
	eq(t, "parity", got, want)
}

func TestFindAnyAllCount(t *testing.T) {
	eq(t, "Find hit", Find([]int{1, 2, 3, 4}, isEven), Some(2))
	eq(t, "Find miss", Find([]int{1, 3}, isEven), None[int]())
	eq(t, "Find nil", Find(nil, isEven), None[int]())
	eq(t, "Find nil pred", Find([]int{1}, nil), None[int]())
	eq(t, "Find zero value present", Find([]int{0}, isEven), Some(0))

	eq(t, "Any nil", Any(nil, isEven), false)
	eq(t, "Any", Any([]int{1, 2}, isEven), true)
	eq(t, "Any none", Any([]int{1, 3}, isEven), false)
	eq(t, "All nil", All(nil, isEven), true)
	eq(t, "All", All([]int{2, 4}, isEven), true)
	eq(t, "All fail", All([]int{2, 3}, isEven), false)
	eq(t, "All nil pred nonempty", All([]int{2}, nil), false)
	eq(t, "Count nil", Count(nil, isEven), 0)
	eq(t, "Count", Count([]int{1, 2, 4}, isEven), 2)
	eq(t, "Count nil pred", Count([]int{2}, nil), 0)
}

func TestTakeAt(t *testing.T) {
	xs := []int{1, 2, 3}
	cases := []struct {
		n    int
		want []int
	}{{-1, []int{}}, {0, []int{}}, {2, []int{1, 2}}, {3, xs}, {99, xs}, {math.MaxInt, xs}, {math.MinInt, []int{}}}
	for _, c := range cases {
		eq(t, "Take", Take(xs, c.n), c.want)
	}
	eq(t, "Take nil", Take[int](nil, 3), []int{})
	r := Take(xs, 2)
	r[0] = 99
	eq(t, "Take copies", xs, []int{1, 2, 3})

	eq(t, "At ok", At(xs, 1), Some(2))
	eq(t, "At neg", At(xs, -1), None[int]())
	eq(t, "At end", At(xs, 3), None[int]())
	eq(t, "At nil", At[int](nil, 0), None[int]())
	eq(t, "At MaxInt", At(xs, math.MaxInt), None[int]())
	eq(t, "At at cap", At(big(Cap+5), Cap), None[int]())
	eq(t, "At below cap", At(big(Cap+5), Cap-1), Some(Cap-1))
}

type rec struct {
	k  int
	id string
}

func TestSort(t *testing.T) {
	in := []rec{{2, "a"}, {1, "b"}, {2, "c"}, {1, "d"}, {0, "e"}}
	orig := append([]rec(nil), in...)
	got := Sort(in, func(r rec) int { return r.k })
	eq(t, "stable", got, []rec{{0, "e"}, {1, "b"}, {1, "d"}, {2, "a"}, {2, "c"}})
	eq(t, "input untouched", in, orig)
	eq(t, "nil", Sort[int, int](nil, func(x int) int { return x }), []int{})
	eq(t, "single", Sort([]int{1}, func(x int) int { return x }), []int{1})
	eq(t, "nil key", Sort([]int{3, 1}, (func(int) int)(nil)), []int{3, 1})
	eq(t, "strings", Sort([]string{"b", "a"}, func(s string) string { return s }), []string{"a", "b"})
	nan := math.NaN()
	g := Sort([]float64{2, nan, 1}, func(f float64) float64 { return f })
	if !math.IsNaN(g[0]) || g[1] != 1 || g[2] != 2 {
		t.Errorf("NaN ordering: %v", g)
	}
	calls := 0
	Sort([]int{3, 2, 1}, func(x int) int { calls++; return x })
	eq(t, "key called once per element", calls, 3)
}

func TestSumAndArith(t *testing.T) {
	const mx, mn = math.MaxInt64, math.MinInt64
	cases := []struct {
		name    string
		in      []int64
		sat     int64
		checked Option[int64]
	}{
		{"nil", nil, 0, Some[int64](0)},
		{"empty", []int64{}, 0, Some[int64](0)},
		{"basic", []int64{1, 2, 3}, 6, Some[int64](6)},
		{"max edge", []int64{mx - 1, 1}, mx, Some[int64](mx)},
		{"overflow", []int64{mx, 1}, mx, None[int64]()},
		{"underflow", []int64{mn, -1}, mn, None[int64]()},
		{"cancel", []int64{mx, 1, -1}, mx - 1, None[int64]()},
		{"min edge", []int64{mn, 0}, mn, Some[int64](mn)},
	}
	for _, c := range cases {
		in := append([]int64{}, c.in...)
		if c.in == nil {
			in = nil
		}
		eq(t, "Sum "+c.name, Sum(c.in), c.sat)
		eq(t, "SumChecked "+c.name, SumChecked(c.in), c.checked)
		eq(t, "unmutated "+c.name, c.in, in)
	}

	eq(t, "Add ok", Add(1, 2), Some[int64](3))
	eq(t, "Add over", Add(mx, 1), None[int64]())
	eq(t, "Add under", Add(mn, -1), None[int64]())
	eq(t, "Add extremes", Add(mx, mn), Some[int64](-1))
	eq(t, "Mul ok", Mul(-3, 4), Some[int64](-12))
	eq(t, "Mul zero", Mul(0, mn), Some[int64](0))
	eq(t, "Mul over", Mul(mx, 2), None[int64]())
	eq(t, "Mul min*-1", Mul(mn, -1), None[int64]())
	eq(t, "Mul -1*min", Mul(-1, mn), None[int64]())
	eq(t, "Mul min*1", Mul(mn, 1), Some[int64](mn))
	eq(t, "SatAdd", SaturatingAdd(mx, 5), int64(mx))
	eq(t, "SatAdd neg", SaturatingAdd(mn, -5), int64(mn))

	eq(t, "Div ok", Div(7, 2), Some(3))
	eq(t, "Div neg", Div(-7, 2), Some(-3))
	eq(t, "Div neg/neg", Div(-7, -2), Some(3))
	eq(t, "Div zero", Div(1, 0), None[int]())
	eq(t, "Div 0/0", Div(0, 0), None[int]())
	eq(t, "Div min/-1", Div(math.MinInt64, -1), None[int]())
	eq(t, "Div min/1", Div(math.MinInt64, 1), Some(math.MinInt64))
	eq(t, "Div int8 min/-1", Div(int8(-128), -1), None[int8]())
	eq(t, "Div uint", Div(uint(7), 2), Some(uint(3)))
	eq(t, "Div uint max", Div(uint8(255), 255), Some(uint8(1)))
	eq(t, "Div uint zero", Div(uint(7), 0), None[uint]())
	eq(t, "Mod ok", Mod(7, 3), Some(1))
	eq(t, "Mod neg", Mod(-7, 3), Some(-1))
	eq(t, "Mod zero", Mod(7, 0), None[int]())
	eq(t, "Mod min/-1", Mod(math.MinInt64, -1), Some(0))
}

func TestCaps(t *testing.T) {
	if !WithinCap(big(Cap)) || WithinCap(big(Cap+1)) || !WithinCap[int](nil) {
		t.Error("WithinCap wrong")
	}
	in := big(Cap + 500)
	id := func(x int) int { return x }
	eq(t, "Map len", len(Map(in, id)), Cap)
	eq(t, "Filter len", len(Filter(in, func(int) bool { return true })), Cap)
	eq(t, "Sort len", len(Sort(in, id)), Cap)
	eq(t, "Take len", len(Take(in, Cap+100)), Cap)
	eq(t, "Count", Count(in, func(int) bool { return true }), Cap)
	eq(t, "Fold", Fold(in, 0, func(a, x int) int { return a + 1 }), Cap)
	eq(t, "Find beyond cap", Find(in, func(x int) bool { return x == Cap }), None[int]())
	eq(t, "Any beyond cap", Any(in, func(x int) bool { return x == Cap }), false)
	eq(t, "All ignores beyond cap", All(in, func(x int) bool { return x < Cap }), true)
	g := GroupBy(in, id)
	eq(t, "GroupBy groups", len(g), Cap)
	ones := make([]int64, Cap+10)
	for i := range ones {
		ones[i] = 1
	}
	eq(t, "Sum cap", Sum(ones), int64(Cap))
	eq(t, "SumChecked cap", SumChecked(ones), Some(int64(Cap)))
}

func TestNoMutationAndNoAliasing(t *testing.T) {
	in := []int{5, 3, 4, 1, 2}
	orig := append([]int(nil), in...)
	Map(in, func(x int) int { return -x })
	Filter(in, isEven)
	Fold(in, 0, func(a, x int) int { return a + x })
	GroupBy(in, func(x int) int { return x % 2 })
	Take(in, 3)
	Sort(in, func(x int) int { return x })
	Find(in, isEven)
	Any(in, isEven)
	All(in, isEven)
	Count(in, isEven)
	eq(t, "inputs unchanged", in, orig)

	s := Sort(in, func(x int) int { return x })
	s[0] = 100
	f := Filter(in, func(int) bool { return true })
	f[0] = 100
	eq(t, "outputs do not alias", in, orig)
}

func TestNoNilResults(t *testing.T) {
	if Map[int, int](nil, nil) == nil || Filter[int](nil, nil) == nil || Take[int](nil, 1) == nil ||
		Sort[int, int](nil, nil) == nil || GroupBy[int, int](nil, nil) == nil {
		t.Error("slice results must be non-nil")
	}
}

func TestEntriesSortedAndTotal(t *testing.T) {
	if got := Entries[string, int](nil); got == nil || len(got) != 0 {
		t.Fatalf("nil map: %v", got)
	}
	m := map[string]int{"c": 3, "a": 1, "b": 2}
	for i := 0; i < 20; i++ { // map order is random; result must not be
		got := Entries(m)
		if len(got) != 3 || got[0].Key != "a" || got[1].Key != "b" || got[2].Key != "c" || got[2].Value != 3 {
			t.Fatalf("got %v", got)
		}
	}
}
