//go:build integration && livekit

// End-to-end tests against a REAL LiveKit server (docker compose livekit) and
// the real backend over HTTP (database: TEST_DATABASE_URL). Run with:
//
//	go test -tags "integration livekit" -run TestE2E -v ./tests/integration/...
//
// Set E2E_OUT=<absolute file path> to also write the latency measurements to a file.
package integration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/redis/go-redis/v9"

	"voicemeetingplatform/backend/internal/app"
	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/storage"
)

const toneDir = "../../../poc/testdata/"

type liveApp struct {
	*testApp
	srv  *httptest.Server
	app  *app.App
	stop func()
	rs   *lksdk.RoomServiceClient
}

// newLiveApp wires the production app with the real LiveKit client and guard,
// serves it over real HTTP and runs the background workers.
func newLiveApp(t *testing.T) *liveApp {
	t.Helper()
	env := map[string]string{}
	for _, k := range []string{"LIVEKIT_URL", "LIVEKIT_API_KEY", "LIVEKIT_API_SECRET", "REDIS_ADDR", "REDIS_PASSWORD", "REDIS_DB"} {
		env[k] = os.Getenv(k)
	}
	if env["LIVEKIT_URL"] == "" {
		t.Skip("LIVEKIT_URL not set")
	}
	base := newTestApp(t, nil) // reuse harness defaults (fake LiveKit), then build a real one
	cfg := *base.cfg
	cfg.LiveKit = config.LiveKitConfig{URL: env["LIVEKIT_URL"], APIKey: env["LIVEKIT_API_KEY"], APISecret: env["LIVEKIT_API_SECRET"],
		TokenTTL: 10 * time.Minute}
	cfg.LiveKit.APIURL = strings.Replace(cfg.LiveKit.URL, "ws://", "http://", 1)
	cfg.Meetings.GuardEnabled = true
	cfg.PTT.WorkerInterval = 500 * time.Millisecond
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	t.Cleanup(func() { _ = rdb.Close() })
	objs, err := storage.NewLocal(t.TempDir())
	requireNoErr(t, err)
	a, err := app.New(&cfg, testDB, rdb, slog.New(slog.NewTextHandler(io.Discard, nil)),
		app.Overrides{Mailer: &mailer.Capture{}, Objects: objs, Argon2Params: &fastArgon})
	requireNoErr(t, err)
	srv := httptest.NewServer(a.Handler)
	c, cancel := contextWithCancel()
	done := make(chan struct{})
	go func() { defer close(done); a.Run(c) }()
	la := &liveApp{testApp: base, srv: srv, app: a,
		rs: lksdk.NewRoomServiceClient(cfg.LiveKit.APIURL, cfg.LiveKit.APIKey, cfg.LiveKit.APISecret)}
	la.h = a.Handler
	la.stop = func() { cancel(); <-done; srv.Close() }
	t.Cleanup(la.stop)
	return la
}

// httpDo calls the API over real HTTP (latency includes the network stack).
func (l *liveApp) httpDo(method, path, token string, body any) (resp, time.Duration) {
	l.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, l.srv.URL+"/api/v1"+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	t0 := time.Now()
	res, err := http.DefaultClient.Do(req)
	d := time.Since(t0)
	requireNoErr(l.t, err)
	defer func() { _ = res.Body.Close() }()
	var out resp
	b, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(b, &out)
	out.Status, out.Raw = res.StatusCode, string(b)
	return out, d
}

// rx records packet arrival times per remote identity.
type rx struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func (r *rx) onTrack(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
	id := rp.Identity()
	go func() {
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
			r.mu.Lock()
			r.at[id] = append(r.at[id], time.Now())
			r.mu.Unlock()
		}
	}()
}

func (r *rx) first(id string, after time.Time) (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.at[id] {
		if !t.Before(after) {
			return t, true
		}
	}
	return time.Time{}, false
}

func (r *rx) count(id string, from, to time.Time) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, t := range r.at[id] {
		if !t.Before(from) && t.Before(to) {
			n++
		}
	}
	return n
}

func connect(t *testing.T, url, token string, onTrack func(*webrtc.TrackRemote, *lksdk.RemoteTrackPublication, *lksdk.RemoteParticipant)) *lksdk.Room {
	t.Helper()
	cb := lksdk.NewRoomCallback()
	if onTrack != nil {
		cb.OnTrackSubscribed = onTrack
	}
	r, err := lksdk.ConnectToRoomWithToken(url, token, cb, lksdk.WithAutoSubscribe(onTrack != nil))
	requireNoErr(t, err)
	t.Cleanup(r.Disconnect)
	return r
}

func publishTone(r *lksdk.Room, file string, within time.Duration) (*lksdk.LocalTrackPublication, error) {
	type res struct {
		p   *lksdk.LocalTrackPublication
		err error
	}
	ch := make(chan res, 1)
	go func() {
		tr, err := lksdk.NewLocalFileTrack(toneDir+file, lksdk.ReaderTrackWithFrameDuration(20*time.Millisecond))
		if err != nil {
			ch <- res{nil, err}
			return
		}
		p, err := r.LocalParticipant.PublishTrack(tr, &lksdk.TrackPublicationOptions{Name: "mic", Source: livekit.TrackSource_MICROPHONE})
		ch <- res{p, err}
	}()
	select {
	case x := <-ch:
		return x.p, x.err
	case <-time.After(within):
		return nil, fmt.Errorf("publish not completed within %s", within)
	}
}

func waitPerm(r *lksdk.Room, want bool, max time.Duration) bool {
	for end := time.Now().Add(max); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if r.LocalParticipant.Permissions().GetCanPublish() == want {
			return true
		}
	}
	return false
}

type ms []time.Duration

func (d ms) String() string {
	if len(d) == 0 {
		return "n=0"
	}
	s := append(ms(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	q := func(p float64) time.Duration { return s[int(p*float64(len(s)-1)+0.5)] }
	f := func(x time.Duration) string { return fmt.Sprintf("%.0f", float64(x.Microseconds())/1000) }
	return fmt.Sprintf("n=%d min=%s p50=%s p95=%s max=%s ms", len(s), f(s[0]), f(q(0.5)), f(q(0.95)), f(s[len(s)-1]))
}

// refreshedToken reads the token LiveKit pushed to this client (a modified
// client can do the same).
func refreshedToken(r *lksdk.Room) string {
	v := reflect.ValueOf(r).Elem().FieldByName("engine")
	eng := reflect.NewAt(v.Type().Elem(), unsafe.Pointer(v.Pointer())).Elem()
	cm := eng.FieldByName("connectionManager")
	tok := reflect.NewAt(cm.Type().Elem(), unsafe.Pointer(cm.Pointer())).Elem().FieldByName("token")
	return reflect.NewAt(tok.Type(), unsafe.Pointer(tok.UnsafeAddr())).Elem().String()
}

func tokenCanPublish(tok string) bool {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return false
	}
	b, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c struct {
		Video struct {
			CanPublish *bool `json:"canPublish"`
		} `json:"video"`
	}
	_ = json.Unmarshal(b, &c)
	return c.Video.CanPublish != nil && *c.Video.CanPublish
}

func TestE2E_RealLiveKitMeetingAndServerEnforcedPTT(t *testing.T) {
	l := newLiveApp(t)
	_, admin := l.hostWithPolicy()
	m, _ := l.httpDo(http.MethodPost, "/meetings", admin, nil)
	if m.Status != 201 {
		t.Fatalf("start meeting: %d %s", m.Status, m.Raw)
	}
	mid := m.str("id")
	base := "/meetings/" + mid

	// Host: publishes in LISTEN, receives in TALK.
	h, _ := l.httpDo(http.MethodPost, base+"/host-token", admin, nil)
	hostRx := &rx{at: map[string][]time.Time{}}
	hostListen := connect(t, h.str("listen", "url"), h.str("listen", "token"), nil)
	_, err := publishTone(hostListen, "tone_440.ogg", 10*time.Second)
	requireNoErr(t, err)
	connect(t, h.str("talk", "url"), h.str("talk", "token"), hostRx.onTrack)

	// User joins; hears the Host.
	_, utok := l.readyUser(admin, mobile())
	j, joinLatency := l.httpDo(http.MethodPost, base+"/join", utok, nil)
	if j.Status != 200 {
		t.Fatalf("join: %d %s", j.Status, j.Raw)
	}
	ident := j.str("identity")
	userRx := &rx{at: map[string][]time.Time{}}
	connect(t, j.str("listen", "url"), j.str("listen", "token"), userRx.onTrack)
	talk := connect(t, j.str("talk", "url"), j.str("talk", "token"), nil)
	time.Sleep(2 * time.Second)
	hostIdent := "host:" + m.str("adminId")
	if n := userRx.count(hostIdent, time.Now().Add(-time.Second), time.Now()); n < 40 {
		t.Fatalf("User hears the Host: %d packets in 1 s", n)
	}

	// 1. Publishing without a grant is refused by the SFU.
	t0 := time.Now()
	if _, err := publishTone(talk, "tone_1170.ogg", 4*time.Second); err == nil {
		t.Fatal("publish without a grant must be refused")
	}
	if n := hostRx.count(ident, t0, time.Now()); n != 0 {
		t.Fatalf("Host received %d packets without a grant", n)
	}

	// 2. PTT cycles through the API: press → first audio at the Host.
	var apiStart, pressAudio, apiStop, stopSilence ms
	const cycles = 15
	for i := 1; i <= cycles; i++ {
		press := time.Now()
		r, d := l.httpDo(http.MethodPost, base+"/ptt/start", utok, map[string]any{"clientSeq": i})
		if r.Status != 200 {
			t.Fatalf("cycle %d start: %d %s", i, r.Status, r.Raw)
		}
		apiStart = append(apiStart, d)
		if !waitPerm(talk, true, 2*time.Second) {
			t.Fatalf("cycle %d: permission not visible to the client", i)
		}
		pub, err := publishTone(talk, "tone_1170.ogg", 3*time.Second)
		requireNoErr(t, err)
		time.Sleep(time.Second)
		if f, ok := hostRx.first(ident, press); ok {
			pressAudio = append(pressAudio, f.Sub(press))
		} else {
			t.Fatalf("cycle %d: no audio at Host", i)
		}
		rel := time.Now()
		_ = talk.LocalParticipant.UnpublishTrack(pub.SID())
		s, d2 := l.httpDo(http.MethodPost, base+"/ptt/stop", utok, map[string]any{"clientSeq": i})
		if s.Status != 200 {
			t.Fatalf("cycle %d stop: %d", i, s.Status)
		}
		apiStop = append(apiStop, d2)
		waitPerm(talk, false, 2*time.Second)
		time.Sleep(600 * time.Millisecond)
		hostRx.mu.Lock()
		var last time.Time
		for _, x := range hostRx.at[ident] {
			if !x.Before(rel) {
				last = x
			}
		}
		hostRx.mu.Unlock()
		if !last.IsZero() {
			stopSilence = append(stopSilence, last.Sub(rel))
		}
	}

	// 3. Modified client keeps sending; Host mute stops it server-side.
	l.httpDo(http.MethodPost, base+"/ptt/start", utok, map[string]any{"clientSeq": 100})
	waitPerm(talk, true, 2*time.Second)
	_, err = publishTone(talk, "tone_1170.ogg", 3*time.Second)
	requireNoErr(t, err)
	time.Sleep(time.Second)
	var refreshed string // token LiveKit pushed during the grant
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if tk := refreshedToken(talk); tokenCanPublish(tk) {
			refreshed = tk
			break
		}
	}
	uid := userIDOf(t, l, utok)
	muteAt := time.Now()
	mu, muteLatency := l.httpDo(http.MethodPost, base+"/participants/"+uid+"/mute", admin, nil)
	muteDone := time.Now()
	if mu.Status != 200 {
		t.Fatalf("mute: %d %s", mu.Status, mu.Raw)
	}
	time.Sleep(1500 * time.Millisecond)
	hostRx.mu.Lock()
	var lastAfterMute time.Time
	for _, x := range hostRx.at[ident] {
		if !x.Before(muteAt) {
			lastAfterMute = x
		}
	}
	hostRx.mu.Unlock()
	muteToSilence := time.Duration(0)
	if !lastAfterMute.IsZero() {
		muteToSilence = lastAfterMute.Sub(muteAt)
	}
	// After the mute call returns, at most the ~200 ms SFU tail may still arrive.
	if n := hostRx.count(ident, muteDone.Add(500*time.Millisecond), time.Now()); n != 0 {
		var reason, revoked string
		_ = testDB.QueryRow(ctxBg(), `SELECT COALESCE(end_reason,'open'), COALESCE(revoked_at::text,'null') FROM ptt_events
			WHERE client_seq = 100 ORDER BY started_at DESC LIMIT 1`).Scan(&reason, &revoked)
		pi, gerr := l.rs.GetParticipant(ctxBg(), &livekit.RoomParticipantIdentity{Room: "m-" + mid + "-t", Identity: ident})
		t.Logf("diagnostics: lease end_reason=%s revoked_at=%s; livekit canPublish=%v tracks=%d err=%v",
			reason, revoked, pi.GetPermission().GetCanPublish(), len(pi.GetTracks()), gerr)
		t.Fatalf("Host mute: %d packets >500 ms after the mute call returned", n)
	}
	l.httpDo(http.MethodPost, base+"/participants/"+uid+"/unmute", admin, nil)

	// 4. Refreshed-token replay with the in-room guard active.
	replayPkts := -1
	if refreshed != "" {
		talk.Disconnect()
		time.Sleep(time.Second)
		cb := lksdk.NewRoomCallback()
		rr, err := lksdk.ConnectToRoomWithToken(j.str("talk", "url"), refreshed, cb, lksdk.WithAutoSubscribe(false))
		if err == nil {
			t.Cleanup(rr.Disconnect)
			rt := time.Now()
			_, _ = publishTone(rr, "tone_1170.ogg", 4*time.Second)
			time.Sleep(2500 * time.Millisecond)
			replayPkts = hostRx.count(ident, rt, time.Now())
			pi, gerr := l.rs.GetParticipant(ctxBg(), &livekit.RoomParticipantIdentity{Room: "m-" + mid + "-t", Identity: ident})
			if gerr == nil && pi.Permission.GetCanPublish() {
				t.Fatal("guard did not revoke the replayed grant")
			}
		}
	}

	// 5. Meeting end disconnects everyone and deletes the rooms.
	e, _ := l.httpDo(http.MethodPost, base+"/end", admin, nil)
	if e.Status != 200 {
		t.Fatalf("end: %d", e.Status)
	}
	time.Sleep(time.Second)
	rooms, err := l.rs.ListRooms(ctxBg(), &livekit.ListRoomsRequest{Names: []string{"m-" + mid + "-l", "m-" + mid + "-t"}})
	requireNoErr(t, err)
	if len(rooms.Rooms) != 0 {
		t.Fatalf("rooms still open after end: %d", len(rooms.Rooms))
	}

	report := fmt.Sprintf(`E2E server-enforced PTT (real LiveKit, real HTTP, DB=%s) %s
join API                                %s
PTT start API (HTTP + DB + grant)       %s
PRESS → first audio at Host             %s
PTT stop API                            %s
release → last packet at Host           %s
Host mute API                           %s
mute request → last packet at Host      %s
replayed refreshed token: packets reaching Host = %d (-1 = no refreshed token captured)
`, dbHost(), time.Now().Format(time.RFC3339), ms{joinLatency}, apiStart, pressAudio, apiStop, stopSilence, ms{muteLatency}, ms{muteToSilence}, replayPkts)
	t.Log("\n" + report)
	if out := os.Getenv("E2E_OUT"); out != "" {
		f, err := os.OpenFile(out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.WriteString(report + "\n")
			_ = f.Close()
		}
	}
}

func userIDOf(t *testing.T, l *liveApp, userToken string) string {
	r, _ := l.httpDo(http.MethodGet, "/me", userToken, nil)
	return r.str("id")
}

func dbHost() string {
	raw := os.Getenv("DATABASE_URL")
	if i := strings.Index(raw, "@"); i >= 0 {
		raw = raw[i+1:]
	}
	if i := strings.IndexAny(raw, "/?"); i >= 0 {
		raw = raw[:i]
	}
	return raw
}

func ctxBg() context.Context { return context.Background() }

func contextWithCancel() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}
