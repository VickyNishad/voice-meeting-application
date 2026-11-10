//go:build linux

// Command recorder-bench measures the per-track recorder (recording design #2/#5)
// under the 300-User capacity load: one hidden recorder participant joins the
// LISTEN and TALK rooms of a running capacity benchmark, subscribes to every
// audio track and writes each to its own Ogg file, while measuring packet
// delivery per track, CPU, memory and bytes written in the aligned window.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/livekit/protocol/auth"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"

	"voicemeetingplatform/poc/internal/lkbot"
)

type track struct {
	id      string
	pkts    atomic.Int64
	bytes   atomic.Int64
	gapsMax atomic.Int64 // largest inter-arrival gap (ms)
	lost    atomic.Int64 // sequence-number gaps
}

type rec struct {
	dir    string
	mu     sync.Mutex
	tracks map[string]*track
	errs   atomic.Int64
}

func (r *rec) onTrack(room string) func(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant) {
	return func(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant) {
		key := room + "/" + rp.Identity()
		t := &track{id: key}
		r.mu.Lock()
		r.tracks[key] = t
		r.mu.Unlock()
		w, err := oggwriter.New(filepath.Join(r.dir, strings.ReplaceAll(key, "/", "_")+".ogg"), 48000, 2)
		if err != nil {
			r.errs.Add(1)
			return
		}
		go func() {
			defer w.Close()
			var last time.Time
			var lastSeq uint16
			first := true
			for {
				p, _, err := tr.ReadRTP()
				if err != nil {
					return
				}
				now := time.Now()
				if !first {
					if g := now.Sub(last).Milliseconds(); g > t.gapsMax.Load() {
						t.gapsMax.Store(g)
					}
					if d := p.SequenceNumber - lastSeq; d > 1 && d < 1000 {
						t.lost.Add(int64(d - 1))
					}
				}
				first, last, lastSeq = false, now, p.SequenceNumber
				if err := w.WriteRTP(p); err != nil {
					r.errs.Add(1)
				}
				t.pkts.Add(1)
				t.bytes.Add(int64(len(p.Payload)))
			}
		}()
	}
}

func (r *rec) snapshot() map[string][2]int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string][2]int64, len(r.tracks))
	for k, t := range r.tracks {
		out[k] = [2]int64{t.pkts.Load(), t.bytes.Load()}
	}
	return out
}

func cpuSeconds() float64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
}

func rssMiB() float64 {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if strings.HasPrefix(s.Text(), "VmRSS:") {
			var kb float64
			fmt.Sscanf(strings.TrimSpace(strings.TrimPrefix(s.Text(), "VmRSS:")), "%f", &kb)
			return kb / 1024
		}
	}
	return 0
}

func dirBytes(dir string) int64 {
	var n int64
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n
}

func main() {
	envFile := flag.String("env-file", "/env/.env", ".env path")
	wsURL := flag.String("ws-url", "ws://livekit-bench:7880", "LiveKit WebSocket URL")
	httpURL := flag.String("http-url", "http://livekit-bench:7880", "LiveKit HTTP URL")
	listenRoom := flag.String("listen-room", "", "LISTEN room")
	talkRoom := flag.String("talk-room", "", "TALK room")
	windowStart := flag.Int64("window-start", 0, "unix time of the aligned window")
	window := flag.Duration("window", 30*time.Second, "window length")
	dir := flag.String("dir", "/rec", "output directory (container-local disk)")
	flag.Parse()

	e, err := lkbot.LoadEnv(*envFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	e.WSURL, e.HTTPURL = *wsURL, *httpURL
	_ = os.MkdirAll(*dir, 0o755)
	r := &rec{dir: *dir, tracks: map[string]*track{}}
	g := auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true), Hidden: true, Recorder: true}
	l, err := e.Join(*listenRoom, "recorder", g, lkbot.Opts{AutoSubscribe: true, OnTrack: r.onTrack("listen")})
	if err != nil {
		fmt.Fprintln(os.Stderr, "join listen:", err)
		os.Exit(1)
	}
	defer l.Leave()
	t, err := e.Join(*talkRoom, "recorder", g, lkbot.Opts{AutoSubscribe: true, OnTrack: r.onTrack("talk")})
	if err != nil {
		fmt.Fprintln(os.Stderr, "join talk:", err)
		os.Exit(1)
	}
	defer t.Leave()
	fmt.Println("recorder joined both rooms")

	if d := time.Until(time.Unix(*windowStart, 0)); d > 0 {
		time.Sleep(d)
	} else {
		fmt.Println("WARNING: window-start already passed")
	}
	s0, c0, b0, t0 := r.snapshot(), cpuSeconds(), dirBytes(*dir), time.Now()
	var rssMax float64
	for end := t0.Add(*window); time.Now().Before(end); time.Sleep(time.Second) {
		if m := rssMiB(); m > rssMax {
			rssMax = m
		}
	}
	s1, c1, b1, el := r.snapshot(), cpuSeconds(), dirBytes(*dir), time.Since(t0).Seconds()

	var rates []float64
	var host float64
	var users int
	var lost, gap int64
	var payload int64
	for k, v := range s1 {
		d := float64(v[0]-s0[k][0]) / el
		payload += v[1] - s0[k][1]
		if strings.HasPrefix(k, "listen/") {
			host = d
			continue
		}
		users++
		rates = append(rates, d)
	}
	r.mu.Lock()
	for _, tr := range r.tracks {
		lost += tr.lost.Load()
		if g := tr.gapsMax.Load(); g > gap {
			gap = g
		}
	}
	r.mu.Unlock()
	sort.Float64s(rates)
	q := func(p float64) float64 {
		if len(rates) == 0 {
			return 0
		}
		return rates[int(p*float64(len(rates)-1)+0.5)]
	}
	fmt.Printf("rec_window_s          %.1f\n", el)
	fmt.Printf("rec_tracks            host=%v user_tracks=%d\n", host > 0, users)
	fmt.Printf("rec_host_pkt_per_s    %.1f (expected 50)\n", host)
	fmt.Printf("rec_user_pkt_per_s    min=%.1f p50=%.1f max=%.1f (expected 50 each)\n", q(0), q(0.5), q(1))
	fmt.Printf("rec_seq_gaps_total    %d (packets missing by RTP sequence, whole run)\n", lost)
	fmt.Printf("rec_max_interarrival  %d ms\n", gap)
	fmt.Printf("rec_cpu_percent       %.1f (of one core)\n", (c1-c0)/el*100)
	fmt.Printf("rec_rss_max_mib       %.1f\n", rssMax)
	fmt.Printf("rec_disk_write_kib_s  %.1f (Ogg files, %d KiB payload)\n", float64(b1-b0)/1024/el, payload/1024)
	fmt.Printf("rec_write_errors      %d\n", r.errs.Load())
}
