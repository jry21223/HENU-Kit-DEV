package budget

import (
	"slices"
	"time"
)

type latency struct {
	N, Errors, Timeouts      int
	P50, P95, P99, ErrorRate float64
}

type samples struct {
	ms               []float64
	errors, timeouts int
}

func (s *samples) add(elapsed time.Duration, ok, timeout bool) {
	s.ms = append(s.ms, float64(elapsed.Microseconds())/1000)
	if !ok || timeout {
		s.errors++
	}
	if timeout {
		s.timeouts++
	}
}

// Nearest rank across every attempt, including deadline and semantic failures.
func (s samples) result() latency {
	slices.Sort(s.ms)
	n := len(s.ms)
	at := func(p int) float64 { return s.ms[(n*p+99)/100-1] }
	return latency{N: n, Errors: s.errors, Timeouts: s.timeouts, P50: at(50), P95: at(95), P99: at(99), ErrorRate: float64(s.errors) / float64(n)}
}

type window struct {
	Name                           string
	Loaded                         bool
	ColdMS, ElapsedMS              float64
	IO                             transfer
	WireRead, WireWritten          int64
	InBlocks, OutBlocks            int64
	Stop                           string
	Limits                         limits
	Latency                        latency
	CPUPercent, RSSMiB, RecoveryMS float64
	MinFreeMiB, Restarts           int
}

type limits struct {
	P99ms, ReserveMiB, ReserveCPUPercent float64
}

func freeze(w window) limits {
	return limits{P99ms: min(500, max(10, 2*w.Latency.P99)), ReserveMiB: max(384, 2*w.RSSMiB), ReserveCPUPercent: max(75, 2*w.CPUPercent)}
}

func (b limits) stop(w window) string {
	switch {
	case w.Latency.N != 20:
		return "incomplete"
	case w.Latency.Errors != 0 || w.Latency.Timeouts != 0:
		return "request"
	case w.Restarts != 0:
		return "restart"
	case w.MinFreeMiB < 4096:
		return "disk"
	case w.RSSMiB > b.ReserveMiB:
		return "memory"
	case w.CPUPercent > b.ReserveCPUPercent:
		return "cpu"
	case w.RecoveryMS > 1000:
		return "recovery"
	case w.Latency.P99 > b.P99ms:
		return "latency"
	}
	return ""
}
