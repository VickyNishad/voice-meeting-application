package realtime

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ---- tickets ------------------------------------------------------------------------

// memKV is an in-memory KV with a controllable clock.
type memKV struct {
	mu  sync.Mutex
	now func() time.Time
	m   map[string]memEntry
}

type memEntry struct {
	v   string
	exp time.Time
}

func newMemKV(now func() time.Time) *memKV { return &memKV{now: now, m: map[string]memEntry{}} }

func (k *memKV) Set(_ context.Context, key, value string, ttl time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[key] = memEntry{v: value, exp: k.now().Add(ttl)}
	return nil
}

func (k *memKV) GetDel(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e, ok := k.m[key]
	delete(k.m, key)
	if !ok || !k.now().Before(e.exp) {
		return "", false, nil
	}
	return e.v, true, nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestTickets(kv KV, now func() time.Time) *TicketStore {
	s := NewTicketStore(kv, "vmtest:", time.Minute)
	s.now = now
	return s
}

func TestTickets_SingleUseAndBound(t *testing.T) {
	c := &clock{t: time.Now()}
	kv := newMemKV(c.Now)
	s := newTestTickets(kv, c.Now)
	sess, user, tenant := uuid.New(), uuid.New(), uuid.New()
	tk, exp, err := s.Issue(context.Background(), sess, user, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(tk) != 43 {
		t.Fatalf("ticket must be 256-bit base64url, got %d chars", len(tk))
	}
	if d := exp.Sub(c.Now()); d < 59*time.Second || d > time.Minute {
		t.Fatalf("expiresAt %v not ~60s ahead", d)
	}
	for k := range kv.m {
		if strings.Contains(k, tk) {
			t.Fatal("ticket must not be stored in clear in the key")
		}
		if !strings.HasPrefix(k, "vmtest:evt-ticket:") {
			t.Fatalf("key %q not under prefix", k)
		}
	}
	got, err := s.Redeem(context.Background(), tk)
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != sess || got.UserID != user || got.TenantID != tenant {
		t.Fatalf("ticket binding lost: %+v", got)
	}
	if _, err := s.Redeem(context.Background(), tk); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("second redeem: want ErrTicketInvalid, got %v", err)
	}
}

func TestTickets_ExpiredAndMalformed(t *testing.T) {
	c := &clock{t: time.Now()}
	s := newTestTickets(newMemKV(c.Now), c.Now)
	tk, _, err := s.Issue(context.Background(), uuid.New(), uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	c.Add(61 * time.Second)
	if _, err := s.Redeem(context.Background(), tk); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("expired: want ErrTicketInvalid, got %v", err)
	}
	for _, bad := range []string{"", "short", strings.Repeat("*", 43), tk + "x"} {
		if _, err := s.Redeem(context.Background(), bad); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("%q: want ErrTicketInvalid, got %v", bad, err)
		}
	}
	if _, _, err := s.Issue(context.Background(), uuid.Nil, uuid.New(), uuid.New()); err == nil {
		t.Fatal("issue without session must fail")
	}
}

// Expiry checked by the store even if the KV still returns the value (clock skew).
func TestTickets_StoreChecksExpiry(t *testing.T) {
	c := &clock{t: time.Now()}
	kv := newMemKV(func() time.Time { return time.Time{} }) // KV never expires
	s := newTestTickets(kv, c.Now)
	tk, _, _ := s.Issue(context.Background(), uuid.New(), uuid.New(), uuid.New())
	c.Add(2 * time.Minute)
	if _, err := s.Redeem(context.Background(), tk); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("want ErrTicketInvalid, got %v", err)
	}
}

// ---- hub ----------------------------------------------------------------------------

func recv(t *testing.T, s *Subscription) (Event, bool) {
	t.Helper()
	select {
	case e, ok := <-s.Events():
		return e, ok
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	return Event{}, false
}

func none(t *testing.T, s *Subscription) {
	t.Helper()
	select {
	case e := <-s.Events():
		t.Fatalf("unexpected event %+v", e)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestHub_FanOutOnlyToOwnTenant(t *testing.T) {
	h := NewHub(3)
	a, b := uuid.New(), uuid.New()
	a1, _ := h.Subscribe(a, uuid.New())
	a2, _ := h.Subscribe(a, uuid.New())
	b1, _ := h.Subscribe(b, uuid.New())
	m := uuid.New()
	h.Deliver(Started(a, m))
	for _, s := range []*Subscription{a1, a2} {
		if e, _ := recv(t, s); e.Type != TypeMeetingStarted || e.MeetingID != m || e.Status != StatusLive {
			t.Fatalf("got %+v", e)
		}
	}
	none(t, b1)
	h.Deliver(Ended(b, uuid.New()))
	none(t, a1)
	if e, _ := recv(t, b1); e.Type != TypeMeetingEnded {
		t.Fatalf("got %+v", e)
	}
}

func TestHub_PerUserLimitAndClose(t *testing.T) {
	h := NewHub(3)
	tenant, user := uuid.New(), uuid.New()
	var subs []*Subscription
	for range 3 {
		s, err := h.Subscribe(tenant, user)
		if err != nil {
			t.Fatal(err)
		}
		subs = append(subs, s)
	}
	if _, err := h.Subscribe(tenant, user); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("4th stream: want ErrTooManyStreams, got %v", err)
	}
	if _, err := h.Subscribe(tenant, uuid.New()); err != nil {
		t.Fatalf("other user must not be limited: %v", err)
	}
	subs[0].Close()
	subs[0].Close() // idempotent
	if _, ok := <-subs[0].Events(); ok {
		t.Fatal("closed subscription channel must be closed")
	}
	if _, err := h.Subscribe(tenant, user); err != nil {
		t.Fatalf("slot must be freed by Close: %v", err)
	}
	if h.Count() != 4 {
		t.Fatalf("count %d", h.Count())
	}
}

func TestHub_DropsLaggingSubscriber(t *testing.T) {
	h := NewHub(0)
	tenant := uuid.New()
	s, _ := h.Subscribe(tenant, uuid.New())
	for range subscriberBuffer + 1 {
		h.Deliver(Started(tenant, uuid.New()))
	}
	n := 0
	for range s.Events() {
		n++
	}
	if n != subscriberBuffer || h.Count() != 0 {
		t.Fatalf("lagging subscriber: got %d events, %d subs left", n, h.Count())
	}
	s.Close() // safe after drop
}

func TestEvent_SSEFormat(t *testing.T) {
	m := uuid.MustParse("6b1f0e1a-3f2c-4d55-9a7e-0c2f1b8e9d10")
	got := string(Started(uuid.New(), m).SSE())
	want := "event: meeting\nid: " + m.String() + ":LIVE\n" +
		`data: {"type":"meeting.started","meetingId":"` + m.String() + `","status":"LIVE"}` + "\n\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if strings.Contains(string(Ended(uuid.New(), m).SSE()), "adminId") {
		t.Fatal("tenant id must not be sent to clients")
	}
}

// ---- stream -------------------------------------------------------------------------

type fakeSessions struct {
	revoked atomic.Bool
	fail    atomic.Bool
	checks  atomic.Int32
}

func (f *fakeSessions) IsRevoked(context.Context, uuid.UUID) (bool, error) {
	f.checks.Add(1)
	if f.fail.Load() {
		return false, errors.New("redis down")
	}
	return f.revoked.Load(), nil
}

type streamResult struct {
	reason CloseReason
	lines  chan string
	done   chan struct{}
	resp   *http.Response
	sub    *Subscription
}

// startStream serves one stream over a real HTTP server with short server
// timeouts (they must not cut the stream).
func startStream(t *testing.T, h *Hub, tenant uuid.UUID, sess SessionChecker, set StreamSettings) (*streamResult, context.CancelFunc) {
	t.Helper()
	res := &streamResult{lines: make(chan string, 64), done: make(chan struct{})}
	sub, err := h.Subscribe(tenant, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(res.done)
		defer sub.Close()
		res.reason = Serve(w, r, sub, sess, uuid.New(), set)
	}))
	srv.Config.ReadTimeout = 300 * time.Millisecond
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.resp, res.sub = resp, sub
	go func() {
		defer close(res.lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			res.lines <- sc.Text()
		}
	}()
	t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	return res, cancel
}

func (r *streamResult) waitLine(t *testing.T, want string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case l, ok := <-r.lines:
			if !ok {
				t.Fatalf("stream closed before %q", want)
			}
			if l == want {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q", want)
		}
	}
}

func (r *streamResult) waitDone(t *testing.T) CloseReason {
	t.Helper()
	select {
	case <-r.done:
		return r.reason
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not close")
	}
	return ""
}

func TestServe_HeadersEventsAndPingsOutliveServerTimeouts(t *testing.T) {
	h, tenant := NewHub(3), uuid.New()
	sess := &fakeSessions{}
	r, cancel := startStream(t, h, tenant, sess, StreamSettings{PingInterval: 100 * time.Millisecond})
	if ct := r.resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type %q", ct)
	}
	if r.resp.Header.Get("Cache-Control") != "no-store" || r.resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers %v", r.resp.Header)
	}
	r.waitLine(t, ": connected")
	// Past the 300 ms server Read/WriteTimeout: pings keep flowing.
	time.Sleep(700 * time.Millisecond)
	r.waitLine(t, ": ping")
	m := uuid.New()
	h.Deliver(Started(uuid.New(), uuid.New())) // other tenant: never sent
	h.Deliver(Started(tenant, m))
	r.waitLine(t, "event: meeting")
	r.waitLine(t, "id: "+m.String()+":LIVE")
	r.waitLine(t, `data: {"type":"meeting.started","meetingId":"`+m.String()+`","status":"LIVE"}`)
	if sess.checks.Load() == 0 {
		t.Fatal("pings must re-check the session")
	}
	cancel()
	if got := r.waitDone(t); got != ClosedByClient {
		t.Fatalf("reason %s", got)
	}
	if h.Count() != 0 {
		t.Fatal("subscription leaked")
	}
}

func TestServe_ClosesOnRevocationAtPing(t *testing.T) {
	h, tenant := NewHub(3), uuid.New()
	sess := &fakeSessions{}
	r, _ := startStream(t, h, tenant, sess, StreamSettings{PingInterval: 50 * time.Millisecond})
	r.waitLine(t, ": ping")
	sess.revoked.Store(true)
	if got := r.waitDone(t); got != ClosedRevoked {
		t.Fatalf("reason %s", got)
	}
}

func TestServe_FailsClosedWhenDenylistUnreachable(t *testing.T) {
	h, tenant := NewHub(3), uuid.New()
	sess := &fakeSessions{}
	sess.fail.Store(true)
	r, _ := startStream(t, h, tenant, sess, StreamSettings{PingInterval: 50 * time.Millisecond})
	if got := r.waitDone(t); got != ClosedCheckFailed {
		t.Fatalf("reason %s", got)
	}
}

func TestServe_LifetimeCapAndDroppedSubscription(t *testing.T) {
	h, tenant := NewHub(3), uuid.New()
	r, _ := startStream(t, h, tenant, &fakeSessions{}, StreamSettings{PingInterval: time.Second, MaxLifetime: 150 * time.Millisecond})
	if got := r.waitDone(t); got != ClosedLifetime {
		t.Fatalf("reason %s", got)
	}
	r2, _ := startStream(t, h, tenant, &fakeSessions{}, StreamSettings{PingInterval: time.Second})
	r2.waitLine(t, ": connected")
	r2.sub.Close() // what the hub does to a lagging subscriber
	if got := r2.waitDone(t); got != ClosedDropped {
		t.Fatalf("reason %s", got)
	}
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// ---- broker (real Redis; skipped without REDIS_ADDR) ------------------------------

func testRedis(t *testing.T) (*redis.Client, string) {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	db, _ := strconv.Atoi(os.Getenv("REDIS_DB"))
	rdb := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD"), DB: db})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Skipf("redis unreachable: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return rdb, "vmtest:" + hex.EncodeToString(b) + ":"
}

func TestBroker_CrossInstanceTenantRoutingAndDedup(t *testing.T) {
	rdb, prefix := testRedis(t)
	log := discardLog()
	pubInst := NewBroker(rdb, prefix, NewHub(3), log) // instance that handles the Admin's request
	subInst := NewBroker(rdb, prefix, NewHub(3), log) // instance holding the User's stream
	other := NewBroker(rdb, "vmtest:other:"+prefix, NewHub(3), log)
	t.Cleanup(func() { pubInst.Close(); subInst.Close(); other.Close() })

	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	sa, err := subInst.Subscribe(ctx, a, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	sb, _ := subInst.Subscribe(ctx, b, uuid.New())
	so, _ := other.Subscribe(ctx, a, uuid.New()) // different REDIS_KEY_PREFIX
	m := uuid.New()
	if ok, err := pubInst.PublishOnce(ctx, Started(a, m), time.Minute); err != nil || !ok {
		t.Fatalf("publish: %v %v", ok, err)
	}
	if ok, _ := pubInst.PublishOnce(ctx, Started(a, m), time.Minute); ok {
		t.Fatal("duplicate (meeting, status) must be suppressed")
	}
	if ok, _ := pubInst.PublishOnce(ctx, Ended(a, m), time.Minute); !ok {
		t.Fatal("ended must publish")
	}
	if e, _ := recv(t, sa); e.Type != TypeMeetingStarted || e.MeetingID != m {
		t.Fatalf("got %+v", e)
	}
	if e, _ := recv(t, sa); e.Type != TypeMeetingEnded {
		t.Fatalf("got %+v", e)
	}
	none(t, sa)
	none(t, sb)
	none(t, so)

	// A payload whose tenant does not match its channel is dropped.
	bad := `{"type":"meeting.started","meetingId":"` + uuid.NewString() + `","status":"LIVE","adminId":"` + a.String() + `"}`
	_ = rdb.Publish(ctx, subInst.Channel(b), bad).Err()
	none(t, sa)
	none(t, sb)
}

func TestTickets_RedisGetDel(t *testing.T) {
	rdb, prefix := testRedis(t)
	s := NewTicketStore(RedisKV{RDB: rdb}, prefix, 2*time.Second)
	ctx := context.Background()
	tk, _, err := s.Issue(ctx, uuid.New(), uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if ttl := rdb.TTL(ctx, s.key(tk)).Val(); ttl <= 0 || ttl > 2*time.Second {
		t.Fatalf("ticket TTL %v", ttl)
	}
	if _, err := s.Redeem(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem(ctx, tk); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("reuse: %v", err)
	}
	tk2, _, _ := s.Issue(ctx, uuid.New(), uuid.New(), uuid.New())
	time.Sleep(2100 * time.Millisecond)
	if _, err := s.Redeem(ctx, tk2); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("expired: %v", err)
	}
}
