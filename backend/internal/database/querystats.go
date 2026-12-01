package database

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// QueryStats counts the SQL statements a single HTTP request runs and the
// time spent waiting for them. The DEV/UAT/PROD databases are remote, so
// every statement is a network round trip: these numbers explain most of an
// endpoint's latency. Only counts and durations are kept, never SQL text or
// arguments.
type QueryStats struct {
	count atomic.Int64
	nanos atomic.Int64
}

// Count returns the number of statements run.
func (s *QueryStats) Count() int64 { return s.count.Load() }

// Duration returns the total time spent waiting for statements.
func (s *QueryStats) Duration() time.Duration { return time.Duration(s.nanos.Load()) }

type statsKey struct{}

// WithQueryStats returns a context that records statements run with it.
func WithQueryStats(ctx context.Context) (context.Context, *QueryStats) {
	s := &QueryStats{}
	return context.WithValue(ctx, statsKey{}, s), s
}

type startKey struct{}

// QueryTracer returns the tracer Connect installs, for pools built elsewhere
// (integration tests).
func QueryTracer() pgx.QueryTracer { return queryTracer{} }

// queryTracer feeds QueryStats. Statements whose context carries no
// QueryStats (background workers) are ignored at the cost of one lookup.
type queryTracer struct{}

func (queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if _, ok := ctx.Value(statsKey{}).(*QueryStats); !ok {
		return ctx
	}
	return context.WithValue(ctx, startKey{}, time.Now())
}

func (queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	s, ok := ctx.Value(statsKey{}).(*QueryStats)
	if !ok {
		return
	}
	s.count.Add(1)
	if t, ok := ctx.Value(startKey{}).(time.Time); ok {
		s.nanos.Add(int64(time.Since(t)))
	}
}
