// Command ptt-grant measures server-enforced Push-to-Talk (ADR-0005) against a
// real LiveKit server: Users join the TALK room WITHOUT publish permission and
// the "backend" grants/revokes it per press via RoomService.UpdateParticipant.
//
// It measures grant/revoke latency, press-to-first-audio at the Host,
// revoke-to-silence for a client that ignores release, rapid repeated PTT,
// simultaneous presses, reconnect behaviour, and whether LiveKit's refreshed
// client token carries a temporary publish grant (replay risk).
//
// The bot calls RoomService directly: the backend HTTP hop (client→backend
// RTT + validation) is NOT included and is reported separately.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"

	"voicemeetingplatform/poc/internal/lkbot"
)

// arrivals records the wall-clock arrival of every RTP packet per publisher.
type arrivals struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func (a *arrivals) onTrack(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant) {
	id := rp.Identity()
	go func() {
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
			now := time.Now()
			a.mu.Lock()
			a.at[id] = append(a.at[id], now)
			a.mu.Unlock()
		}
	}()
}

// firstAfter returns the first arrival from id at or after t.
func (a *arrivals) firstAfter(id string, t time.Time) (time.Time, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.at[id] {
		if !x.Before(t) {
			return x, true
		}
	}
	return time.Time{}, false
}

// lastBefore returns the last arrival from id before t and the count in [from, t).
func (a *arrivals) between(id string, from, to time.Time) (n int, last time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.at[id] {
		if !x.Before(from) && x.Before(to) {
			n++
			last = x
		}
	}
	return
}

type env struct {
	*lkbot.Env
	tone string
}

var userGrant = auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(false),
	CanPublishData: lkbot.T(false), CanPublishSources: []string{"microphone"}}

func (e *env) setPublish(ctx context.Context, room, id string, on bool) (time.Duration, error) {
	p := &livekit.ParticipantPermission{CanPublish: on, CanSubscribe: false, CanPublishData: false}
	if on {
		p.CanPublishSources = []livekit.TrackSource{livekit.TrackSource_MICROPHONE}
	}
	t := time.Now()
	_, err := e.RS.UpdateParticipant(ctx, &livekit.UpdateParticipantRequest{Room: room, Identity: id, Permission: p})
	return time.Since(t), err
}

func (e *env) newRoom(ctx context.Context, prefix string) string {
	name := fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	if _, err := e.RS.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: name, EmptyTimeout: 60}); err != nil {
		fatal(err)
	}
	return name
}

// waitPerm polls the client's view of its own permission.
func waitPerm(b *lkbot.Bot, want bool, max time.Duration) (time.Duration, bool) {
	t := time.Now()
	for time.Since(t) < max {
		if p := b.Room.LocalParticipant.Permissions(); p != nil && p.CanPublish == want {
			return time.Since(t), true
		}
		time.Sleep(time.Millisecond)
	}
	return max, false
}

// publishAsync publishes with a deadline so a refused publish does not block.
func publishAsync(b *lkbot.Bot, file string, d time.Duration) (*lksdk.LocalTrackPublication, error) {
	type res struct {
		p   *lksdk.LocalTrackPublication
		err error
	}
	ch := make(chan res, 1)
	go func() { p, err := b.Publish(file); ch <- res{p, err} }()
	select {
	case r := <-ch:
		return r.p, r.err
	case <-time.After(d):
		return nil, fmt.Errorf("publish not completed within %s", d)
	}
}

// ---- results ----

type check struct {
	sc, name string
	pass     bool
	detail   string
}

var checks []check

func expect(sc, name string, pass bool, f string, a ...any) {
	checks = append(checks, check{sc, name, pass, fmt.Sprintf(f, a...)})
	st := "PASS"
	if !pass {
		st = "FAIL"
	}
	fmt.Printf("  [%s] %s — %s\n", st, name, fmt.Sprintf(f, a...))
}

type dist []time.Duration

func (d dist) String() string {
	if len(d) == 0 {
		return "n=0"
	}
	s := append(dist(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	q := func(p float64) time.Duration { return s[int(p*float64(len(s)-1)+0.5)] }
	r := func(x time.Duration) string { return fmt.Sprintf("%.1f", float64(x.Microseconds())/1000) }
	return fmt.Sprintf("n=%d min=%s p50=%s p95=%s max=%s ms", len(s), r(s[0]), r(q(0.5)), r(q(0.95)), r(s[len(s)-1]))
}

// ---- scenarios ----

// P1: a User without a grant cannot publish (modified client tries anyway).
func (e *env) p1(ctx context.Context) {
	const sc = "P1 no grant → no audio"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p1")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)}, lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack})
	must(err)
	defer host.Leave()
	u, err := e.Join(room, "user-a", userGrant, lkbot.Opts{})
	must(err)
	defer u.Leave()
	start := time.Now()
	_, perr := publishAsync(u, e.tone, 5*time.Second)
	time.Sleep(2 * time.Second)
	n, _ := arr.between("user-a", start, time.Now())
	expect(sc, "Initial permission is publish=false", !u.Room.LocalParticipant.Permissions().GetCanPublish(), "client sees canPublish=%v", u.Room.LocalParticipant.Permissions().GetCanPublish())
	expect(sc, "Publish without grant refused; Host receives 0 packets", perr != nil && n == 0, "publish err=%v, pkts=%d", perr, n)
}

// P2: honest press/release cycles; latency breakdown.
func (e *env) p2(ctx context.Context, cycles int) {
	const sc = "P2 honest PTT cycle latency"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p2")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)}, lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack})
	must(err)
	defer host.Leave()
	u, err := e.Join(room, "user-a", userGrant, lkbot.Opts{})
	must(err)
	defer u.Leave()

	var grant, permSeen, publish, pressAudio, revoke, releaseSilence dist
	var failures []string
	for i := 0; i < cycles; i++ {
		press := time.Now()
		g, err := e.setPublish(ctx, room, "user-a", true)
		if err != nil {
			failures = append(failures, fmt.Sprintf("grant %d: %v", i, err))
			continue
		}
		grant = append(grant, g)
		// Client publishes only after the grant is confirmed (HTTP 200 from backend).
		ps, _ := waitPerm(u, true, 2*time.Second)
		permSeen = append(permSeen, ps)
		pt := time.Now()
		pub, err := publishAsync(u, e.tone, 3*time.Second)
		if err != nil {
			failures = append(failures, fmt.Sprintf("publish %d: %v", i, err))
			_, _ = e.setPublish(ctx, room, "user-a", false)
			continue
		}
		publish = append(publish, time.Since(pt))
		time.Sleep(1200 * time.Millisecond)
		if f, ok := arr.firstAfter("user-a", press); ok {
			pressAudio = append(pressAudio, f.Sub(press))
		} else {
			failures = append(failures, fmt.Sprintf("no audio %d", i))
		}
		// Release: client unpublishes (local mute) and backend revokes.
		release := time.Now()
		_ = u.Room.LocalParticipant.UnpublishTrack(pub.SID())
		r, err := e.setPublish(ctx, room, "user-a", false)
		if err != nil {
			failures = append(failures, fmt.Sprintf("revoke %d: %v", i, err))
		}
		revoke = append(revoke, r)
		time.Sleep(700 * time.Millisecond)
		if n, last := arr.between("user-a", release, time.Now()); n > 0 {
			releaseSilence = append(releaseSilence, last.Sub(release))
		} else {
			releaseSilence = append(releaseSilence, 0)
		}
		waitPerm(u, false, time.Second)
		time.Sleep(300 * time.Millisecond)
	}
	fmt.Printf("  grant API (UpdateParticipant)         %s\n", grant)
	fmt.Printf("  grant → client sees permission         %s\n", permSeen)
	fmt.Printf("  publish call (after permission)        %s\n", publish)
	fmt.Printf("  PRESS → first packet at Host           %s\n", pressAudio)
	fmt.Printf("  revoke API                             %s\n", revoke)
	fmt.Printf("  release → last packet at Host          %s\n", releaseSilence)
	expect(sc, "Every cycle granted, published and heard", len(failures) == 0 && len(pressAudio) == cycles, "cycles=%d heard=%d failures=%v", cycles, len(pressAudio), failures)
}

// P3: a modified client ignores release and keeps transmitting; server revoke stops it.
func (e *env) p3(ctx context.Context) {
	const sc = "P3 modified client ignores release"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p3")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)}, lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack})
	must(err)
	defer host.Leave()
	u, err := e.Join(room, "user-a", userGrant, lkbot.Opts{})
	must(err)
	defer u.Leave()
	var stop dist
	var after int
	var republishOK int
	for i := 0; i < 10; i++ {
		_, _ = e.setPublish(ctx, room, "user-a", true)
		waitPerm(u, true, 2*time.Second)
		if _, err := publishAsync(u, e.tone, 3*time.Second); err != nil {
			continue
		}
		time.Sleep(time.Second)
		rv := time.Now()
		_, _ = e.setPublish(ctx, room, "user-a", false) // client does NOT unpublish
		time.Sleep(1500 * time.Millisecond)
		_, last := arr.between("user-a", rv, time.Now())
		if !last.IsZero() {
			stop = append(stop, last.Sub(rv))
		} else {
			stop = append(stop, 0)
		}
		// Anything 1 s after revoke counts as leaked.
		n, _ := arr.between("user-a", rv.Add(time.Second), time.Now())
		after += n
		// Modified client immediately tries to publish again without a grant.
		t := time.Now()
		if _, err := publishAsync(u, e.tone, 3*time.Second); err == nil {
			republishOK++
		}
		time.Sleep(500 * time.Millisecond)
		n2, _ := arr.between("user-a", t, time.Now())
		after += n2
	}
	fmt.Printf("  revoke → last packet at Host            %s\n", stop)
	expect(sc, "Server revoke stops a client that ignores release", after == 0, "packets >1 s after revoke or after re-publish attempt=%d", after)
	expect(sc, "Re-publish without grant refused", republishOK == 0, "accepted=%d/10", republishOK)
}

// P4: rapid repeated PTT with concurrent overlapping grant/revoke calls.
func (e *env) p4(ctx context.Context, cycles int) {
	const sc = "P4 rapid repeated PTT"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p4")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)}, lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack})
	must(err)
	defer host.Leave()
	u, err := e.Join(room, "user-a", userGrant, lkbot.Opts{})
	must(err)
	defer u.Leave()
	var errs int
	// The backend serialises per User (ADR-0005), so calls are issued in order
	// with short gaps: 150 ms pressed, 80 ms released.
	for i := 0; i < cycles; i++ {
		if _, err := e.setPublish(ctx, room, "user-a", true); err != nil {
			errs++
		}
		time.Sleep(150 * time.Millisecond)
		if _, err := e.setPublish(ctx, room, "user-a", false); err != nil {
			errs++
		}
		time.Sleep(80 * time.Millisecond)
	}
	end := time.Now()
	ok := true
	if _, seen := waitPerm(u, false, 2*time.Second); !seen {
		ok = false
	}
	pi, err := e.RS.GetParticipant(ctx, &livekit.RoomParticipantIdentity{Room: room, Identity: "user-a"})
	srvPub := err == nil && pi.Permission.GetCanPublish()
	_, perr := publishAsync(u, e.tone, 3*time.Second)
	time.Sleep(time.Second)
	n, _ := arr.between("user-a", end, time.Now())
	expect(sc, "After the final release the server state is publish=false", ok && !srvPub, "client=false seen=%v, server canPublish=%v, API errors=%d/%d", ok, srvPub, errs, 2*cycles)
	expect(sc, "No audio possible after the final release", perr != nil && n == 0, "publish err=%v, pkts=%d", perr, n)
}

// P5: N Users press simultaneously.
func (e *env) p5(ctx context.Context, users int) {
	sc := fmt.Sprintf("P5 %d simultaneous presses", users)
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p5")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)}, lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack})
	must(err)
	defer host.Leave()
	bots := make([]*lkbot.Bot, users)
	for i := range bots {
		b, err := e.Join(room, fmt.Sprintf("user-%02d", i), userGrant, lkbot.Opts{})
		must(err)
		defer b.Leave()
		bots[i] = b
	}
	var mu sync.Mutex
	var grant, pressAudio dist
	var wg sync.WaitGroup
	press := time.Now()
	pubs := make([]*lksdk.LocalTrackPublication, users)
	for i, b := range bots {
		wg.Add(1)
		go func(i int, b *lkbot.Bot) {
			defer wg.Done()
			g, err := e.setPublish(ctx, room, b.Name, true)
			if err != nil {
				return
			}
			waitPerm(b, true, 3*time.Second)
			p, err := publishAsync(b, e.tone, 5*time.Second)
			if err != nil {
				return
			}
			mu.Lock()
			grant = append(grant, g)
			pubs[i] = p
			mu.Unlock()
		}(i, b)
	}
	wg.Wait()
	time.Sleep(2 * time.Second)
	heard := 0
	for _, b := range bots {
		if f, ok := arr.firstAfter(b.Name, press); ok {
			heard++
			pressAudio = append(pressAudio, f.Sub(press))
		}
	}
	rel := time.Now()
	var rv dist
	for i, b := range bots {
		wg.Add(1)
		go func(i int, b *lkbot.Bot) {
			defer wg.Done()
			if pubs[i] != nil {
				_ = b.Room.LocalParticipant.UnpublishTrack(pubs[i].SID())
			}
			d, _ := e.setPublish(ctx, room, b.Name, false)
			mu.Lock()
			rv = append(rv, d)
			mu.Unlock()
		}(i, b)
	}
	wg.Wait()
	time.Sleep(1500 * time.Millisecond)
	leaked := 0
	for _, b := range bots {
		n, _ := arr.between(b.Name, rel.Add(time.Second), time.Now())
		leaked += n
	}
	fmt.Printf("  grant API under concurrency             %s\n", grant)
	fmt.Printf("  PRESS → first packet at Host           %s\n", pressAudio)
	fmt.Printf("  revoke API under concurrency            %s\n", rv)
	expect(sc, "All simultaneous speakers heard by the Host", heard == users, "%d/%d", heard, users)
	expect(sc, "Nothing heard >1 s after simultaneous release", leaked == 0, "pkts=%d", leaked)
}

// P6: reconnect while granted, and refreshed-token replay.
func (e *env) p6(ctx context.Context) {
	const sc = "P6 reconnect and refreshed-token replay"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p6")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)}, lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack})
	must(err)
	defer host.Leave()
	u, err := e.Join(room, "user-a", userGrant, lkbot.Opts{})
	must(err)
	initial := clientToken(u.Room)

	// (a) Does the client receive a refreshed token reflecting the grant?
	_, _ = e.setPublish(ctx, room, "user-a", true)
	waitPerm(u, true, 2*time.Second)
	var granted string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if t := clientToken(u.Room); t != "" && t != initial && canPublishClaim(t) {
			granted = t
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	fmt.Printf("  refreshed token with canPublish=true received during grant: %v (expires in %s)\n", granted != "", tokenTTL(granted))

	// (b) Revoke; then replay the captured token as a fresh connection.
	_, _ = e.setPublish(ctx, room, "user-a", false)
	waitPerm(u, false, 2*time.Second)
	u.Leave()
	time.Sleep(time.Second)
	if granted != "" {
		cb := lksdk.NewRoomCallback()
		r, err := lksdk.ConnectToRoomWithToken(e.WSURL, granted, cb, lksdk.WithAutoSubscribe(false))
		if err != nil {
			expect(sc, "Replayed refreshed token rejected", true, "connect err=%v", err)
		} else {
			replay := &lkbot.Bot{Name: "user-a", Room: r}
			t := time.Now()
			_, perr := publishAsync(replay, e.tone, 5*time.Second)
			time.Sleep(2 * time.Second)
			n, _ := arr.between("user-a", t, time.Now())
			expect(sc, "Replayed refreshed token cannot publish without an active grant", n == 0,
				"connected with replayed token; client canPublish=%v; publish err=%v; pkts at Host=%d",
				r.LocalParticipant.Permissions().GetCanPublish(), perr, n)
			// Mitigation: backend reconciles on participant_joined → revoke.
			rv := time.Now()
			_, _ = e.setPublish(ctx, room, "user-a", false)
			time.Sleep(1500 * time.Millisecond)
			n2, _ := arr.between("user-a", rv.Add(time.Second), time.Now())
			expect(sc, "Join-time reconciliation (revoke on participant_joined) stops a replayed grant", n2 == 0, "pkts >1 s after reconcile=%d", n2)
			r.Disconnect()
		}
	} else {
		expect(sc, "No refreshed token carrying publish permission observed", true, "")
	}

	// (c) Reconnect with the backend-minted join token while a grant was active.
	u2, err := e.Join(room, "user-b", userGrant, lkbot.Opts{})
	must(err)
	_, _ = e.setPublish(ctx, room, "user-b", true)
	waitPerm(u2, true, 2*time.Second)
	u2.Leave() // network loss without release
	time.Sleep(time.Second)
	u3, err := e.Join(room, "user-b", userGrant, lkbot.Opts{})
	must(err)
	defer u3.Leave()
	t := time.Now()
	_, perr := publishAsync(u3, e.tone, 5*time.Second)
	time.Sleep(2 * time.Second)
	n, _ := arr.between("user-b", t, time.Now())
	expect(sc, "Rejoin with backend join token after disconnect mid-grant starts without publish", n == 0 && perr != nil, "publish err=%v, pkts=%d", perr, n)
}

// P7: mitigation — an in-room server observer (the hidden recorder in
// production) revokes publish permission whenever a participant connects or
// publishes without an active lease. Replays the captured refreshed token.
func (e *env) p7(ctx context.Context, joinTTL time.Duration) {
	sc := fmt.Sprintf("P7 replay vs. in-room lease guard (join token TTL %s)", joinTTL)
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "p7")
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	var lmu sync.Mutex
	lease := map[string]bool{}
	hasLease := func(id string) bool { lmu.Lock(); defer lmu.Unlock(); return lease[id] }
	var revokes sync.Map // identity → time of guard revoke
	guard := func(id string) {
		if strings.HasPrefix(id, "user-") && !hasLease(id) {
			if _, err := e.setPublish(ctx, room, id, false); err == nil {
				revokes.LoadOrStore(id, time.Now())
			}
		}
	}
	arr := &arrivals{at: map[string][]time.Time{}}
	host, err := e.Join(room, "recorder", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true), Hidden: true, Recorder: true},
		lkbot.Opts{AutoSubscribe: true, OnTrack: arr.onTrack,
			OnParticipantConnected: func(rp *lksdk.RemoteParticipant) { go guard(rp.Identity()) },
			OnTrackPublished: func(_ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
				go guard(rp.Identity())
			}})
	must(err)
	defer host.Leave()

	e.TokenTTL = joinTTL
	u, err := e.Join(room, "user-a", userGrant, lkbot.Opts{})
	e.TokenTTL = 0
	must(err)
	initial := clientToken(u.Room)
	lmu.Lock()
	lease["user-a"] = true
	lmu.Unlock()
	_, _ = e.setPublish(ctx, room, "user-a", true)
	waitPerm(u, true, 2*time.Second)
	var granted string
	for dl := time.Now().Add(5 * time.Second); time.Now().Before(dl); time.Sleep(20 * time.Millisecond) {
		if t := clientToken(u.Room); t != initial && canPublishClaim(t) {
			granted = t
			break
		}
	}
	fmt.Printf("  join token expires in %s; refreshed token (canPublish=%v) expires in %s\n", tokenTTL(initial), granted != "", tokenTTL(granted))
	lmu.Lock()
	lease["user-a"] = false
	lmu.Unlock()
	_, _ = e.setPublish(ctx, room, "user-a", false)
	u.Leave()
	time.Sleep(time.Second)
	if granted == "" {
		expect(sc, "refreshed token captured", false, "none observed")
		return
	}
	const tries = 5
	var leakedPkts []int
	var window dist
	for i := 0; i < tries; i++ {
		revokes.Delete("user-a")
		r, err := lksdk.ConnectToRoomWithToken(e.WSURL, granted, lksdk.NewRoomCallback(), lksdk.WithAutoSubscribe(false))
		if err != nil {
			fmt.Printf("  replay %d: connect refused: %v\n", i, err)
			continue
		}
		replay := &lkbot.Bot{Name: "user-a", Room: r}
		t := time.Now()
		_, _ = publishAsync(replay, e.tone, 5*time.Second)
		time.Sleep(2500 * time.Millisecond)
		n, last := arr.between("user-a", t, time.Now())
		leakedPkts = append(leakedPkts, n)
		if n > 0 {
			first, _ := arr.firstAfter("user-a", t)
			window = append(window, last.Sub(first)+20*time.Millisecond)
		}
		r.Disconnect()
		time.Sleep(time.Second)
	}
	fmt.Printf("  packets reaching the recorder per replay: %v; audible window %s\n", leakedPkts, window)
	total := 0
	for _, n := range leakedPkts {
		total += n
	}
	expect(sc, "Replay of refreshed token yields no audio under the lease guard", total == 0, "packets=%d over %d replays", total, tries)
}

// ---- token helpers (a modified client can read its own refreshed token) ----

func clientToken(r *lksdk.Room) string {
	v := reflect.ValueOf(r).Elem().FieldByName("engine")
	if !v.IsValid() || v.IsNil() {
		return ""
	}
	eng := reflect.NewAt(v.Type().Elem(), unsafe.Pointer(v.Pointer())).Elem()
	cm := eng.FieldByName("connectionManager")
	if !cm.IsValid() || cm.IsNil() {
		return ""
	}
	tok := reflect.NewAt(cm.Type().Elem(), unsafe.Pointer(cm.Pointer())).Elem().FieldByName("token")
	if !tok.IsValid() {
		return ""
	}
	return reflect.NewAt(tok.Type(), unsafe.Pointer(tok.UnsafeAddr())).Elem().String()
}

func claims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func canPublishClaim(tok string) bool {
	v, _ := claims(tok)["video"].(map[string]any)
	b, _ := v["canPublish"].(bool)
	return b
}

func tokenTTL(tok string) time.Duration {
	exp, _ := claims(tok)["exp"].(float64)
	if exp == 0 {
		return 0
	}
	return time.Until(time.Unix(int64(exp), 0)).Round(time.Second)
}

func must(err error) {
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "fatal:", err)
	os.Exit(1)
}

func main() {
	envFile := flag.String("env-file", "../.env", ".env path")
	only := flag.String("only", "", "comma-separated scenarios (p1..p6)")
	cycles := flag.Int("cycles", 30, "PTT cycles for P2")
	rapid := flag.Int("rapid", 40, "cycles for P4")
	users := flag.Int("users", 20, "simultaneous Users for P5")
	flag.Parse()
	le, err := lkbot.LoadEnv(*envFile)
	must(err)
	e := &env{Env: le, tone: "testdata/tone_1170.ogg"}
	ctx := context.Background()
	run := map[string]func(){
		"p1": func() { e.p1(ctx) }, "p2": func() { e.p2(ctx, *cycles) }, "p3": func() { e.p3(ctx) },
		"p4": func() { e.p4(ctx, *rapid) }, "p5": func() { e.p5(ctx, *users) }, "p6": func() { e.p6(ctx) },
		"p7": func() { e.p7(ctx, 2*time.Minute) },
	}
	order := []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7"}
	if *only != "" {
		order = strings.Split(*only, ",")
	}
	fmt.Printf("Server-enforced PTT experiment against %s (%s)\n", e.WSURL, time.Now().Format(time.RFC3339))
	for _, k := range order {
		run[k]()
	}
	failed := 0
	for _, c := range checks {
		if !c.pass {
			failed++
		}
	}
	fmt.Printf("\n== Summary: %d checks, %d failed\n", len(checks), failed)
}
