// Command audio-routing runs experiment E9 (docs/architecture/05-recording-design-and-poc-plan.md):
// can a modified/custom client hear another User, or publish where it must
// not, under each candidate LiveKit design?
//
// All "clients" are Go bots built on the LiveKit SDK. They are not the Flutter
// app and deliberately do not follow app conventions: a "malicious" bot
// subscribes to every track it can see and publishes wherever the server lets
// it. Results are measured, not inferred: we count RTP packets each bot
// actually receives from each publisher.
//
// This is PoC code, not production code.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
)

type env struct {
	wsURL, httpURL, key, secret string
	rs                          *lksdk.RoomServiceClient
}

// ---- participant bot ---------------------------------------------------------------

type bot struct {
	name string
	room *lksdk.Room
	mu   sync.Mutex
	rx   map[string]*atomic.Int64 // publisher identity -> RTP packets received
	fail map[string]int           // publisher identity -> subscription failures
}

type botOpts struct {
	aggressive bool // subscribe to every published track (modified client)
	autoSub    bool
}

func (e *env) token(room, identity string, g auth.VideoGrant) string {
	g.Room, g.RoomJoin = room, true
	t, err := auth.NewAccessToken(e.key, e.secret).SetIdentity(identity).SetValidFor(10 * time.Minute).SetVideoGrant(&g).ToJWT()
	must(err)
	return t
}

func (e *env) join(room, identity string, g auth.VideoGrant, o botOpts) (*bot, error) {
	b := &bot{name: identity, rx: map[string]*atomic.Int64{}, fail: map[string]int{}}
	cb := lksdk.NewRoomCallback()
	cb.ParticipantCallback.OnTrackSubscribed = func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
		ctr := b.counter(rp.Identity())
		go func() {
			for {
				if _, _, err := tr.ReadRTP(); err != nil {
					return
				}
				ctr.Add(1)
			}
		}()
	}
	cb.ParticipantCallback.OnTrackSubscriptionFailed = func(_ string, rp *lksdk.RemoteParticipant) {
		b.mu.Lock()
		b.fail[rp.Identity()]++
		b.mu.Unlock()
	}
	if o.aggressive {
		cb.ParticipantCallback.OnTrackPublished = func(pub *lksdk.RemoteTrackPublication, _ *lksdk.RemoteParticipant) {
			_ = pub.SetSubscribed(true)
		}
	}
	r, err := lksdk.ConnectToRoomWithToken(e.wsURL, e.token(room, identity, g), cb, lksdk.WithAutoSubscribe(o.autoSub))
	if err != nil {
		return nil, fmt.Errorf("%s join %s: %w", identity, room, err)
	}
	b.room = r
	if o.aggressive { // also grab tracks published before we joined
		for _, rp := range r.GetRemoteParticipants() {
			for _, p := range rp.TrackPublications() {
				if rpub, ok := p.(*lksdk.RemoteTrackPublication); ok {
					_ = rpub.SetSubscribed(true)
				}
			}
		}
	}
	return b, nil
}

func (b *bot) counter(id string) *atomic.Int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c, ok := b.rx[id]; ok {
		return c
	}
	c := &atomic.Int64{}
	b.rx[id] = c
	return c
}

func (b *bot) received(from string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c, ok := b.rx[from]; ok {
		return c.Load()
	}
	return 0
}

// subscribeTo subscribes to all tracks of one remote participant (honest client behaviour).
func (b *bot) subscribeTo(identity string) {
	for _, rp := range b.room.GetRemoteParticipants() {
		if rp.Identity() != identity {
			continue
		}
		for _, p := range rp.TrackPublications() {
			if rpub, ok := p.(*lksdk.RemoteTrackPublication); ok {
				_ = rpub.SetSubscribed(true)
			}
		}
	}
}

func (b *bot) publish(file string) (string, error) {
	tr, err := lksdk.NewLocalFileTrack(file, lksdk.ReaderTrackWithFrameDuration(20*time.Millisecond))
	if err != nil {
		return "", err
	}
	pub, err := b.room.LocalParticipant.PublishTrack(tr, &lksdk.TrackPublicationOptions{Name: "mic", Source: livekit.TrackSource_MICROPHONE})
	if err != nil {
		return "", err
	}
	return pub.SID(), nil
}

func (b *bot) restrictTo(identities ...string) {
	var perms []*livekit.TrackPermission
	for _, id := range identities {
		perms = append(perms, &livekit.TrackPermission{ParticipantIdentity: id, AllTracks: true})
	}
	b.room.LocalParticipant.SetSubscriptionPermission(&livekit.SubscriptionPermission{AllParticipants: false, TrackPermissions: perms})
}

func (b *bot) leave() {
	if b != nil && b.room != nil {
		b.room.Disconnect()
	}
}

// ---- results ----------------------------------------------------------------------------

type check struct {
	scenario, claim string
	pass            bool
	detail          string
}

var results []check

func expect(scenario, claim string, pass bool, detail string, args ...any) {
	results = append(results, check{scenario, claim, pass, fmt.Sprintf(detail, args...)})
	mark := "PASS"
	if !pass {
		mark = "FAIL"
	}
	fmt.Printf("  [%s] %s — %s\n", mark, claim, fmt.Sprintf(detail, args...))
}

// heard: more than ~1 s of 20 ms frames.
func heard(n int64) bool { return n > 50 }

func (e *env) newRoom(ctx context.Context, prefix string) string {
	name := fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	_, err := e.rs.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: name, EmptyTimeout: 60})
	must(err)
	return name
}

var (
	listen = 6 * time.Second
	tdir   = "testdata" // run from poc/
	tone   = func(f int) string { return fmt.Sprintf("%s/tone_%d.ogg", tdir, f) }
	t      = func(b bool) *bool { return &b }
)

// ---- scenarios ----------------------------------------------------------------------------

// V1: one room; Users restrict their own track to the Host via publisher-side
// subscription permissions (the original design).
func (e *env) v1(ctx context.Context) {
	const sc = "V1 single room + publisher permissions"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "v1")
	defer e.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	userGrant := auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(true), CanPublishSources: []string{"microphone"}}

	host, err := e.join(room, "host", auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(true)}, botOpts{autoSub: true})
	must(err)
	defer host.leave()
	a, err := e.join(room, "user-a", userGrant, botOpts{})
	must(err)
	defer a.leave()
	a.restrictTo("host")
	evil, err := e.join(room, "user-evil", userGrant, botOpts{aggressive: true, autoSub: true})
	must(err)
	defer evil.leave()
	evil2, err := e.join(room, "user-evil2", userGrant, botOpts{aggressive: true, autoSub: true})
	must(err)
	defer evil2.leave()

	_, err = host.publish(tone(440))
	must(err)
	_, err = a.publish(tone(660))
	must(err)
	_, err = evil.publish(tone(880)) // modified client: does NOT restrict its own track
	must(err)
	time.Sleep(500 * time.Millisecond)
	a.subscribeTo("host")
	time.Sleep(listen)

	expect(sc, "Host hears honest User A", heard(host.received("user-a")), "host<-A %d pkts", host.received("user-a"))
	expect(sc, "Modified client cannot hear honest User A (A restricted its track)", !heard(evil.received("user-a")),
		"evil<-A %d pkts", evil.received("user-a"))
	expect(sc, "Honest User A does not hear a modified client", !heard(a.received("user-evil")),
		"A<-evil %d pkts", a.received("user-evil"))
	// The design's weakness: isolation depends on the *publisher's* client.
	leak := heard(evil2.received("user-evil"))
	expect(sc, "Two modified clients cannot hear each other (server-enforced?)", !leak,
		"evil2<-evil %d pkts (a modified publisher can open its own track)", evil2.received("user-evil"))
}

// V2: one room; Users get canSubscribe=false; the server subscribes each User
// to the Host track via RoomService.UpdateSubscriptions.
func (e *env) v2(ctx context.Context) {
	const sc = "V2 single room + canSubscribe=false + server UpdateSubscriptions"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "v2")
	defer e.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	userGrant := auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(false), CanPublishSources: []string{"microphone"}}

	host, err := e.join(room, "host", auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(true)}, botOpts{autoSub: true})
	must(err)
	defer host.leave()
	a, err := e.join(room, "user-a", userGrant, botOpts{})
	must(err)
	defer a.leave()
	evil, err := e.join(room, "user-evil", userGrant, botOpts{aggressive: true, autoSub: true})
	must(err)
	defer evil.leave()

	hostSID, err := host.publish(tone(440))
	must(err)
	_, err = a.publish(tone(660))
	must(err)
	_, err = evil.publish(tone(880))
	must(err)
	time.Sleep(time.Second)

	var updErr error
	for _, id := range []string{"user-a", "user-evil"} {
		_, err := e.rs.UpdateSubscriptions(ctx, &livekit.UpdateSubscriptionsRequest{Room: room, Identity: id,
			TrackSids: []string{hostSID}, Subscribe: true})
		updErr = errors.Join(updErr, err)
	}
	time.Sleep(listen)

	expect(sc, "Server can subscribe a canSubscribe=false User to the Host", heard(a.received("host")),
		"A<-host %d pkts (UpdateSubscriptions err=%v)", a.received("host"), updErr)
	expect(sc, "Host hears User A", heard(host.received("user-a")), "host<-A %d pkts", host.received("user-a"))
	expect(sc, "Modified client cannot hear User A", !heard(evil.received("user-a")), "evil<-A %d pkts", evil.received("user-a"))
}

// V3: split rooms. LISTEN room: only the Host can publish; Users subscribe.
// TALK room: Users publish their microphone; only the Host (and recorder) can
// subscribe. Isolation is defined purely by server-issued grants.
func (e *env) v3(ctx context.Context) {
	const sc = "V3 split rooms (listen/talk) — grants only"
	fmt.Println("\n== " + sc)
	listenRoom, talkRoom := e.newRoom(ctx, "v3-listen"), e.newRoom(ctx, "v3-talk")
	defer e.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: listenRoom})
	defer e.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: talkRoom})

	listenUser := auth.VideoGrant{CanPublish: t(false), CanSubscribe: t(true), CanPublishData: t(false)}
	talkUser := auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(false), CanPublishData: t(false), CanPublishSources: []string{"microphone"}}

	hostL, err := e.join(listenRoom, "host", auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(false)}, botOpts{})
	must(err)
	defer hostL.leave()
	hostT, err := e.join(talkRoom, "host", auth.VideoGrant{CanPublish: t(false), CanSubscribe: t(true)}, botOpts{autoSub: true})
	must(err)
	defer hostT.leave()
	recT, err := e.join(talkRoom, "recorder", auth.VideoGrant{CanPublish: t(false), CanSubscribe: t(true), Hidden: true, Recorder: true}, botOpts{autoSub: true})
	must(err)
	defer recT.leave()

	var bots []*bot
	joinBoth := func(id string, file string, aggressive bool) (*bot, *bot) {
		l, err := e.join(listenRoom, id, listenUser, botOpts{autoSub: true, aggressive: aggressive})
		must(err)
		tk, err := e.join(talkRoom, id, talkUser, botOpts{autoSub: true, aggressive: aggressive})
		must(err)
		_, err = tk.publish(file)
		must(err)
		bots = append(bots, l, tk)
		return l, tk
	}
	aL, aT := joinBoth("user-a", tone(660), false)
	bL, bT := joinBoth("user-b", tone(990), false)
	evilL, evilT := joinBoth("user-evil", tone(880), true)
	defer func() {
		for _, b := range bots {
			b.leave()
		}
	}()
	_, err = hostL.publish(tone(440))
	must(err)

	// Modified client tries to publish into the LISTEN room (would reach every User).
	_, evilPubErr := evilL.publish(tone(880))
	time.Sleep(listen)

	expect(sc, "Users hear the Host (listen room)", heard(aL.received("host")) && heard(bL.received("host")),
		"A<-host %d, B<-host %d pkts", aL.received("host"), bL.received("host"))
	expect(sc, "Host hears all Users simultaneously (talk room)",
		heard(hostT.received("user-a")) && heard(hostT.received("user-b")) && heard(hostT.received("user-evil")),
		"host<-A %d, host<-B %d, host<-evil %d", hostT.received("user-a"), hostT.received("user-b"), hostT.received("user-evil"))
	expect(sc, "Hidden recorder receives every User track", heard(recT.received("user-a")) && heard(recT.received("user-b")),
		"rec<-A %d, rec<-B %d", recT.received("user-a"), recT.received("user-b"))
	expect(sc, "Modified client cannot hear Users in the talk room", !heard(evilT.received("user-a")) && !heard(evilT.received("user-b")),
		"evil<-A %d, evil<-B %d", evilT.received("user-a"), evilT.received("user-b"))
	expect(sc, "Honest Users never hear each other", !heard(aT.received("user-b")) && !heard(bT.received("user-a")),
		"A<-B %d, B<-A %d", aT.received("user-b"), bT.received("user-a"))
	expect(sc, "Modified client cannot publish into the listen room", evilPubErr != nil && !heard(aL.received("user-evil")),
		"publish err=%v; A<-evil(listen) %d pkts", evilPubErr, aL.received("user-evil"))
	expect(sc, "Two modified clients cannot reach each other", !heard(evilL.received("user-evil")),
		"evil(listen)<-evil %d pkts", evilL.received("user-evil"))
}

// V4: server-enforced Host mute in the talk room via UpdateParticipant.
func (e *env) v4(ctx context.Context) {
	const sc = "V4 server-enforced mute (UpdateParticipant)"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "v4-talk")
	defer e.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	talkUser := auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(false), CanPublishSources: []string{"microphone"}}

	host, err := e.join(room, "host", auth.VideoGrant{CanPublish: t(false), CanSubscribe: t(true)}, botOpts{autoSub: true})
	must(err)
	defer host.leave()
	a, err := e.join(room, "user-a", talkUser, botOpts{})
	must(err)
	defer a.leave()
	_, err = a.publish(tone(660))
	must(err)
	time.Sleep(3 * time.Second)
	before := host.received("user-a")

	start := time.Now()
	_, muteErr := e.rs.UpdateParticipant(ctx, &livekit.UpdateParticipantRequest{Room: room, Identity: "user-a",
		Permission: &livekit.ParticipantPermission{CanPublish: false, CanSubscribe: false}})
	muteLatency := time.Since(start)
	time.Sleep(time.Second) // settle
	afterMute := host.received("user-a")
	_, republishErr := a.publish(tone(990)) // modified client tries to keep talking
	time.Sleep(4 * time.Second)
	afterRepublish := host.received("user-a")

	expect(sc, "Host received User A before mute", heard(before), "%d pkts", before)
	expect(sc, "Server mute stops User A's audio at the Host", muteErr == nil && afterRepublish-afterMute <= 5,
		"pkts in 4s after mute=%d (API err=%v, API latency=%s)", afterRepublish-afterMute, muteErr, muteLatency.Round(time.Millisecond))
	expect(sc, "Muted User cannot re-publish", republishErr != nil, "republish err=%v", republishErr)

	_, unmuteErr := e.rs.UpdateParticipant(ctx, &livekit.UpdateParticipantRequest{Room: room, Identity: "user-a",
		Permission: &livekit.ParticipantPermission{CanPublish: true, CanSubscribe: false,
			CanPublishSources: []livekit.TrackSource{livekit.TrackSource_MICROPHONE}}})
	time.Sleep(time.Second)
	_, err = a.publish(tone(990))
	time.Sleep(3 * time.Second)
	expect(sc, "Only the Host (server) can unmute; User can publish again after unmute",
		unmuteErr == nil && err == nil && heard(host.received("user-a")-afterRepublish),
		"unmute err=%v, publish err=%v, pkts=%d", unmuteErr, err, host.received("user-a")-afterRepublish)
}

// V5: can a User publish a non-microphone source (e.g. screen-share audio) to bypass mic rules?
func (e *env) v5(ctx context.Context) {
	const sc = "V5 source restriction (canPublishSources=[microphone])"
	fmt.Println("\n== " + sc)
	room := e.newRoom(ctx, "v5")
	defer e.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	u, err := e.join(room, "user-a", auth.VideoGrant{CanPublish: t(true), CanSubscribe: t(false), CanPublishSources: []string{"microphone"}}, botOpts{})
	must(err)
	defer u.leave()
	tr, err := lksdk.NewLocalFileTrack(tone(660))
	must(err)
	_, pubErr := u.room.LocalParticipant.PublishTrack(tr, &lksdk.TrackPublicationOptions{Name: "screen", Source: livekit.TrackSource_SCREEN_SHARE_AUDIO})
	expect(sc, "Publishing a non-microphone source is rejected", pubErr != nil, "err=%v", pubErr)
}

func main() {
	envFile := flag.String("env-file", "../../.env", "path to .env")
	only := flag.String("only", "", "comma-separated scenarios (v1..v5)")
	flag.Parse()
	vals := loadEnv(*envFile)
	host := "localhost:" + def(vals["LIVEKIT_HTTP_HOST_PORT"], "57880")
	e := &env{wsURL: "ws://" + host, httpURL: "http://" + host, key: vals["LIVEKIT_API_KEY"], secret: vals["LIVEKIT_API_SECRET"]}
	if e.key == "" || e.secret == "" {
		fmt.Fprintln(os.Stderr, "LIVEKIT_API_KEY/SECRET missing in", *envFile)
		os.Exit(2)
	}
	e.rs = lksdk.NewRoomServiceClient(e.httpURL, e.key, e.secret)
	ctx := context.Background()

	run := map[string]func(context.Context){"v1": e.v1, "v2": e.v2, "v3": e.v3, "v4": e.v4, "v5": e.v5}
	order := []string{"v1", "v2", "v3", "v4", "v5"}
	if *only != "" {
		order = strings.Split(*only, ",")
	}
	fmt.Printf("E9 audio-routing experiment against %s (%s)\n", e.wsURL, time.Now().Format(time.RFC3339))
	for _, k := range order {
		run[k](ctx)
	}

	fmt.Println("\n== Summary")
	failed := 0
	sort.SliceStable(results, func(i, j int) bool { return results[i].scenario < results[j].scenario })
	for _, r := range results {
		if !r.pass {
			failed++
		}
	}
	fmt.Printf("%d checks, %d failed\n", len(results), failed)
}

func loadEnv(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	must(err)
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func def(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}
