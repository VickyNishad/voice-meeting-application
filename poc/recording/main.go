// Command recording runs recording experiments E2/E3/E4/E5 (small scale) for
// the split-room design: a hidden recorder participant captures every audio
// track separately (Opus/Ogg), PTT segments are cut and mixed as "Host + that
// User" with ffmpeg, and the results are verified numerically with Goertzel
// tone detection (each participant publishes a distinct tone):
//
//   - isolation: other Users' tones must be absent from each PTT file;
//   - Host presence: the Host tone must be present throughout;
//   - boundary accuracy / clipping: press/release (client) vs. first/last packet
//     at the recorder;
//   - simultaneous PTT: overlapping speakers each get their own clean file;
//   - complete recording: all tones present in a full mix.
//
// Modes: "republish" (each PTT publishes a new track; release unpublishes) and
// "mute" (one track per User; press/release toggles mute) — mute mode measures
// boundary latency only.
//
// PoC code, not production code. Requires Docker (ffmpeg image) and LiveKit.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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

// Frequencies are chosen to avoid harmonics of 440 Hz and of each other, so
// codec harmonics of one participant cannot be mistaken for another.
var tones = map[string]float64{"host": 440, "user-a": 1170, "user-b": 1630, "user-c": 2370}

type ptt struct {
	user       string
	start, end time.Duration // offsets from schedule start
}

// Overlap: A and B speak simultaneously between 4 s and 6 s.
var schedule = []ptt{
	{"user-a", 2 * time.Second, 6 * time.Second},
	{"user-b", 4 * time.Second, 8 * time.Second},
	{"user-c", 9 * time.Second, 11 * time.Second},
	{"user-a", 13 * time.Second, 15 * time.Second},
}

// capture is one recorded track.
type capture struct {
	Identity  string      `json:"identity"`
	File      string      `json:"file"`
	First     time.Time   `json:"first"`
	Last      time.Time   `json:"last"`
	Packets   int         `json:"packets"`
	Bursts    [][2]string `json:"bursts"` // mute mode: [start,end] RFC3339Nano of packet bursts
	burstsRaw [][2]time.Time
}

type recorder struct {
	dir  string
	mu   sync.Mutex
	caps []*capture
	wg   sync.WaitGroup
	seq  map[string]int
}

func (r *recorder) onTrack(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant) {
	r.mu.Lock()
	r.seq[rp.Identity()]++
	name := fmt.Sprintf("%s-%d.ogg", rp.Identity(), r.seq[rp.Identity()])
	c := &capture{Identity: rp.Identity(), File: name}
	r.caps = append(r.caps, c)
	r.mu.Unlock()

	w, err := oggwriter.New(filepath.Join(r.dir, name), 48000, 2)
	if err != nil {
		fmt.Fprintln(os.Stderr, "oggwriter:", err)
		return
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer w.Close()
		for {
			pkt, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			now := time.Now()
			r.mu.Lock()
			if c.Packets == 0 {
				c.First = now
				c.burstsRaw = append(c.burstsRaw, [2]time.Time{now, now})
			} else if now.Sub(c.Last) > 200*time.Millisecond {
				c.burstsRaw = append(c.burstsRaw, [2]time.Time{now, now})
			}
			c.Last = now
			c.burstsRaw[len(c.burstsRaw)-1][1] = now
			c.Packets++
			r.mu.Unlock()
			_ = w.WriteRTP(pkt)
		}
	}()
}

func main() {
	envFile := flag.String("env-file", "../.env", ".env path")
	outRoot := flag.String("out", "out", "output directory")
	mode := flag.String("mode", "republish", "republish | mute")
	pad := flag.Duration("pad", 300*time.Millisecond, "padding added around each PTT segment")
	flag.Parse()

	e, err := lkbot.LoadEnv(*envFile)
	must(err)
	ctx := context.Background()
	dir, err := filepath.Abs(filepath.Join(*outRoot, fmt.Sprintf("rec-%s-%d", *mode, time.Now().Unix())))
	must(err)
	must(os.MkdirAll(dir, 0o755))
	fmt.Println("output:", dir)

	stamp := time.Now().UnixNano()
	L, T := fmt.Sprintf("rec-l-%d", stamp), fmt.Sprintf("rec-t-%d", stamp)
	for _, room := range []string{L, T} {
		_, err := e.RS.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: room, EmptyTimeout: 60})
		must(err)
		defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room}) //nolint:errcheck
	}

	rec := &recorder{dir: dir, seq: map[string]int{}}
	recGrant := auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true), Hidden: true, Recorder: true}
	recL, err := e.Join(L, "recorder", recGrant, lkbot.Opts{AutoSubscribe: true, OnTrack: rec.onTrack})
	must(err)
	recT, err := e.Join(T, "recorder", recGrant, lkbot.Opts{AutoSubscribe: true, OnTrack: rec.onTrack})
	must(err)

	host, err := e.Join(L, "host", auth.VideoGrant{CanPublish: lkbot.T(true), CanSubscribe: lkbot.T(false),
		CanPublishSources: []string{"microphone"}}, lkbot.Opts{})
	must(err)
	_, err = host.Publish("testdata/host_440_long.ogg")
	must(err)

	talk := auth.VideoGrant{CanPublish: lkbot.T(true), CanSubscribe: lkbot.T(false), CanPublishSources: []string{"microphone"}}
	users := map[string]*lkbot.Bot{}
	for _, id := range []string{"user-a", "user-b", "user-c"} {
		b, err := e.Join(T, id, talk, lkbot.Opts{})
		must(err)
		users[id] = b
	}
	files := map[string]string{"user-a": "testdata/tone_1170.ogg", "user-b": "testdata/tone_1630.ogg", "user-c": "testdata/tone_2370.ogg"}

	// Mute mode: publish once, muted.
	pubs := map[string]*lksdk.LocalTrackPublication{}
	if *mode == "mute" {
		for id, b := range users {
			p, err := b.Publish(files[id])
			must(err)
			p.SetMuted(true)
			pubs[id] = p
		}
	}
	time.Sleep(2 * time.Second) // let the recorder settle on the Host track

	type truth struct {
		user           string
		press, release time.Time
	}
	var mu sync.Mutex
	var truths []truth
	t0 := time.Now()
	var wg sync.WaitGroup
	for _, p := range schedule {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Until(t0.Add(p.start)))
			b := users[p.user]
			press := time.Now()
			var sid string
			if *mode == "mute" {
				pubs[p.user].SetMuted(false)
			} else {
				pub, err := b.Publish(files[p.user])
				if err != nil {
					fmt.Fprintln(os.Stderr, "publish:", err)
					return
				}
				sid = pub.SID()
			}
			time.Sleep(time.Until(t0.Add(p.end)))
			release := time.Now()
			if *mode == "mute" {
				pubs[p.user].SetMuted(true)
			} else {
				_ = b.Room.LocalParticipant.UnpublishTrack(sid)
			}
			mu.Lock()
			truths = append(truths, truth{p.user, press, release})
			mu.Unlock()
		}()
	}
	wg.Wait()
	time.Sleep(1500 * time.Millisecond)
	for _, b := range users {
		b.Leave()
	}
	host.Leave()
	time.Sleep(500 * time.Millisecond)
	recL.Leave()
	recT.Leave()
	rec.wg.Wait()
	sort.Slice(truths, func(i, j int) bool { return truths[i].press.Before(truths[j].press) })

	rec.mu.Lock()
	var hostCap *capture
	byUser := map[string][]*capture{}
	for _, c := range rec.caps {
		for _, b := range c.burstsRaw {
			c.Bursts = append(c.Bursts, [2]string{b[0].Format(time.RFC3339Nano), b[1].Format(time.RFC3339Nano)})
		}
		if c.Identity == "host" {
			hostCap = c
		} else if c.Packets > 0 {
			byUser[c.Identity] = append(byUser[c.Identity], c)
		}
	}
	meta, _ := json.MarshalIndent(rec.caps, "", "  ")
	rec.mu.Unlock()
	must(os.WriteFile(filepath.Join(dir, "captures.json"), meta, 0o644))
	if hostCap == nil {
		must(errors.New("recorder did not capture the Host track"))
	}

	fmt.Printf("\n== %s mode: boundary accuracy (client press/release vs. recorder first/last packet)\n", *mode)
	type seg struct {
		user       string
		cap        *capture
		start, end time.Time
		press, rel time.Time
	}
	var segs []seg
	used := map[string]int{}
	for _, tr := range truths {
		caps := byUser[tr.user]
		var s seg
		if *mode == "mute" {
			c := caps[0]
			i := used[tr.user]
			if i >= len(c.burstsRaw) {
				fmt.Printf("  %-7s press=%s  NO PACKETS RECORDED\n", tr.user, tr.press.Format("15:04:05.000"))
				continue
			}
			s = seg{tr.user, c, c.burstsRaw[i][0], c.burstsRaw[i][1], tr.press, tr.release}
		} else {
			i := used[tr.user]
			if i >= len(caps) {
				fmt.Printf("  %-7s press=%s  NO TRACK RECORDED\n", tr.user, tr.press.Format("15:04:05.000"))
				continue
			}
			c := caps[i]
			s = seg{tr.user, c, c.First, c.Last, tr.press, tr.release}
		}
		used[tr.user]++
		segs = append(segs, s)
		fmt.Printf("  %-7s start_delay=%5dms  end_delay=%5dms  captured=%5dms of %5dms pressed\n",
			s.user, s.start.Sub(s.press).Milliseconds(), s.end.Sub(s.rel).Milliseconds(),
			s.end.Sub(s.start).Milliseconds(), s.rel.Sub(s.press).Milliseconds())
	}
	if *mode == "mute" {
		for _, c := range rec.caps {
			if c.Identity != "host" {
				fmt.Printf("  %-7s bursts=%d packets=%d (mute mode: packets while muted would show as extra bursts)\n",
					c.Identity, len(c.burstsRaw), c.Packets)
			}
		}
		return
	}

	// ---- assemble and analyse PTT files (republish mode) ----
	must(ff(dir, "-i", "/w/"+hostCap.File, "-ac", "1", "-ar", "48000", "-af", "asetpts=PTS-STARTPTS", "/w/host.wav"))
	fmt.Printf("\n== PTT files: Host + that User only (pad %s)\n", *pad)
	allPass := true
	var actives []time.Duration
	var completeInputs []string
	var completeFilters []string
	for i, s := range segs {
		uw := fmt.Sprintf("u%d.wav", i)
		must(ff(dir, "-i", "/w/"+s.cap.File, "-ac", "1", "-ar", "48000", "-af", "asetpts=PTS-STARTPTS", "/w/"+uw))
		// Content = active span of the capture; the silent tail after release is excluded.
		_, activeEnd, nfr := activeSpan(filepath.Join(dir, uw), s.user)
		active := time.Duration(activeEnd) * 20 * time.Millisecond
		tail := time.Duration(nfr-activeEnd) * 20 * time.Millisecond
		actives = append(actives, active)
		fmt.Printf("  segment %d %-7s content=%5dms  silent_tail=%4dms (excluded)\n", i+1, s.user, active.Milliseconds(), tail.Milliseconds())
		off := s.start.Sub(hostCap.First) - *pad
		dur := active + 2**pad
		out := fmt.Sprintf("ptt-%d-%s.wav", i+1, s.user)
		filter := fmt.Sprintf("[0:a]atrim=start=%.3f:duration=%.3f,asetpts=PTS-STARTPTS[h];[1:a]adelay=%d:all=1[u];[h][u]amix=inputs=2:normalize=0:duration=first[m]",
			off.Seconds(), dur.Seconds(), pad.Milliseconds())
		must(ff(dir, "-i", "/w/host.wav", "-i", "/w/"+uw, "-filter_complex", filter, "-map", "[m]", "-ac", "1", "-c:a", "pcm_s16le", "/w/"+out))
		// Control: Host-only cut of the same window (no User input) = leakage floor.
		ctl := fmt.Sprintf("ctl-%d.wav", i+1)
		must(ff(dir, "-i", "/w/host.wav", "-af", fmt.Sprintf("atrim=start=%.3f:duration=%.3f,asetpts=PTS-STARTPTS", off.Seconds(), dur.Seconds()),
			"-ac", "1", "-c:a", "pcm_s16le", "/w/"+ctl))
		res := analyse(filepath.Join(dir, out), filepath.Join(dir, ctl), s.user, *pad, active)
		fmt.Printf("  %-22s own=%5.1f%%  host=%5.1f%%  other-users=%6.1f dB vs control %6.1f dB (worst: %s)  onset_err=%4dms  %s\n",
			out, res.ownCoverage*100, res.hostCoverage*100, res.leakDB, res.controlDB, res.worstOther, res.onsetErrMs, passFail(res.pass))
		allPass = allPass && res.pass

		completeInputs = append(completeInputs, "-i", "/w/"+uw)
		completeFilters = append(completeFilters, fmt.Sprintf("[%d:a]adelay=%d:all=1[c%d]", len(completeInputs)/2, s.start.Sub(hostCap.First).Milliseconds(), i))
	}

	// Isolation and fidelity of each per-track capture, against its own source
	// file decoded and analysed identically (codec-artifact baseline).
	fmt.Println("\n== Per-track captures vs. source (isolation by construction + fidelity)")
	srcSets := map[string]map[string]bool{}
	allSources := map[string]string{"host": "testdata/host_440_long.ogg"}
	for id, f := range files {
		allSources[id] = f
	}
	for id, f := range allSources {
		b, err := os.ReadFile(f)
		must(err)
		must(os.WriteFile(filepath.Join(dir, "srcfull-"+filepath.Base(f)), b, 0o644))
		set := map[string]bool{}
		for _, h := range packetHashes(dir, "srcfull-"+filepath.Base(f)) {
			set[h] = true
		}
		srcSets[id] = set
	}
	for a, sa := range srcSets { // sanity: sources must not share packets
		for b, sb := range srcSets {
			if a < b {
				shared := 0
				for h := range sa {
					if sb[h] {
						shared++
					}
				}
				if shared > 0 {
					fmt.Printf("  note: sources %s and %s share %d identical packets (excluded from attribution)\n", a, b, shared)
				}
			}
		}
	}
	for i, s := range segs {
		src := fmt.Sprintf("src-%d.wav", i)
		srcFile := filepath.Base(files[s.user])
		b, err := os.ReadFile(files[s.user])
		must(err)
		must(os.WriteFile(filepath.Join(dir, srcFile), b, 0o644))
		must(ff(dir, "-i", "/w/"+srcFile, "-t", fmt.Sprintf("%.3f", actives[i].Seconds()),
			"-ac", "1", "-ar", "48000", "-c:a", "pcm_s16le", "/w/"+src))
		ua := fmt.Sprintf("u%d-active.wav", i)
		must(ff(dir, "-i", fmt.Sprintf("/w/u%d.wav", i), "-t", fmt.Sprintf("%.3f", actives[i].Seconds()), "-c:a", "pcm_s16le", "/w/"+ua))
		cc, cdb, cw := rawMetrics(filepath.Join(dir, ua), s.user)
		sc, sdb, _ := rawMetrics(filepath.Join(dir, src), s.user)

		// Exact isolation: the SFU forwards Opus packets unmodified, so every
		// captured packet must hash to a packet of this participant's own source
		// and none to another participant's source.
		capHashes := packetHashes(dir, s.cap.File)
		own, other, neither := 0, 0, 0
		for _, h := range capHashes {
			switch {
			case srcSets[s.user][h]:
				own++
			case inOtherSource(srcSets, s.user, h):
				other++
			default:
				neither++ // e.g. silence frames sent after release
			}
		}
		ok := other == 0 && own > 0 && math.Abs(cc-sc) < 0.03
		fmt.Printf("  capture %d %-7s packets: own-source=%d other-participant=%d unmatched=%d | coverage=%5.1f%% (source %5.1f%%) | spectral p90 other-tone %6.1f dB (source %6.1f dB, %s; informational)  %s\n",
			i+1, s.user, own, other, neither, cc*100, sc*100, cdb, sdb, cw, passFail(ok))
		allPass = allPass && ok
	}

	// Complete recording: Host + every User at its real offset.
	var labels strings.Builder
	labels.WriteString("[0:a]")
	for i := range segs {
		fmt.Fprintf(&labels, "[c%d]", i)
	}
	filter := strings.Join(completeFilters, ";") + ";" + labels.String() +
		fmt.Sprintf("amix=inputs=%d:normalize=0:duration=first[m]", len(segs)+1)
	args := append([]string{"-i", "/w/host.wav"}, completeInputs...)
	args = append(args, "-filter_complex", filter, "-map", "[m]", "-ac", "1", "-c:a", "pcm_s16le", "/w/complete.wav")
	must(ff(dir, args...))
	fmt.Println("\n== Complete recording (all tones expected in their windows)")
	for _, s := range segs {
		from := s.start.Sub(hostCap.First)
		to := from + actives[idx(segs, s)]
		p := toneCoverage(filepath.Join(dir, "complete.wav"), tones[s.user], from, to)
		fmt.Printf("  %-7s %5.1f%% of its window present  %s\n", s.user, p*100, passFail(p > 0.9))
		allPass = allPass && p > 0.9
	}
	fmt.Printf("\nRESULT: %s\n", passFail(allPass))
}

// ---- ffmpeg -------------------------------------------------------------------

func ff(dir string, args ...string) error {
	vol := filepath.ToSlash(dir) + ":/w"
	full := append([]string{"run", "--rm", "-v", vol, ffmpegImage, "-hide_banner", "-loglevel", "error", "-y"}, args...)
	out, err := exec.Command("docker", full...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg %v: %w: %s", args, err, out)
	}
	return nil
}

// packetHashes returns the MD5 of every Opus packet payload in an Ogg file.
func packetHashes(dir, file string) []string {
	vol := filepath.ToSlash(dir) + ":/w"
	out, err := exec.Command("docker", "run", "--rm", "-v", vol, "--entrypoint", "ffprobe", ffmpegImage,
		"-v", "error", "-select_streams", "a", "-show_data_hash", "MD5", "-show_entries", "packet=data_hash",
		"-of", "csv=p=0", "/w/"+file).Output()
	must(err)
	var hs []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimSpace(strings.TrimSuffix(l, ",")); l != "" {
			hs = append(hs, l)
		}
	}
	return hs
}

func inOtherSource(sets map[string]map[string]bool, self, h string) bool {
	for id, s := range sets {
		if id != self && s[h] {
			return true
		}
	}
	return false
}

// ---- analysis -----------------------------------------------------------------

type analysis struct {
	ownCoverage, hostCoverage float64
	leakDB, controlDB         float64 // other Users' tone power relative to own tone, file vs. Host-only control
	worstOther                string
	onsetErrMs                int64
	pass                      bool
}

const (
	frame     = 960  // 20 ms at 48 kHz: coverage and onset
	longFrame = 4800 // 100 ms at 48 kHz (10 Hz bins): leakage
)

// analyse checks a PTT file. Leakage is the strongest other-User tone
// (100 ms frames) relative to the User's own median tone power, compared with
// the same metric on a Host-only control cut: a real leak must exceed the
// control floor. Coverage thresholds are relative to the median (-10 dB).
func analyse(path, ctlPath, user string, pad, dur time.Duration) analysis {
	pcm := readWAV(path)
	nf := len(pcm) / frame
	own := seriesN(pcm, tones[user], nf, frame)
	host := seriesN(pcm, tones["host"], nf, frame)
	a := analysis{worstOther: "-"}

	from, to := int(pad/(20*time.Millisecond)), int((pad+dur)/(20*time.Millisecond))
	to = min(to, nf)
	ownRef := median(own[from:to])
	present := 0
	for i := from; i < to; i++ {
		if own[i] > ownRef*0.1 {
			present++
		}
	}
	if to > from {
		a.ownCoverage = float64(present) / float64(to-from)
	}
	hostRef := median(host)
	hp := 0
	for _, h := range host {
		if h > hostRef*0.1 {
			hp++
		}
	}
	if nf > 0 {
		a.hostCoverage = float64(hp) / float64(nf)
	}
	for i := 0; i < nf; i++ {
		if own[i] > ownRef*0.1 {
			a.onsetErrMs = int64(i*20) - pad.Milliseconds()
			break
		}
	}

	// Leakage on 100 ms frames, normalised to the own tone measured the same way.
	nl := len(pcm) / longFrame
	ownLong := seriesN(pcm, tones[user], nl, longFrame)
	lf, lt := int(pad/(100*time.Millisecond))+1, int((pad+dur)/(100*time.Millisecond))-1
	ref := median(ownLong[max(lf, 0):max(min(lt, nl), lf+1)])
	ctl := readWAV(ctlPath)
	ncl := len(ctl) / longFrame
	a.leakDB, a.controlDB = math.Inf(-1), math.Inf(-1)
	for id, f := range tones {
		if id == user || id == "host" {
			continue
		}
		p := maxOf(seriesN(pcm, f, nl, longFrame))
		c := maxOf(seriesN(ctl, f, ncl, longFrame))
		if ref <= 0 {
			continue
		}
		if db := 10 * math.Log10(math.Max(p, 1e-30)/ref); db > a.leakDB {
			a.leakDB, a.worstOther = db, id
		}
		if db := 10 * math.Log10(math.Max(c, 1e-30)/ref); db > a.controlDB {
			a.controlDB = db
		}
	}
	// Isolation is judged on the raw per-track captures (see rawMetrics); here
	// the mixed file must contain the Host throughout and the User from the
	// expected onset.
	a.pass = a.hostCoverage > 0.95 && a.ownCoverage > 0.8 && a.onsetErrMs >= -20 && a.onsetErrMs <= 40
	return a
}

// activeSpan returns the first and last 20 ms frame (exclusive end) in which a
// participant's tone is present (-20 dB of peak). Frames after the end are a
// silent tail (packets sent after release/unpublish).
func activeSpan(path, user string) (int, int, int) {
	pcm := readWAV(path)
	nf := len(pcm) / frame
	own := seriesN(pcm, tones[user], nf, frame)
	m := maxOf(own)
	first, last := -1, -1
	for i, p := range own {
		if p > m*0.01 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	return first, last + 1, nf
}

// rawMetrics measures one mono WAV that should contain a single participant's
// tone: own-tone coverage (20 ms frames, -10 dB of median, edges excluded) and
// the strongest other-participant tone relative to own (100 ms frames).
func rawMetrics(path, user string) (coverage, otherDB float64, worst string) {
	pcm := readWAV(path)
	nf := len(pcm) / frame
	own := seriesN(pcm, tones[user], nf, frame)
	if nf < 6 {
		return 0, math.Inf(1), "-"
	}
	body := own[2 : nf-2]
	ref := median(body)
	n := 0
	for _, p := range body {
		if p > ref*0.1 {
			n++
		}
	}
	coverage = float64(n) / float64(len(body))
	nl := len(pcm) / longFrame
	ownLong := seriesN(pcm, tones[user], nl, longFrame)
	lref := median(ownLong[1:max(nl-1, 2)])
	// Sustained presence (90th percentile over interior 100 ms frames) — real
	// leakage of another participant's audio persists while they speak; a
	// single onset/offset transient does not.
	otherDB, worst = math.Inf(-1), "-"
	for id, f := range tones {
		if id == user {
			continue
		}
		s := seriesN(pcm, f, nl, longFrame)
		if nl > 2 {
			s = s[1 : nl-1]
		}
		p := percentile(s, 90)
		if db := 10 * math.Log10(math.Max(p, 1e-30)/lref); db > otherDB {
			otherDB, worst = db, id
		}
	}
	return coverage, otherDB, worst
}

func percentile(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	i := int(math.Ceil(p/100*float64(len(c)))) - 1
	return c[max(min(i, len(c)-1), 0)]
}

func seriesN(pcm []float64, f float64, n, size int) []float64 {
	out := make([]float64, n)
	k := 2 * math.Cos(2*math.Pi*f/48000)
	for i := 0; i < n; i++ {
		var s1, s2 float64
		for _, x := range pcm[i*size : (i+1)*size] {
			s0 := x + k*s1 - s2
			s2, s1 = s1, s0
		}
		out[i] = s1*s1 + s2*s2 - k*s1*s2
	}
	return out
}

func toneCoverage(path string, f float64, from, to time.Duration) float64 {
	pcm := readWAV(path)
	nf := len(pcm) / frame
	s := series(pcm, f, nf)
	m := maxOf(s)
	a, b := int(from/(20*time.Millisecond)), int(to/(20*time.Millisecond))
	n, p := 0, 0
	for i := a; i < b && i < nf; i++ {
		n++
		if s[i] > m*0.01 {
			p++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(p) / float64(n)
}

// series returns Goertzel power of frequency f per 20 ms frame.
func series(pcm []float64, f float64, nf int) []float64 {
	out := make([]float64, nf)
	k := 2 * math.Cos(2*math.Pi*f/48000)
	for i := 0; i < nf; i++ {
		var s1, s2 float64
		for _, x := range pcm[i*frame : (i+1)*frame] {
			s0 := x + k*s1 - s2
			s2, s1 = s1, s0
		}
		out[i] = s1*s1 + s2*s2 - k*s1*s2
	}
	return out
}

func readWAV(path string) []float64 {
	b, err := os.ReadFile(path)
	must(err)
	i := 12
	for i+8 <= len(b) {
		id, size := string(b[i:i+4]), int(binary.LittleEndian.Uint32(b[i+4:i+8]))
		if id == "data" {
			d := b[i+8 : min(i+8+size, len(b))]
			out := make([]float64, len(d)/2)
			for j := range out {
				out[j] = float64(int16(binary.LittleEndian.Uint16(d[2*j:]))) / 32768
			}
			return out
		}
		i += 8 + size + size%2
	}
	must(fmt.Errorf("%s: no data chunk", path))
	return nil
}

func maxOf(xs []float64) float64 {
	m := 0.0
	for _, x := range xs {
		m = math.Max(m, x)
	}
	return m
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	return c[len(c)/2]
}

func passFail(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func idx[T comparable](xs []T, x T) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}
