package gateway

import (
	"fmt"
	"io"
	"sync/atomic"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

var stageNames = [...]string{"authentication", "authorization", "admission", "request_mapping", "response_mapping", "downstream_write", "upstream_first_byte", "upstream_headers", "upstream_attempt", "retry_wait"}
var stageBoundsUS = [...]int64{100, 500, 1000, 5000, 10000, 50000, 100000, 500000, 1000000, 5000000, 30000000}

type stageHistogram struct {
	bins [len(stageBoundsUS) + 1]atomic.Uint64
	sum  atomic.Uint64
}
type stageMetrics [len(stageNames)]stageHistogram

func (h *stageHistogram) add(us *int64) {
	if us == nil {
		return
	}
	i := 0
	for i < len(stageBoundsUS) && *us > stageBoundsUS[i] {
		i++
	}
	h.sum.Add(uint64(*us))
	h.bins[i].Add(1)
}

func (m *stageMetrics) observe(t contract.CallTiming) {
	stages := [...]*int64{t.Authentication, t.Authorization, t.Admission, t.RequestMapping, t.ResponseMapping, t.DownstreamWrite}
	for i, v := range stages {
		m[i].add(v)
	}
	for _, a := range t.Attempts {
		for i, v := range [...]*int64{a.FirstByte, a.Headers, &a.Duration, a.RetryWait} {
			m[len(stages)+i].add(v)
		}
	}
}

func (m *stageMetrics) write(w io.Writer) {
	const metric = "sonaops_gateway_stage_duration_seconds"
	fmt.Fprintln(w, "# TYPE "+metric+" histogram")
	for i, name := range stageNames {
		h := &m[i]
		var count uint64
		for j, upper := range stageBoundsUS {
			count += h.bins[j].Load()
			fmt.Fprintf(w, metric+"_bucket{stage=%q,le=\"%g\"} %d\n", name, float64(upper)/1e6, count)
		}
		count += h.bins[len(stageBoundsUS)].Load()
		fmt.Fprintf(w, metric+"_bucket{stage=%q,le=\"+Inf\"} %d\n", name, count)
		fmt.Fprintf(w, metric+"_count{stage=%q} %d\n", name, count)
		fmt.Fprintf(w, metric+"_sum{stage=%q} %.6f\n", name, float64(h.sum.Load())/1e6)
	}
}
