package statistics

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type Latency struct {
	Count int64 `json:"count"`
	P50   *int  `json:"p50_ms"`
	P95   *int  `json:"p95_ms"`
	P99   *int  `json:"p99_ms"`
}

type Connections struct {
	Count int64 `json:"count"`
}

type Counts struct {
	Total       int64       `json:"total"`
	Success     int64       `json:"success"`
	Rejected    int64       `json:"rejected"`
	Canceled    int64       `json:"canceled"`
	Errors      int64       `json:"errors"`
	HTTP        Latency     `json:"http"`
	Stream      Latency     `json:"stream"`
	StreamTotal int64       `json:"stream_total"`
	WebSocket   Connections `json:"websocket"`
}

type Bucket struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Counts
}

type Traffic struct {
	Bucket
	Previous           Counts    `json:"previous"`
	RetainedFrom       time.Time `json:"retained_from"`
	ComparisonComplete bool      `json:"comparison_complete"`
	Buckets            []Bucket  `json:"buckets"`
	Unavailable        []string  `json:"unavailable"`
}

type Reason struct {
	Reason   string `json:"reason"`
	Category string `json:"category"`
	Count    int64  `json:"count"`
}

type Route struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

type RankedAPI struct {
	Route
	Total     int64 `json:"total"`
	Success   int64 `json:"success"`
	Rejected  int64 `json:"rejected"`
	HTTPCount int64 `json:"http_count"`
	Errors    int64 `json:"errors"`
	P95       *int  `json:"p95_ms"`
}

type Window struct {
	From, To time.Time
	Step     time.Duration
}

func ParseWindow(values url.Values, now time.Time) (Window, bool) {
	if len(values["range"]) > 1 {
		return Window{}, false
	}
	var duration, step time.Duration
	switch values.Get("range") {
	case "1h":
		duration, step = time.Hour, 5*time.Minute
	case "", "24h":
		duration, step = 24*time.Hour, time.Hour
	case "7d":
		duration, step = 7*24*time.Hour, 6*time.Hour
	default:
		return Window{}, false
	}
	to := now.UTC().Truncate(time.Millisecond)
	return Window{From: to.Add(-duration), To: to, Step: step}, true
}

func (w Window) previousFrom() time.Time {
	// Subtract elapsed time, including across a database time zone's DST change.
	return w.From.Add(w.From.Sub(w.To))
}

func (w Window) EmptyTraffic() Traffic {
	return Traffic{
		Bucket:      Bucket{From: w.From, To: w.To},
		Buckets:     []Bucket{},
		Unavailable: []string{},
	}
}

func (t *Traffic) activityStart(w Window, retainedFrom time.Time) time.Time {
	t.RetainedFrom = retainedFrom
	previousFrom := w.previousFrom()
	t.ComparisonComplete = !retainedFrom.After(previousFrom)
	if retainedFrom.After(previousFrom) {
		return retainedFrom
	}
	return previousFrom
}

// A partially available dashboard must be distinguishable from an empty window.
// Never include database details or user-provided filter values in the response.
func (t *Traffic) MarkUnavailable(ctx context.Context, module string, err error) {
	t.Unavailable = append(t.Unavailable, module)
	var pgErr *pgconn.PgError
	code := ""
	if errors.As(err, &pgErr) {
		code = pgErr.Code
	}
	slog.WarnContext(ctx, "overview section unavailable", "section", module, "db_code", code)
}

// The two callers supply an authorized activity relation. Both time windows
// use identical filters. Percentiles are calculated over individual calls,
// never over bucket percentiles. A stream with no event has no latency sample.
const trafficSQL = `
, samples AS (
 SELECT occurred_at >= $1 AS current_period,
        CASE WHEN occurred_at >= $1 THEN date_bin($3::interval,occurred_at,$1) END AS bucket,
        category,protocol,
        CASE WHEN protocol='http' THEN latency_ms END AS http_ms,
        CASE WHEN protocol='stream' AND event_count>0 THEN first_event_ms END AS stream_ms
 FROM activity
), aggregates AS (
 SELECT current_period,bucket,
   count(*) AS total,
   count(*) FILTER (WHERE category='success') AS success,
   count(*) FILTER (WHERE category='rejected') AS rejected,
   count(*) FILTER (WHERE category='canceled') AS canceled,
   count(*) FILTER (WHERE category='errors') AS errors,
   count(http_ms) AS http_count, count(stream_ms) AS stream_count,
   count(*) FILTER (WHERE protocol='stream') AS stream_total,
   count(*) FILTER (WHERE protocol='websocket') AS ws_count,
   percentile_disc(ARRAY[0.50,0.95,0.99]) WITHIN GROUP (ORDER BY http_ms) AS http_ms,
   percentile_disc(ARRAY[0.50,0.95,0.99]) WITHIN GROUP (ORDER BY stream_ms) AS stream_ms
 FROM samples GROUP BY GROUPING SETS ((current_period), (current_period,bucket))
 HAVING grouping(bucket)=1 OR current_period
), stats AS (
 SELECT current_period,bucket,
   jsonb_build_object(
    'total',total,'success',success,'rejected',rejected,'canceled',canceled,'errors',errors,
    'http',jsonb_build_object('count',http_count,'p50_ms',http_ms[1],'p95_ms',http_ms[2],'p99_ms',http_ms[3]),
    'stream',jsonb_build_object('count',stream_count,'p50_ms',stream_ms[1],'p95_ms',stream_ms[2],'p99_ms',stream_ms[3]),
    'stream_total',stream_total,'websocket',jsonb_build_object('count',ws_count)
   ) AS metrics
 FROM aggregates
), timeseries AS (
 SELECT jsonb_agg(coalesce(s.metrics,'{}'::jsonb) ||
          jsonb_build_object('from',b.start_at,'to',b.start_at+$3::interval) ORDER BY b.start_at) AS buckets
 FROM generate_series($1::timestamptz,$2::timestamptz-$3::interval,$3::interval,'UTC') b(start_at)
 LEFT JOIN stats s ON s.bucket=b.start_at
), api_counts AS (
 SELECT api_id,count(*) AS total,
        count(*) FILTER (WHERE category='success') AS success,
        count(*) FILTER (WHERE category='errors') AS errors,
        count(*) FILTER (WHERE category='rejected') AS rejected,
        count(*) FILTER (WHERE protocol='http') AS http_count,
        percentile_disc(0.95) WITHIN GROUP (ORDER BY latency_ms) FILTER (WHERE protocol='http') AS p95_ms
 FROM activity WHERE occurred_at >= $1 AND api_id<>'' GROUP BY api_id
), ranked AS (
 SELECT a.id,a.name,a.method,a.path,c.total,c.success,c.errors,c.rejected,c.http_count,c.p95_ms
 FROM api_counts c JOIN visible_apis a ON a.id=c.api_id
)
`

const metricsSQL = `
 SELECT coalesce((SELECT metrics FROM stats WHERE current_period AND bucket IS NULL),'{}'::jsonb),
        coalesce((SELECT metrics FROM stats WHERE NOT current_period AND bucket IS NULL),'{}'::jsonb),
        (SELECT buckets FROM timeseries),
        coalesce((SELECT jsonb_agg(v ORDER BY v.total DESC,v.id) FROM (
          SELECT * FROM ranked ORDER BY total DESC,id LIMIT 5
        ) v),'[]'::jsonb)`
