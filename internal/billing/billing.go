// Package billing holds the pure price arithmetic. web/src/billing.ts mirrors it.
package billing

type Rate struct {
	PricePerHour        int64 `json:"pricePerHour"`
	IncludedControllers int64 `json:"includedControllers"`
	ExtraPerHour        int64 `json:"extraPerHour"`
	MinCharge           int64 `json:"minCharge"`
	RoundTo             int64 `json:"roundTo"`
}

// Seg is one stretch of play. A nil EndedAt means it is still running.
type Seg struct {
	StartedAt   int64  `json:"startedAt"`
	EndedAt     *int64 `json:"endedAt"`
	Controllers int64  `json:"controllers"`
}

func (s Seg) ms(now int64) int64 {
	end := now
	if s.EndedAt != nil {
		end = *s.EndedAt
	}
	return max(0, end-s.StartedAt)
}

func (r Rate) hourly(controllers int64) int64 {
	return r.PricePerHour + max(0, controllers-r.IncludedControllers)*r.ExtraPerHour
}

func PlayedMs(segs []Seg, now int64) (total int64) {
	for _, s := range segs {
		total += s.ms(now)
	}
	return total
}

func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

func Minutes(segs []Seg, now int64) int64 { return ceilDiv(PlayedMs(segs, now), 60_000) }

// Quote bills whole started minutes. When the hourly price changed between segments
// (extra controllers), each part weighs by its share of the played time.
func Quote(segs []Seg, r Rate, now int64) int64 {
	var weighted, total int64
	for _, s := range segs {
		ms := s.ms(now)
		total += ms
		weighted += ms * r.hourly(s.Controllers)
	}
	if total == 0 {
		return 0
	}
	amount := ceilDiv(weighted*ceilDiv(total, 60_000), total*60)
	if step := r.RoundTo; step > 1 {
		amount = ceilDiv(amount, step) * step
	}
	return max(amount, r.MinCharge)
}
