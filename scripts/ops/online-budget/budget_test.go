package budget

import (
	"os"
	"testing"
	"time"
)

func TestProcessUsageIncludesDescendants(t *testing.T) {
	rows := []processRow{
		{pid: 10, ppid: 1, rssMiB: 10, cpu: time.Second},
		{pid: 20, ppid: 10, rssMiB: 20, cpu: 2 * time.Second},
		{pid: 30, ppid: 20, rssMiB: 30, cpu: 3 * time.Second},
		{pid: 40, ppid: 1, rssMiB: 40, cpu: 4 * time.Second},
	}
	got := aggregateProcessRows(rows, []int{10})
	if got.rssMiB != 60 || got.cpuSeconds != 6 {
		t.Fatalf("descendant usage = %+v", got)
	}
}

func TestParseCPUTime(t *testing.T) {
	got, err := parseCPUTime("1-02:03:04.50")
	want := time.Duration(1*24*60*60+2*60*60+3*60+4)*time.Second + 500*time.Millisecond
	if err != nil || got != want {
		t.Fatalf("parsed CPU time = %v, want %v, err %v", got, want, err)
	}
}

func TestLatencyIncludesFailures(t *testing.T) {
	var s samples
	for i := 1; i <= 19; i++ {
		s.add(time.Duration(i)*time.Millisecond, i != 4, false)
	}
	s.add(time.Second, false, true)
	r := s.result()
	if r.N != 20 || r.P50 != 10 || r.P95 != 19 || r.P99 != 1000 || r.Errors != 2 || r.Timeouts != 1 || r.ErrorRate != 0.1 {
		t.Fatalf("%+v", r)
	}
}

func TestStopWithoutCapacityEvidence(t *testing.T) {
	baseline := window{Latency: latency{N: 20, P99: 30}, RSSMiB: 250, MinFreeMiB: 5000, CPUPercent: 45}
	limit := freeze(baseline)
	if limit.P99ms != 60 || limit.ReserveMiB != 500 || limit.ReserveCPUPercent != 90 {
		t.Fatalf("%+v", limit)
	}
	if got := limit.stop(baseline); got != "" {
		t.Fatal(got)
	}
	for _, change := range []func(*window){
		func(w *window) { w.Latency.N = 0 },
		func(w *window) { w.Latency.P99 = 61 },
		func(w *window) { w.Latency.Errors++ },
		func(w *window) { w.MinFreeMiB = 4095 },
		func(w *window) { w.Restarts++ },
		func(w *window) { w.RSSMiB = 501 },
		func(w *window) { w.CPUPercent = 91 },
		func(w *window) { w.RecoveryMS = 1001 },
	} {
		w := baseline
		change(&w)
		if limit.stop(w) == "" {
			t.Fatalf("missed %+v", w)
		}
	}
}

func TestIsolatedMeasurement(t *testing.T) {
	if os.Getenv("BUDGET_HOME_HTML") == "" {
		t.Skip("provide isolated Portal prerender for the full comparison")
	}
	l := newLab(t)
	r := l.measure(t)
	if len(r.Rows) != 10 || r.Expand || r.Incident.Name != "quizcraft" || !r.Incident.Home || r.Incident.DetectionMS <= 0 || r.Incident.RecoveryMS <= 0 {
		t.Fatalf("missing evidence: %+v", r.Incident)
	}
	for _, w := range r.Rows {
		if w.Latency.N != 20 || w.ColdMS <= 0 || w.CPUPercent <= 0 || w.RSSMiB <= 0 || w.MinFreeMiB <= 0 || w.RecoveryMS <= 0 {
			t.Errorf("incomplete window %+v", w)
		}
		if w.Loaded && (w.IO.Objects != 80 || w.IO.Read != 60<<20 || w.IO.Written != 40<<20) {
			t.Errorf("missing material batch %+v", w)
		}
	}
}
