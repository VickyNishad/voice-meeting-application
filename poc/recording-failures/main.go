// Command recording-failures is recording experiment E6: failure cases for the
// per-track recorder under server-enforced PTT (ADR-0005).
//
// PTT segments are the server lease [granted_at, ended_at]. A segment's audio is
// the recorder's capture of that User's TALK track inside the lease; the Host
// track is captured separately. For every case we check:
//   - isolation: every packet in the segment belongs to that User's source (MD5
//     attribution against every source file) — never another User or the Host;
//   - status: COMPLETE / PARTIAL (with cause) / FAILED — explicit, never silent;
//   - boundaries: no audio before the grant; audio after the end is excluded;
//   - files: every Ogg the recorder wrote (including after a crash) is readable.
//
// The recorder runs as a child process (-mode recorder) so it can be killed
// with SIGKILL; a publisher can also run as a child to simulate network loss.
package main

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"

	"voicemeetingplatform/poc/internal/lkbot"
)

const ffmpegImage = "linuxserver/ffmpeg:latest"

var (
	envFile = flag.String("env-file", "../.env", ".env path")
	mode    = flag.String("mode", "run", "run | recorder | publisher")
	roomL   = flag.String("listen-room", "", "")
	roomT   = flag.String("talk-room", "", "")
	outDir  = flag.String("out", "out/e6", "output directory")
	gen     = flag.Int("gen", 0, "recorder generation")
	ident   = flag.String("identity", "", "publisher identity")
	tone    = flag.String("tone", "", "publisher tone file")
	only    = flag.String("only", "", "comma-separated cases")
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

// ---------------------------------------------------------------- recorder child

func runRecorder(e *lkbot.Env) {
	_ = os.MkdirAll(*outDir, 0o755)
	idx, err := os.OpenFile(filepath.Join(*outDir, fmt.Sprintf("gen%d-index.csv", *gen)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	must(err)
	var mu sync.Mutex
	line := func(s string) { mu.Lock(); _, _ = idx.WriteString(s); mu.Unlock() } // unbuffered: survives SIGKILL
	onTrack := func(room string) func(*webrtc.TrackRemote, *lksdk.RemoteParticipant) {
		return func(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant) {
			name := fmt.Sprintf("gen%d-%s-%s-%s.ogg", *gen, room, rp.Identity(), tr.ID())
			w, err := oggwriter.New(filepath.Join(*outDir, name), 48000, 2)
			if err != nil {
				return
			}
			go func() {
				defer w.Close()
				for {
					p, _, err := tr.ReadRTP()
					if err != nil {
						return
					}
					_ = w.WriteRTP(p)
					h := md5.Sum(p.Payload)
					line(fmt.Sprintf("%d,%s,%s,%s,%d,%s\n", time.Now().UnixNano(), room, rp.Identity(), tr.ID(), p.SequenceNumber, hex.EncodeToString(h[:])))
				}
			}()
		}
	}
	g := auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true), Hidden: true, Recorder: true}
	l, err := e.Join(*roomL, fmt.Sprintf("recorder-g%d", *gen), g, lkbot.Opts{AutoSubscribe: true, OnTrack: onTrack("listen")})
	must(err)
	t, err := e.Join(*roomT, fmt.Sprintf("recorder-g%d", *gen), g, lkbot.Opts{AutoSubscribe: true, OnTrack: onTrack("talk")})
	must(err)
	fmt.Println("READY")
	for {
		line(fmt.Sprintf("%d,hb,,,,\n", time.Now().UnixNano()))
		time.Sleep(100 * time.Millisecond)
		if l.Room.ConnectionState() == lksdk.ConnectionStateDisconnected && t.Room.ConnectionState() == lksdk.ConnectionStateDisconnected {
			return
		}
	}
}

// ---------------------------------------------------------------- publisher child

func runPublisher(e *lkbot.Env) {
	b, err := e.Join(*roomT, *ident, userGrant, lkbot.Opts{})
	must(err)
	// Waits for the parent to grant, then publishes until killed.
	for !b.Room.LocalParticipant.Permissions().GetCanPublish() {
		time.Sleep(5 * time.Millisecond)
	}
	_, err = b.Publish(*tone)
	must(err)
	fmt.Println("PUBLISHING")
	select {}
}

var userGrant = auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(false), CanPublishData: lkbot.T(false),
	CanPublishSources: []string{"microphone"}}

// ---------------------------------------------------------------- harness

type lease struct {
	user, reason string
	grant, end   time.Time
}

type harness struct {
	*lkbot.Env
	ctx      context.Context
	l, t     string
	dir      string
	mu       sync.Mutex
	leases   []*lease
	open     map[string]*lease
	children []*exec.Cmd
	recGen   int
	rec      *exec.Cmd
	recs     map[int]*exec.Cmd
	cpuMu    sync.Mutex
	cpu      map[int]time.Duration // CPU time per recorder generation
}

var tones = map[string]string{"host": "testdata/host_440_long.ogg", "user-a": "testdata/tone_1170.ogg",
	"user-b": "testdata/tone_1630.ogg", "user-c": "testdata/tone_2370.ogg"}

func (h *harness) setPublish(id string, on bool) {
	p := &livekit.ParticipantPermission{CanPublish: on}
	if on {
		p.CanPublishSources = []livekit.TrackSource{livekit.TrackSource_MICROPHONE}
	}
	_, _ = h.RS.UpdateParticipant(h.ctx, &livekit.UpdateParticipantRequest{Room: h.t, Identity: id, Permission: p})
}

// press = backend grant (authoritative start after confirmation).
func (h *harness) press(id string) {
	h.setPublish(id, true)
	h.mu.Lock()
	l := &lease{user: id, grant: time.Now()}
	h.leases = append(h.leases, l)
	h.open[id] = l
	h.mu.Unlock()
}

// end = backend ends the lease (authoritative end) and revokes.
func (h *harness) end(id, reason string) {
	h.mu.Lock()
	l := h.open[id]
	delete(h.open, id)
	h.mu.Unlock()
	if l == nil {
		return // idempotent (duplicate stop)
	}
	l.end, l.reason = time.Now(), reason
	h.setPublish(id, false)
}

func (h *harness) startRecorder() {
	h.recGen++
	cmd := exec.Command(os.Args[0], "-mode", "recorder", "-env-file", *envFile, "-listen-room", h.l, "-talk-room", h.t,
		"-out", h.dir, "-gen", strconv.Itoa(h.recGen))
	out, _ := cmd.StdoutPipe()
	must(cmd.Start())
	h.rec = cmd
	if h.recs == nil {
		h.recs, h.cpu = map[int]*exec.Cmd{}, map[int]time.Duration{}
	}
	gen := h.recGen
	h.recs[gen] = cmd
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if sc.Text() == "READY" {
			break
		}
	}
	go func() {
		_ = cmd.Wait()
		if ps := cmd.ProcessState; ps != nil {
			h.cpuMu.Lock()
			h.cpu[gen] = ps.UserTime() + ps.SystemTime()
			h.cpuMu.Unlock()
		}
	}()
	time.Sleep(500 * time.Millisecond)
}

func (h *harness) killRecorder() { _ = h.rec.Process.Kill() }

func (h *harness) killGen(gen int) { _ = h.recs[gen].Process.Kill() }

// lastHeartbeat returns the newest heartbeat of a recorder generation.
func (h *harness) lastHeartbeat(gen int) time.Time {
	b, _ := os.ReadFile(filepath.Join(h.dir, fmt.Sprintf("gen%d-index.csv", gen)))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if c := strings.Split(lines[i], ","); len(c) == 6 && c[1] == "hb" {
			ns, _ := strconv.ParseInt(c[0], 10, 64)
			return time.Unix(0, ns)
		}
	}
	return time.Time{}
}

type userBot struct {
	b   *lkbot.Bot
	pub *lksdk.LocalTrackPublication
}

func (h *harness) join(id string) *userBot {
	b, err := h.Join(h.t, id, userGrant, lkbot.Opts{})
	must(err)
	return &userBot{b: b}
}

func (u *userBot) publish(id string) {
	for i := 0; i < 400 && !u.b.Room.LocalParticipant.Permissions().GetCanPublish(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	p, err := u.b.Publish(tones[id])
	if err == nil {
		u.pub = p
	}
}

func (u *userBot) unpublish() {
	if u.pub != nil {
		_ = u.b.Room.LocalParticipant.UnpublishTrack(u.pub.SID())
		u.pub = nil
	}
}

// ---------------------------------------------------------------- analysis

type pkt struct {
	at        time.Time
	room, id  string
	track     string
	gen       int
	seq       int
	hash      string
	heartbeat bool
}

func loadIndex(dir string) []pkt {
	var out []pkt
	files, _ := filepath.Glob(filepath.Join(dir, "gen*-index.csv"))
	for _, f := range files {
		g, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "gen"), "-index.csv"))
		b, _ := os.ReadFile(f)
		for _, ln := range strings.Split(string(b), "\n") {
			c := strings.Split(ln, ",")
			if len(c) != 6 {
				continue // includes a torn last line after SIGKILL
			}
			ns, err := strconv.ParseInt(c[0], 10, 64)
			if err != nil {
				continue
			}
			sq, _ := strconv.Atoi(c[4])
			out = append(out, pkt{at: time.Unix(0, ns), room: c[1], id: c[2], track: c[3], gen: g, seq: sq, hash: c[5], heartbeat: c[1] == "hb"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}

func sourceHashes() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for id, f := range tones {
		abs, _ := filepath.Abs(filepath.Dir(f))
		res, err := exec.Command("docker", "run", "--rm", "-v", filepath.ToSlash(abs)+":/w", "--entrypoint", "ffprobe", ffmpegImage,
			"-v", "error", "-select_streams", "a", "-show_data_hash", "MD5", "-show_entries", "packet=data_hash",
			"-of", "csv=p=0", "/w/"+filepath.Base(f)).Output()
		must(err)
		set := map[string]bool{}
		for _, l := range strings.Split(string(res), "\n") {
			l = strings.TrimPrefix(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(l), ",")), "MD5:")
			if l != "" {
				set[l] = true
			}
		}
		out[id] = set
	}
	return out
}

type verdict struct {
	status                     string
	own, foreign, unattributed int
	tailExcluded               int
	coverage                   float64
	duplicates, missingSeq     int
	recorderGap                time.Duration
	detail                     string
}

// segment evaluates one lease against the recorder's capture.
func segment(l *lease, idx []pkt, src map[string]map[string]bool) verdict {
	var v verdict
	var hbs []time.Time
	// Several recorders (hot standby) capture the same packets: de-duplicate by
	// (track, RTP sequence) and verify sequence continuity per track.
	seen := map[string]map[int]bool{}
	for _, p := range idx {
		if p.heartbeat {
			if !p.at.Before(l.grant.Add(-time.Second)) && !p.at.After(l.end.Add(time.Second)) {
				hbs = append(hbs, p.at)
			}
			continue
		}
		if p.room != "talk" || p.id != l.user {
			continue
		}
		if p.at.After(l.end) {
			if p.at.Before(l.end.Add(400 * time.Millisecond)) {
				v.tailExcluded++
			}
			continue
		}
		if p.at.Before(l.grant) {
			continue // earlier audio belongs to other leases; see unauthorized()
		}
		if seen[p.track] == nil {
			seen[p.track] = map[int]bool{}
		}
		if seen[p.track][p.seq] {
			v.duplicates++
			continue
		}
		seen[p.track][p.seq] = true
		switch {
		case src[l.user][p.hash]:
			v.own++
		default:
			attributed := false
			for id, s := range src {
				if id != l.user && s[p.hash] {
					v.foreign++
					attributed = true
				}
			}
			if !attributed {
				v.unattributed++ // e.g. silence/comfort frames generated by the SDK
			}
		}
	}
	// Recorder availability: longest heartbeat gap inside the lease.
	prev := l.grant
	for _, t := range hbs {
		if t.Before(l.grant) {
			continue
		}
		if t.After(l.end) {
			break
		}
		if g := t.Sub(prev); g > v.recorderGap {
			v.recorderGap = g
		}
		prev = t
	}
	if g := l.end.Sub(prev); g > v.recorderGap {
		v.recorderGap = g
	}
	for _, seqs := range seen {
		lo, hi := 1<<31, -1
		for s := range seqs {
			lo, hi = min(lo, s), max(hi, s)
		}
		if hi >= lo && hi-lo < 60000 {
			v.missingSeq += (hi - lo + 1) - len(seqs)
		}
	}
	dur := l.end.Sub(l.grant)
	v.coverage = float64(v.own) * 0.02 / dur.Seconds()
	// COMPLETE only when completeness is proven: no recorder outage and no RTP
	// sequence gap. Otherwise PARTIAL with the cause (never silently "complete").
	switch {
	case v.foreign > 0:
		v.status = "INVALID"
	case v.own == 0:
		v.status = "FAILED"
		v.detail = "no audio captured"
	case v.missingSeq > 0:
		v.status = "PARTIAL"
		v.detail = fmt.Sprintf("%d packets missing (RTP sequence gaps)", v.missingSeq)
	case v.recorderGap > 300*time.Millisecond:
		v.status = "PARTIAL"
		v.detail = fmt.Sprintf("recorder unavailable for %s", v.recorderGap.Round(10*time.Millisecond))
	case v.coverage < 0.85:
		v.status = "PARTIAL"
		v.detail = "audio stopped before the lease ended"
	default:
		v.status = "COMPLETE"
	}
	return v
}

func readable(dir string) (ok, bad []string) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.ogg"))
	abs, _ := filepath.Abs(dir)
	for _, f := range files {
		out, err := exec.Command("docker", "run", "--rm", "-v", filepath.ToSlash(abs)+":/w", "--entrypoint", "ffprobe", ffmpegImage,
			"-v", "error", "-count_packets", "-select_streams", "a", "-show_entries", "stream=nb_read_packets",
			"-of", "csv=p=0", "/w/"+filepath.Base(f)).CombinedOutput()
		n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(out)), ",")))
		if err != nil || n == 0 {
			bad = append(bad, fmt.Sprintf("%s (%s)", filepath.Base(f), strings.TrimSpace(string(out))))
		} else {
			ok = append(ok, filepath.Base(f))
		}
	}
	return
}

// ---------------------------------------------------------------- cases

type result struct {
	name    string
	leases  []*lease
	expect  map[string]string // user/reason → expected status set (e.g. "COMPLETE|PARTIAL")
	extra   []string
	extraOK bool
}

var results []result

func newHarness(name string) *harness {
	le, err := lkbot.LoadEnv(*envFile)
	must(err)
	h := &harness{Env: le, ctx: context.Background(), open: map[string]*lease{}}
	stamp := time.Now().UnixNano()
	h.l, h.t = fmt.Sprintf("e6-%s-l-%d", name, stamp), fmt.Sprintf("e6-%s-t-%d", name, stamp)
	h.dir = filepath.Join(*outDir, name)
	_ = os.RemoveAll(h.dir)
	must(os.MkdirAll(h.dir, 0o755))
	for _, r := range []string{h.l, h.t} {
		_, err := h.RS.CreateRoom(h.ctx, &livekit.CreateRoomRequest{Name: r, EmptyTimeout: 30})
		must(err)
	}
	return h
}

func (h *harness) close() {
	for _, c := range h.children {
		_ = c.Process.Kill()
	}
	if h.rec != nil {
		_ = h.rec.Process.Kill()
	}
	for _, r := range []string{h.l, h.t} {
		_, _ = h.RS.DeleteRoom(h.ctx, &livekit.DeleteRoomRequest{Room: r})
	}
}

func (h *harness) host() *lkbot.Bot {
	b, err := h.Join(h.l, "host", auth.VideoGrant{CanPublish: lkbot.T(true), CanSubscribe: lkbot.T(false),
		CanPublishSources: []string{"microphone"}}, lkbot.Opts{})
	must(err)
	_, err = b.Publish(tones["host"])
	must(err)
	return b
}

func caseReconnect() result {
	h := newHarness("reconnect")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	a := h.join("user-a")
	h.press("user-a")
	a.publish("user-a")
	time.Sleep(2 * time.Second)
	a.b.Leave() // connection lost mid-PTT; participant_left ends the lease
	h.end("user-a", "DISCONNECTED")
	time.Sleep(1500 * time.Millisecond)
	a2 := h.join("user-a") // reconnect: new session, no publish permission
	defer a2.b.Leave()
	time.Sleep(500 * time.Millisecond)
	h.press("user-a")
	a2.publish("user-a")
	time.Sleep(2 * time.Second)
	a2.unpublish()
	h.end("user-a", "RELEASED")
	time.Sleep(time.Second)
	return result{name: "E6.1 reconnect mid-PTT", leases: h.leases,
		expect: map[string]string{"user-a/DISCONNECTED": "COMPLETE", "user-a/RELEASED": "COMPLETE"}}
}

func caseNetworkDrop() result {
	h := newHarness("netdrop")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	cmd := exec.Command(os.Args[0], "-mode", "publisher", "-env-file", *envFile, "-talk-room", h.t, "-identity", "user-b", "-tone", tones["user-b"])
	out, _ := cmd.StdoutPipe()
	must(cmd.Start())
	h.children = append(h.children, cmd)
	time.Sleep(2 * time.Second) // child joined
	h.press("user-b")
	sc := bufio.NewScanner(out)
	for sc.Scan() && sc.Text() != "PUBLISHING" {
	}
	time.Sleep(2 * time.Second)
	_ = cmd.Process.Kill() // abrupt network loss: no leave, no release, no renewals
	killed := time.Now()
	// Backend side: lease TTL (3 s here) expires without renewal → reaper ends it.
	time.Sleep(3 * time.Second)
	h.end("user-b", "LEASE_EXPIRED")
	time.Sleep(time.Second)
	return result{name: "E6.2 network drop (client killed, lease expiry)", leases: h.leases,
		expect: map[string]string{"user-b/LEASE_EXPIRED": "PARTIAL"},
		extra:  []string{fmt.Sprintf("client killed %s after grant; lease expired %s after kill", killed.Sub(h.leases[0].grant).Round(10*time.Millisecond), h.leases[0].end.Sub(killed).Round(10*time.Millisecond))}, extraOK: true}
}

func caseHostMute() result {
	h := newHarness("hostmute")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	a := h.join("user-a")
	defer a.b.Leave()
	h.press("user-a")
	a.publish("user-a")
	time.Sleep(2 * time.Second)
	h.end("user-a", "HOST_MUTED") // client does not release (keeps sending)
	time.Sleep(2 * time.Second)
	h.press("user-a") // muted user presses again → backend refuses (no grant): simulated by not granting
	h.mu.Lock()
	h.leases = h.leases[:len(h.leases)-1]
	delete(h.open, "user-a")
	h.mu.Unlock()
	h.setPublish("user-a", false)
	return result{name: "E6.3 Host mute during PTT (client keeps sending)", leases: h.leases,
		expect: map[string]string{"user-a/HOST_MUTED": "COMPLETE"}}
}

func caseGlobalMute() result {
	h := newHarness("globalmute")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	a, b := h.join("user-a"), h.join("user-b")
	defer a.b.Leave()
	defer b.b.Leave()
	h.press("user-a")
	h.press("user-b")
	go a.publish("user-a")
	b.publish("user-b")
	time.Sleep(2 * time.Second)
	h.end("user-a", "GLOBAL_MUTED")
	h.end("user-b", "GLOBAL_MUTED")
	time.Sleep(1500 * time.Millisecond)
	return result{name: "E6.4 global mute with two simultaneous speakers", leases: h.leases,
		expect: map[string]string{"user-a/GLOBAL_MUTED": "COMPLETE", "user-b/GLOBAL_MUTED": "COMPLETE"}}
}

func caseMeetingEnd() result {
	h := newHarness("meetingend")
	defer h.close()
	hb := h.host()
	defer hb.Leave()
	h.startRecorder()
	c := h.join("user-c")
	h.press("user-c")
	c.publish("user-c")
	time.Sleep(2 * time.Second)
	h.end("user-c", "MEETING_ENDED")
	for _, r := range []string{h.l, h.t} {
		_, _ = h.RS.DeleteRoom(h.ctx, &livekit.DeleteRoomRequest{Room: r})
	}
	time.Sleep(2 * time.Second) // recorder disconnected; writers closed
	return result{name: "E6.5 meeting ends during PTT", leases: h.leases,
		expect: map[string]string{"user-c/MEETING_ENDED": "COMPLETE"}}
}

func caseRecorderCrash() result {
	h := newHarness("reccrash")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	b := h.join("user-b")
	defer b.b.Leave()
	h.press("user-b")
	b.publish("user-b")
	time.Sleep(1500 * time.Millisecond)
	h.killRecorder() // SIGKILL mid-segment
	time.Sleep(1500 * time.Millisecond)
	h.startRecorder() // restart (new generation) while the press continues
	time.Sleep(1500 * time.Millisecond)
	b.unpublish()
	h.end("user-b", "RELEASED")
	time.Sleep(time.Second)
	return result{name: "E6.6 recorder crash and restart mid-PTT", leases: h.leases,
		expect: map[string]string{"user-b/RELEASED": "PARTIAL"}}
}

func caseDuplicates() result {
	h := newHarness("duplicates")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	a := h.join("user-a")
	defer a.b.Leave()
	h.press("user-a")
	h.setPublish("user-a", true) // duplicate grant (retried start)
	a.publish("user-a")
	time.Sleep(2 * time.Second)
	a.unpublish()
	h.end("user-a", "RELEASED")
	h.end("user-a", "RELEASED") // duplicate stop: no-op
	h.setPublish("user-a", false)
	time.Sleep(time.Second)
	idx := loadIndex(h.dir)
	tracks := map[string]bool{}
	for _, p := range idx {
		if p.id == "user-a" {
			tracks[p.track] = true
		}
	}
	return result{name: "E6.7 duplicate grant / duplicate stop", leases: h.leases,
		expect:  map[string]string{"user-a/RELEASED": "COMPLETE"},
		extra:   []string{fmt.Sprintf("leases recorded=%d (want 1); user-a tracks captured=%d (want 1)", len(h.leases), len(tracks))},
		extraOK: len(h.leases) == 1 && len(tracks) == 1}
}

func main() {
	flag.Parse()
	le, err := lkbot.LoadEnv(*envFile)
	must(err)
	switch *mode {
	case "recorder":
		runRecorder(le)
		return
	case "publisher":
		runPublisher(le)
		return
	}
	fmt.Printf("E6 recording failure cases against %s (%s)\n", le.WSURL, time.Now().Format(time.RFC3339))
	cases := []struct {
		key string
		fn  func() result
	}{{"reconnect", caseReconnect}, {"netdrop", caseNetworkDrop}, {"hostmute", caseHostMute}, {"globalmute", caseGlobalMute},
		{"meetingend", caseMeetingEnd}, {"reccrash", caseRecorderCrash}, {"duplicates", caseDuplicates},
		{"failhot", caseFailoverHot}, {"failwarm", caseFailoverWarm}}
	src := sourceHashes()
	failures := 0
	for _, c := range cases {
		if *only != "" && !strings.Contains(","+*only+",", ","+c.key+",") {
			continue
		}
		r := c.fn()
		dir := filepath.Join(*outDir, c.key)
		idx := loadIndex(dir)
		fmt.Printf("\n== %s\n", r.name)
		pass := true
		for _, l := range r.leases {
			v := segment(l, idx, src)
			want := r.expect[l.user+"/"+l.reason]
			ok := v.foreign == 0 && (want == "" || strings.Contains(want, v.status))
			pass = pass && ok
			fmt.Printf("  [%s] %s %s lease=%s → %s %s | own=%d foreign=%d unattributed=%d dup-removed=%d missing-seq=%d coverage=%.0f%% tail-excluded=%d recorder-gap=%s (expected %s)\n",
				map[bool]string{true: "PASS", false: "FAIL"}[ok], l.user, l.reason, l.end.Sub(l.grant).Round(10*time.Millisecond),
				v.status, v.detail, v.own, v.foreign, v.unattributed, v.duplicates, v.missingSeq, v.coverage*100, v.tailExcluded, v.recorderGap.Round(10*time.Millisecond), want)
		}
		for _, x := range r.extra {
			fmt.Printf("  [%s] %s\n", map[bool]string{true: "PASS", false: "FAIL"}[r.extraOK], x)
			pass = pass && r.extraOK
		}
		un := unauthorized(r.leases, idx)
		fmt.Printf("  [%s] packets outside every lease (+400 ms tail): %d\n", map[bool]string{true: "PASS", false: "FAIL"}[un == 0], un)
		pass = pass && un == 0
		okFiles, badFiles := readable(dir)
		fmt.Printf("  [%s] Ogg files readable: %d ok, %d unreadable %v\n", map[bool]string{true: "PASS", false: "FAIL"}[len(badFiles) == 0], len(okFiles), len(badFiles), badFiles)
		pass = pass && len(badFiles) == 0
		if !pass {
			failures++
		}
	}
	fmt.Printf("\n== Summary: %d case(s) failed\n", failures)
}

// unauthorized counts User packets the recorder received outside every lease
// of that User (grant … end + 400 ms in-flight tail). Must be 0: publishing is
// only possible inside a server grant.
func unauthorized(leases []*lease, idx []pkt) int {
	n := 0
	for _, p := range idx {
		if p.heartbeat || p.room != "talk" {
			continue
		}
		inside := false
		for _, l := range leases {
			if l.user == p.id && !p.at.Before(l.grant) && p.at.Before(l.end.Add(400*time.Millisecond)) {
				inside = true
				break
			}
		}
		if !inside {
			n++
		}
	}
	return n
}

// ---- standby recorder failover (Phase 6 decision) ----------------------------------

// caseFailoverHot: primary and standby both capture continuously; the primary
// is SIGKILLed mid-press. The segment is assembled from the union of both
// captures (de-duplicated by RTP sequence).
func caseFailoverHot() result {
	h := newHarness("failhot")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder() // gen1 = primary
	h.startRecorder() // gen2 = hot standby
	b := h.join("user-b")
	defer b.b.Leave()
	h.press("user-b")
	b.publish("user-b")
	time.Sleep(1500 * time.Millisecond)
	killed := time.Now()
	h.killGen(1)
	time.Sleep(2 * time.Second)
	b.unpublish()
	h.end("user-b", "RELEASED")
	time.Sleep(time.Second)
	h.killGen(2) // stop to collect CPU time
	time.Sleep(300 * time.Millisecond)
	return result{name: "E6.8 HOT standby: primary killed mid-press", leases: h.leases,
		expect:  map[string]string{"user-b/RELEASED": "COMPLETE"},
		extra:   []string{fmt.Sprintf("primary killed %s after grant; %s", killed.Sub(h.leases[0].grant).Round(10*time.Millisecond), h.cpuReport())},
		extraOK: true}
}

// caseFailoverWarm: only the primary captures; a supervisor watching
// heartbeats starts a replacement when none arrives for 500 ms.
func caseFailoverWarm() result {
	h := newHarness("failwarm")
	defer h.close()
	defer h.host().Leave()
	h.startRecorder()
	b := h.join("user-b")
	defer b.b.Leave()
	h.press("user-b")
	b.publish("user-b")
	time.Sleep(1500 * time.Millisecond)
	killed := time.Now()
	h.killGen(1)
	var detected, recovered time.Time
	for {
		time.Sleep(50 * time.Millisecond)
		if time.Since(h.lastHeartbeat(1)) > 500*time.Millisecond {
			detected = time.Now()
			break
		}
	}
	h.startRecorder() // returns once the replacement joined both rooms
	recovered = time.Now()
	time.Sleep(2 * time.Second)
	b.unpublish()
	h.end("user-b", "RELEASED")
	time.Sleep(time.Second)
	h.killGen(2)
	time.Sleep(300 * time.Millisecond)
	return result{name: "E6.9 WARM standby: supervisor restarts on missing heartbeat", leases: h.leases,
		expect: map[string]string{"user-b/RELEASED": "PARTIAL"},
		extra: []string{fmt.Sprintf("detection %s after kill; replacement joined %s after detection; %s",
			detected.Sub(killed).Round(10*time.Millisecond), recovered.Sub(detected).Round(10*time.Millisecond), h.cpuReport())},
		extraOK: true}
}

func (h *harness) cpuReport() string {
	h.cpuMu.Lock()
	defer h.cpuMu.Unlock()
	var parts []string
	for g := 1; g <= h.recGen; g++ {
		parts = append(parts, fmt.Sprintf("recorder gen%d CPU %s", g, h.cpu[g].Round(time.Millisecond)))
	}
	return strings.Join(parts, ", ")
}
