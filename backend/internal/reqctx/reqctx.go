// Package reqctx carries per-request client metadata (request ID, client IP,
// user agent) from HTTP middleware to services for audit records.
package reqctx

import (
	"context"
	"net/netip"
)

// Meta is request metadata.
type Meta struct {
	RequestID string
	IP        *netip.Addr
	UserAgent string
}

type key struct{}

// With stores m in ctx.
func With(ctx context.Context, m Meta) context.Context { return context.WithValue(ctx, key{}, m) }

// From returns the metadata stored in ctx (zero value if none).
func From(ctx context.Context) Meta {
	m, _ := ctx.Value(key{}).(Meta)
	return m
}

// IPString returns the client IP or "unknown".
func (m Meta) IPString() string {
	if m.IP == nil {
		return "unknown"
	}
	return m.IP.String()
}
