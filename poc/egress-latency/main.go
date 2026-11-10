// Command egress-latency is recording experiment E1: LiveKit Egress start/stop
// latency and how much audio is lost at the start and end of an Egress job.
//
// The Host publishes white noise (every Opus packet is unique). A reference
// subscriber records the arrival time of every packet by payload MD5. Both
// Egress types transcode, so 50 ms windows near the start and end of each output
// file are located in the decoded source by cross-correlation and mapped to
// arrival time (resolution: one 20 ms packet). API/status latency and the
// output duration deficit are also reported.
package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"flag"
	"fmt"
	"math"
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

	"voicemeetingplatform/poc/internal/lkbot"
)

const ffmpegImage = "linuxserver/ffmpeg:latest"

var segLen = flag.Int("seg", 2400, "match window in samples (50 ms)")
var analyze = flag.String("analyze", "", "analyse one output file (name in -out) and exit")
var radius = flag.Int("radius", 4*48000, "search radius in samples around the expected start position")

type ref struct {
	mu sync.Mutex
	at map[string]time.Time
}

func (r *ref) onTrack(tr *webrtc.TrackRemote, _ *lksdk.RemoteParticipant) {
	go func() {
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			now := time.Now()
			s := md5.Sum(p.Payload)
			h := hex.EncodeToString(s[:])
			r.mu.Lock()
			if _, ok := r.at[h]; !ok {
				r.at[h] = now
			}
			r.mu.Unlock()
		}
	}()
}

type dist []float64

func (d dist) String() string {
	if len(d) == 0 {
		return "n=0"
	}
	s := append(dist(nil), d...)
	sort.Float64s(s)
	q := func(p float64) float64 { return s[int(p*float64(len(s)-1)+0.5)] }
	return fmt.Sprintf("n=%d min=%.0f p50=%.0f p95=%.0f max=%.0f ms", len(s), s[0], q(0.5), q(0.95), s[len(s)-1])
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

type env struct {
	*lkbot.Env
	eg        *lksdk.EgressClient
	outDir    string // host path of the Egress /out volume
	noise     string
	src       []float32 // decoded source noise
	srcHashes []string  // source packet index → payload MD5
}

func (e *env) waitStatus(ctx context.Context, id string, want ...livekit.EgressStatus) (*livekit.EgressInfo, time.Time, error) {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		res, err := e.eg.ListEgress(ctx, &livekit.ListEgressRequest{EgressId: id})
		if err == nil && len(res.Items) == 1 {
			info := res.Items[0]
			for _, w := range want {
				if info.Status == w {
					return info, time.Now(), nil
				}
			}
			if info.Status == livekit.EgressStatus_EGRESS_FAILED || info.Status == livekit.EgressStatus_EGRESS_ABORTED {
				return info, time.Now(), fmt.Errorf("egress %s: %s %s", id, info.Status, info.Error)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, time.Now(), fmt.Errorf("egress %s: timeout waiting for %v", id, want)
}

type trial struct {
	kind                          string
	startAPI, toActive            time.Duration
	stopAPI, toComplete           time.Duration
	startLoss, endLoss            time.Duration // Track: exact; Composite: n/a
	durationDeficit               time.Duration
	filePackets, matched, foreign int
	corrStart, corrEnd            float64 // normalised correlation of the match (1 = identical)
	name                          string
	r, s                          time.Time
	at                            map[string]time.Time
	err                           error
}

// decodePCM decodes a file to mono 48 kHz float samples.
func decodePCM(dir, file string) []float32 {
	out, err := exec.Command("docker", "run", "--rm", "-v", filepath.ToSlash(dir)+":/w", ffmpegImage,
		"-hide_banner", "-loglevel", "error", "-i", "/w/"+file, "-ac", "1", "-ar", "48000", "-f", "s16le", "pipe:1").Output()
	if err != nil {
		return nil
	}
	pcm := make([]float32, len(out)/2)
	for i := range pcm {
		pcm[i] = float32(int16(uint16(out[2*i])|uint16(out[2*i+1])<<8)) / 32768
	}
	return pcm
}

func firstSound(pcm []float32) int {
	for i, v := range pcm {
		if v > 0.02 || v < -0.02 {
			return i
		}
	}
	return -1
}

// locate finds where seg occurs in src within [center−radius, center+radius]
// (decimated dot product at every offset, then exact refinement).
func locate(seg, src []float32, center, radius int) (int, float64) {
	norm := func(a []float32) float64 {
		var s float64
		for _, v := range a {
			s += float64(v) * float64(v)
		}
		return s
	}
	ns := norm(seg)
	score := func(off, step int) float64 {
		if off < 0 || off+len(seg) > len(src) {
			return -1
		}
		var dot, nn float64
		for i := 0; i < len(seg); i += step {
			a, b := float64(seg[i]), float64(src[off+i])
			dot += a * b
			nn += b * b
		}
		if nn == 0 {
			return 0
		}
		return dot / (math.Sqrt(ns/float64(step)) * math.Sqrt(nn))
	}
	best, bestS := 0, -2.0
	// Every offset is tried (white noise is uncorrelated between adjacent
	// samples, so a coarse offset grid misses the match); the dot product is
	// decimated 4:1 for speed, then the best offset is scored exactly.
	for off := center - radius; off <= center+radius; off++ {
		if sc := score(off, 4); sc > bestS {
			best, bestS = off, sc
		}
	}
	for off := best - 8; off <= best+8; off++ {
		if sc := score(off, 1); sc > bestS || off == best-8 {
			if sc > bestS {
				best, bestS = off, sc
			}
		}
	}
	return best, score(best, 1)
}

func (e *env) run(ctx context.Context, kind string, i int, hold time.Duration) trial {
	t := trial{kind: kind}
	room := fmt.Sprintf("e1-%s-%d-%d", strings.ToLower(kind[:1]), i, time.Now().UnixNano())
	if _, err := e.RS.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: room, EmptyTimeout: 120}); err != nil {
		t.err = err
		return t
	}
	defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room})
	rf := &ref{at: map[string]time.Time{}}
	refBot, err := e.Join(room, "ref", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true), Hidden: true},
		lkbot.Opts{AutoSubscribe: true, OnTrack: rf.onTrack})
	if err != nil {
		t.err = err
		return t
	}
	defer refBot.Leave()
	host, err := e.Join(room, "host", auth.VideoGrant{CanPublish: lkbot.T(true), CanSubscribe: lkbot.T(false)}, lkbot.Opts{})
	if err != nil {
		t.err = err
		return t
	}
	defer host.Leave()
	pub, err := host.Publish(e.noise)
	if err != nil {
		t.err = err
		return t
	}
	time.Sleep(3 * time.Second) // audio flowing before the request

	name := fmt.Sprintf("%s.ogg", room)
	r := time.Now()
	var id string
	if kind == "Track" {
		info, err := e.eg.StartTrackEgress(ctx, &livekit.TrackEgressRequest{RoomName: room, TrackId: pub.SID(),
			Output: &livekit.TrackEgressRequest_File{File: &livekit.DirectFileOutput{Filepath: "/out/e1/" + name}}})
		if err != nil {
			t.err = err
			return t
		}
		id = info.EgressId
	} else {
		info, err := e.eg.StartRoomCompositeEgress(ctx, &livekit.RoomCompositeEgressRequest{RoomName: room, AudioOnly: true,
			FileOutputs: []*livekit.EncodedFileOutput{{FileType: livekit.EncodedFileType_OGG, Filepath: "/out/e1/" + name}}})
		if err != nil {
			t.err = err
			return t
		}
		id = info.EgressId
	}
	t.startAPI = time.Since(r)
	if _, at, err := e.waitStatus(ctx, id, livekit.EgressStatus_EGRESS_ACTIVE); err != nil {
		t.err = err
		return t
	} else {
		t.toActive = at.Sub(r)
	}
	time.Sleep(hold)
	s := time.Now()
	if _, err := e.eg.StopEgress(ctx, &livekit.StopEgressRequest{EgressId: id}); err != nil {
		t.err = err
		return t
	}
	t.stopAPI = time.Since(s)
	if _, at, err := e.waitStatus(ctx, id, livekit.EgressStatus_EGRESS_COMPLETE); err != nil {
		t.err = err
		return t
	} else {
		t.toComplete = at.Sub(s)
	}

	rf.mu.Lock()
	t.name, t.r, t.s, t.at = name, r, s, rf.at
	rf.mu.Unlock()
	return t
}

// analyse runs after all trials (keeps decoding/correlation out of the timed
// part of each trial).
func (e *env) analyse(t *trial) {
	name, r, s := t.name, t.r, t.s
	rf := &ref{at: t.at}
	dur := probeDuration(e.outDir, name)
	t.durationDeficit = s.Sub(r) - dur
	// Egress transcodes, so locate the file's first/last audio in the source
	// noise by cross-correlation, then map source position → arrival time.
	rf.mu.Lock()
	arrival := func(sample int) (time.Time, bool) {
		idx := sample / 960
		if idx < 0 || idx >= len(e.srcHashes) {
			return time.Time{}, false
		}
		at, ok := rf.at[e.srcHashes[idx]]
		return at, ok
	}
	// Expected source position at the start request ≈ packet arriving at r.
	center := -1
	for i, h := range e.srcHashes {
		if at, ok := rf.at[h]; ok && !at.Before(r) {
			center = i * 960
			break
		}
	}
	rf.mu.Unlock()
	pcm := decodePCM(e.outDir, name)
	t.filePackets = len(pcm) / 960
	seg := *segLen
	first := firstSound(pcm)
	if center >= 0 && first >= 0 && len(pcm) > first+4800+2*seg {
		p := first + 4800 // skip 100 ms of decoder warm-up
		off, c1 := locate(pcm[p:p+seg], e.src, center, *radius)
		off -= 4800 // source sample of the first audible file sample
		lastStart := len(pcm) - seg - 2400
		approxEnd := off + (lastStart - first)
		off2, c2 := locate(pcm[lastStart:lastStart+seg], e.src, approxEnd, 2*48000)
		t.corrStart, t.corrEnd = c1, c2
		if os.Getenv("E1_DEBUG") != "" {
			fmt.Printf("    debug: center=%d off=%d first=%d refPackets=%d fileSamples=%d\n", center, off, first, len(rf.at), len(pcm))
		}
		// Resolution: one 20 ms packet.
		if at, ok := arrival(off); ok {
			t.startLoss = at.Sub(r)
		}
		if at, ok := arrival(off2 + seg + 2400); ok {
			t.endLoss = s.Sub(at)
		}
		t.matched = 1
	}
}

func probeDuration(dir, file string) time.Duration {
	out, err := exec.Command("docker", "run", "--rm", "-v", filepath.ToSlash(dir)+":/w", "--entrypoint", "ffprobe", ffmpegImage,
		"-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", "/w/"+file).Output()
	if err != nil {
		return 0
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return time.Duration(f * float64(time.Second))
}

func packetHashes(dir, file string) []string {
	out, err := exec.Command("docker", "run", "--rm", "-v", filepath.ToSlash(dir)+":/w", "--entrypoint", "ffprobe", ffmpegImage,
		"-v", "error", "-select_streams", "a", "-show_data_hash", "MD5", "-show_entries", "packet=data_hash",
		"-of", "csv=p=0", "/w/"+file).Output()
	if err != nil {
		return nil
	}
	var hs []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		l = strings.TrimSpace(strings.TrimSuffix(l, ","))
		l = strings.TrimPrefix(l, "MD5:")
		if l != "" {
			hs = append(hs, l)
		}
	}
	return hs
}

func main() {
	envFile := flag.String("env-file", "../.env", ".env path")
	trials := flag.Int("trials", 10, "Track Egress trials")
	ctrials := flag.Int("composite-trials", 5, "RoomComposite trials")
	hold := flag.Duration("hold", 6*time.Second, "recording length per trial")
	outDir := flag.String("out", "../data/egress/e1", "host path of the egress output dir")
	flag.Parse()
	le, err := lkbot.LoadEnv(*envFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	abs, _ := filepath.Abs(*outDir)
	_ = os.MkdirAll(abs, 0o777)
	e := &env{Env: le, eg: lksdk.NewEgressClient(le.HTTPURL, le.Key, le.Secret), outDir: abs, noise: "testdata/noise.ogg"}
	td, _ := filepath.Abs("testdata")
	e.src, e.srcHashes = decodePCM(td, "noise.ogg"), packetHashes(td, "noise.ogg")
	if len(e.src) == 0 || len(e.srcHashes) == 0 {
		fmt.Fprintln(os.Stderr, "cannot decode testdata/noise.ogg")
		os.Exit(1)
	}
	if *analyze != "" {
		// Scan a file: best correlation of 50 ms windows every 500 ms, searched
		// over the first 60 s of the source.
		pcm := decodePCM(abs, *analyze)
		for p := 4800; p+2400 < len(pcm); p += 24000 {
			off, c := locate(pcm[p:p+2400], e.src, 30*48000, 30*48000)
			fmt.Printf("  file %.2fs → source %.3fs corr %.2f\n", float64(p)/48000, float64(off)/48000, c)
		}
		return
	}
	ctx := context.Background()
	fmt.Printf("E1 Egress latency against %s (%s)\n", e.HTTPURL, time.Now().Format(time.RFC3339))
	for _, kind := range []string{"Track", "RoomComposite"} {
		n := *trials
		if kind == "RoomComposite" {
			n = *ctrials
		}
		var startAPI, toActive, stopAPI, toComplete, startLoss, endLoss, deficit dist
		fails, lowCorr := 0, 0
		var done []trial
		for i := 0; i < n; i++ {
			t := e.run(ctx, kind, i, *hold)
			if t.err != nil {
				fails++
				fmt.Printf("  %s trial %d: ERROR %v\n", kind, i, t.err)
				continue
			}
			done = append(done, t)
		}
		time.Sleep(5 * time.Second)
		for i := range done {
			t := &done[i]
			e.analyse(t)
			if t.matched > 0 && (t.corrStart < 0.6 || t.corrEnd < 0.6) {
				t.matched = 0 // not located reliably: excluded and counted
				lowCorr++
			}
			fmt.Printf("  %s trial %d: start→ACTIVE %.0f ms, stop→COMPLETE %.0f ms, startLoss %.0f ms, endLoss %.0f ms, deficit %.0f ms, corr %.2f/%.2f\n",
				kind, i, ms(t.toActive), ms(t.toComplete), ms(t.startLoss), ms(t.endLoss), ms(t.durationDeficit), t.corrStart, t.corrEnd)
			startAPI = append(startAPI, ms(t.startAPI))
			toActive = append(toActive, ms(t.toActive))
			stopAPI = append(stopAPI, ms(t.stopAPI))
			toComplete = append(toComplete, ms(t.toComplete))
			deficit = append(deficit, ms(t.durationDeficit))
			if t.matched > 0 {
				startLoss = append(startLoss, ms(t.startLoss))
				endLoss = append(endLoss, ms(t.endLoss))
			}
		}
		fmt.Printf("\n== %s Egress (%d trials, %d failed, %d not located [corr<0.6])\n", kind, n, fails, lowCorr)
		fmt.Printf("  start API call          %s\n", startAPI)
		fmt.Printf("  start request → ACTIVE  %s\n", toActive)
		fmt.Printf("  stop API call           %s\n", stopAPI)
		fmt.Printf("  stop request → COMPLETE %s\n", toComplete)
		fmt.Printf("  audio lost after start request   %s\n", startLoss)
		fmt.Printf("  audio lost before stop request   %s\n", endLoss)
		fmt.Printf("  duration deficit (stop−start − file duration) %s\n\n", deficit)
	}
}
