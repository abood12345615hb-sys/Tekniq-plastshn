package billing

import "testing"

func p(v int64) *int64     { return &v }
func seg(sec, c int64) Seg { return Seg{StartedAt: 0, EndedAt: p(sec * 1000), Controllers: c} }

func TestQuote(t *testing.T) {
	base := Rate{PricePerHour: 600, IncludedControllers: 2, RoundTo: 1}
	with := func(f func(*Rate)) Rate { r := base; f(&r); return r }
	cases := []struct {
		name string
		segs []Seg
		rate Rate
		want int64
	}{
		{"45 minutes at 600/hour", []Seg{seg(45*60, 2)}, base, 450},
		{"80 minutes at 900/hour", []Seg{seg(80*60, 2)}, with(func(r *Rate) { r.PricePerHour = 900 }), 1200},
		{"a started minute is a whole minute", []Seg{seg(61, 2)}, base, 20},
		{"seconds add up before rounding", []Seg{seg(30, 2), seg(30, 2)}, base, 10},
		{"no play costs nothing despite minimum", nil, with(func(r *Rate) { r.MinCharge = 100 }), 0},
		{"minimum charge on short play", []Seg{seg(120, 2)}, with(func(r *Rate) { r.MinCharge = 100 }), 100},
		{"rounds up to the money step", []Seg{seg(47*60, 2)}, with(func(r *Rate) { r.RoundTo = 50 }), 500},
		{"extra controllers only while used", []Seg{seg(1800, 2), seg(1800, 4)}, with(func(r *Rate) { r.ExtraPerHour = 120 }), 720},
		{"price not divisible by 60 is exact", []Seg{seg(3600, 2)}, with(func(r *Rate) { r.PricePerHour = 700 }), 700},
	}
	for _, c := range cases {
		if got := Quote(c.segs, c.rate, 0); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestOpenSegment(t *testing.T) {
	open := []Seg{{StartedAt: 1000, Controllers: 2}}
	if got := PlayedMs(open, 11_000); got != 10_000 {
		t.Errorf("open segment runs until now: %d", got)
	}
	if got := PlayedMs(open, 0); got != 0 {
		t.Errorf("clock set backwards must not go negative: %d", got)
	}
}
