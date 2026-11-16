//go:build integration

package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"voicemeetingplatform/backend/internal/app"
	"voicemeetingplatform/backend/internal/mailer"
)

// eventsServer runs a second backend instance (same database and Redis prefix,
// short ping interval) behind a real HTTP server with the production timeouts,
// so streams are opened on a different instance than the one that starts and
// ends meetings: events must cross Redis Pub/Sub.
func eventsServer(t *testing.T, a *testApp, ping time.Duration) *httptest.Server {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{Addr: a.cfg.Redis.Addr, Password: a.cfg.Redis.Password, DB: a.cfg.Redis.DB})
	t.Cleanup(func() { _ = rdb.Close() })
	inst, err := app.New(a.cfg, testDB, rdb, slog.New(slog.NewTextHandler(io.Discard, nil)), app.Overrides{
		Mailer: &mailer.Capture{}, Objects: a.objects, Argon2Params: &fastArgon, LiveKit: a.lk, Webhooks: a.lk,
		DisableGuard: true, DisableRecorder: true, EventsPingInterval: ping})
	requireNoErr(t, err)
	srv := httptest.NewUnstartedServer(inst.Handler)
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = a.cfg.HTTP.ReadTimeout, a.cfg.HTTP.WriteTimeout
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

type sseFrame struct{ event, id, data string }

type sseStream struct {
	frames chan sseFrame
	pings  chan struct{}
	closed chan struct{}
}

// ticket issues a stream ticket on the API instance.
func (a *testApp) eventsTicket(token string) string {
	a.t.Helper()
	r := a.do(http.MethodPost, "/meetings/events/ticket", token, nil).expect(a.t, 200, "")
	if r.str("ticket") == "" || r.str("expiresAt") == "" {
		a.t.Fatalf("ticket response: %s", r.Raw)
	}
	return r.str("ticket")
}

// openEvents connects with ticket; non-200 responses are returned decoded.
func openEvents(t *testing.T, srv *httptest.Server, ticket string) (*sseStream, resp) {
	t.Helper()
	c, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(c, http.MethodGet, srv.URL+"/api/v1/meetings/events?ticket="+ticket, nil)
	res, err := srv.Client().Do(req)
	requireNoErr(t, err)
	t.Cleanup(func() { cancel(); _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		out := resp{Raw: string(body)}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("non-JSON rejection %d: %s", res.StatusCode, body)
		}
		out.Status = res.StatusCode
		return nil, out
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" ||
		res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("stream headers: %v", res.Header)
	}
	s := &sseStream{frames: make(chan sseFrame, 16), pings: make(chan struct{}, 64), closed: make(chan struct{})}
	go func() {
		defer close(s.closed)
		sc := bufio.NewScanner(res.Body)
		var f sseFrame
		for sc.Scan() {
			l := sc.Text()
			switch {
			case l == "":
				if f.event != "" {
					s.frames <- f
				}
				f = sseFrame{}
			case l == ": ping":
				select {
				case s.pings <- struct{}{}:
				default:
				}
			case strings.HasPrefix(l, "event: "):
				f.event = strings.TrimPrefix(l, "event: ")
			case strings.HasPrefix(l, "id: "):
				f.id = strings.TrimPrefix(l, "id: ")
			case strings.HasPrefix(l, "data: "):
				f.data = strings.TrimPrefix(l, "data: ")
			}
		}
	}()
	return s, resp{Status: 200}
}

func (s *sseStream) next(t *testing.T) sseFrame {
	t.Helper()
	select {
	case f := <-s.frames:
		return f
	case <-s.closed:
		t.Fatal("stream closed while waiting for an event")
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for an event")
	}
	return sseFrame{}
}

func (s *sseStream) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case f := <-s.frames:
		t.Fatalf("unexpected event %+v", f)
	case <-time.After(d):
	}
}

func expectFrame(t *testing.T, f sseFrame, typ, meetingID, status string) {
	t.Helper()
	want := `{"type":"` + typ + `","meetingId":"` + meetingID + `","status":"` + status + `"}`
	if f.event != "meeting" || f.id != meetingID+":"+status || f.data != want {
		t.Fatalf("frame %+v, want id %s:%s data %s", f, meetingID, status, want)
	}
}

func TestMeetingEvents_UserReceivesOnlyOwnAdminsStartAndEnd(t *testing.T) {
	a := newTestApp(t, nil)
	srv := eventsServer(t, a, time.Second)
	_, adminA := a.hostWithPolicy()
	_, adminB := a.hostWithPolicy()
	_, userA := a.readyUser(adminA, mobile())
	_, userB := a.readyUser(adminB, mobile())

	sA, _ := openEvents(t, srv, a.eventsTicket(userA))
	sB, _ := openEvents(t, srv, a.eventsTicket(userB))

	mA := a.do(http.MethodPost, "/meetings", adminA, nil).expect(t, 201, "").str("id")
	expectFrame(t, sA.next(t), "meeting.started", mA, "LIVE")

	// The reconciler re-runs MeetingHooks.Started for LIVE meetings: no re-announcement.
	requireNoErr(t, a.app.Services.Meetings.Reconcile(ctx(t)))

	a.do(http.MethodPost, "/meetings/"+mA+"/end", adminA, nil).expect(t, 200, "")
	expectFrame(t, sA.next(t), "meeting.ended", mA, "ENDED")
	sA.quiet(t, 300*time.Millisecond)
	sB.quiet(t, 300*time.Millisecond) // nothing of Admin A's meeting reaches Admin B's User

	// And the other way round.
	mB := a.do(http.MethodPost, "/meetings", adminB, nil).expect(t, 201, "").str("id")
	expectFrame(t, sB.next(t), "meeting.started", mB, "LIVE")
	sA.quiet(t, 300*time.Millisecond)
}

func TestMeetingEvents_TicketRules(t *testing.T) {
	a := newTestApp(t, nil)
	srv := eventsServer(t, a, time.Second)
	_, admin := a.hostWithPolicy()
	_, user := a.readyUser(admin, mobile())

	// Admin principals cannot get a ticket; neither can anonymous callers.
	a.do(http.MethodPost, "/meetings/events/ticket", admin, nil).expect(t, 403, "FORBIDDEN")
	a.do(http.MethodPost, "/meetings/events/ticket", "", nil).expect(t, 401, "UNAUTHENTICATED")

	// Missing or forged tickets are rejected with the JSON envelope.
	_, r := openEvents(t, srv, "")
	r.expect(t, 401, "UNAUTHENTICATED")
	_, r = openEvents(t, srv, strings.Repeat("A", 43))
	r.expect(t, 401, "UNAUTHENTICATED")

	// Single use.
	tk := a.eventsTicket(user)
	if s, _ := openEvents(t, srv, tk); s == nil {
		t.Fatal("first use must open the stream")
	}
	_, r = openEvents(t, srv, tk)
	r.expect(t, 401, "UNAUTHENTICATED")

	// At most 3 concurrent streams per User.
	openEvents(t, srv, a.eventsTicket(user))
	openEvents(t, srv, a.eventsTicket(user))
	_, r = openEvents(t, srv, a.eventsTicket(user))
	r.expect(t, 429, "RATE_LIMITED")

	// A ticket from a session that has since signed out is rejected.
	_, user2 := a.readyUser(admin, mobile())
	tk2 := a.eventsTicket(user2)
	a.do(http.MethodPost, "/auth/user/logout", user2, nil).expect(t, 200, "")
	_, r = openEvents(t, srv, tk2)
	r.expect(t, 401, "UNAUTHENTICATED")
}

func TestMeetingEvents_StreamClosesWhenUserDeactivated(t *testing.T) {
	a := newTestApp(t, nil)
	srv := eventsServer(t, a, 300*time.Millisecond)
	_, admin := a.hostWithPolicy()
	u, user := a.readyUser(admin, mobile())
	s, _ := openEvents(t, srv, a.eventsTicket(user))
	select {
	case <-s.pings:
	case <-time.After(3 * time.Second):
		t.Fatal("no ping")
	}
	a.do(http.MethodPost, "/users/"+u.ID+"/deactivate", admin, nil).expect(t, 200, "")
	select {
	case <-s.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("stream not closed after the User was deactivated")
	}
}
