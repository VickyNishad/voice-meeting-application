// Command capacity benchmarks the split-room design (ADR-0003) with N Users +
// 1 Host: Host audio delivery to every User, simultaneous PTT from K speakers
// to the Host, isolation against modified clients at scale, join latency, and
// LiveKit CPU / memory / network usage sampled from Docker.
//
// Load generator and SFU share one machine here, so results are a lower bound
// on SFU capacity and an upper bound on per-meeting cost only for this
// hardware. PoC code, not production code.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"

	lksdk "github.com/livekit/server-sdk-go/v2"

	"voicemeetingplatform/poc/internal/lkbot"
)

type user struct {
	id           string
	listen, talk *lkbot.Bot
	joinDur      time.Duration
	err          error
}

type sample struct {
	cpu     float64 // percent of one core
	memMiB  float64
	rxBytes float64
	txBytes float64
}

func main() {
	envFile := flag.String("env-file", "../.env", ".env path")
	n := flag.Int("users", 50, "number of Users")
	k := flag.Int("speakers", 10, "simultaneous PTT speakers")
	evil := flag.Int("evil", 5, "modified clients (aggressive subscribers) among Users")
	window := flag.Duration("window", 30*time.Second, "steady-state measurement window")
	par := flag.Int("parallel", 20, "concurrent joins")
	single := flag.Bool("single-pc", false, "use single peer connection per room")
	container := flag.String("container", "voicemeeting-livekit-1", "LiveKit container for docker stats (\"\" to skip)")
	wsURL := flag.String("ws-url", "", "override LiveKit WebSocket URL")
	httpURL := flag.String("http-url", "", "override LiveKit HTTP URL")
	promURL := flag.String("prom-url", "", "LiveKit Prometheus URL (optional)")
	listenName := flag.String("listen-room", "", "existing LISTEN room (multi-generator mode)")
	talkName := flag.String("talk-room", "", "existing TALK room (multi-generator mode)")
	noHost := flag.Bool("no-host", false, "do not run the Host (worker generator)")
	idPrefix := flag.String("id-prefix", "", "identity prefix for Users (unique per generator)")
	windowStart := flag.Int64("window-start", 0, "unix time to start the measurement window (aligns generators)")
	flag.Parse()

	e, err := lkbot.LoadEnv(*envFile)
	must(err)
	e.SinglePC = *single
	if *wsURL != "" {
		e.WSURL, e.HTTPURL = *wsURL, *httpURL
		e.RS = lksdk.NewRoomServiceClient(e.HTTPURL, e.Key, e.Secret)
	}
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	listenRoom, talkRoom := fmt.Sprintf("cap-l-%d", stamp), fmt.Sprintf("cap-t-%d", stamp)
	if *listenName != "" {
		listenRoom, talkRoom = *listenName, *talkName
	}
	if !*noHost {
		for _, r := range []string{listenRoom, talkRoom} {
			_, err := e.RS.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: r, EmptyTimeout: 300})
			must(err)
			defer e.RS.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: r}) //nolint:errcheck
		}
	}
	fmt.Printf("capacity: users=%d speakers=%d evil=%d window=%s single-pc=%v\n", *n, *k, *evil, *window, *single)

	base := statsNow(*container)

	// Host: publishes in LISTEN, subscribes to everyone in TALK.
	var hostL, hostT *lkbot.Bot
	if *noHost {
		goto users
	}
	hostL, err = e.Join(listenRoom, "host", auth.VideoGrant{CanPublish: lkbot.T(true), CanSubscribe: lkbot.T(false),
		CanPublishSources: []string{"microphone"}}, lkbot.Opts{})
	must(err)
	defer hostL.Leave()
	_, err = hostL.Publish("testdata/host_440_long.ogg")
	must(err)
	hostT, err = e.Join(talkRoom, "host", auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true)},
		lkbot.Opts{AutoSubscribe: true})
	must(err)
	defer hostT.Leave()

users:
	listenGrant := auth.VideoGrant{CanPublish: lkbot.T(false), CanSubscribe: lkbot.T(true), CanPublishData: lkbot.T(false)}
	talkGrant := auth.VideoGrant{CanPublish: lkbot.T(true), CanSubscribe: lkbot.T(false), CanPublishData: lkbot.T(false),
		CanPublishSources: []string{"microphone"}}

	// Join Users with bounded parallelism.
	users := make([]*user, *n)
	sem := make(chan struct{}, *par)
	var wg sync.WaitGroup
	joinStart := time.Now()
	var joined atomic.Int64
	for i := range users {
		u := &user{id: fmt.Sprintf("%suser-%04d", *idPrefix, i)}
		users[i] = u
		aggressive := i < *evil
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			t0 := time.Now()
			l, err := e.Join(listenRoom, u.id, listenGrant, lkbot.Opts{AutoSubscribe: true, Aggressive: aggressive})
			if err != nil {
				u.err = err
				return
			}
			u.listen = l
			tk, err := e.Join(talkRoom, u.id, talkGrant, lkbot.Opts{AutoSubscribe: aggressive, Aggressive: aggressive})
			if err != nil {
				u.err = err
				return
			}
			u.talk = tk
			u.joinDur = time.Since(t0)
			if c := joined.Add(1); c%50 == 0 {
				fmt.Printf("  joined %d/%d (%s)\n", c, *n, time.Since(joinStart).Round(time.Second))
			}
		}()
	}
	wg.Wait()
	joinTotal := time.Since(joinStart)
	defer func() {
		for _, u := range users {
			u.listen.Leave()
			u.talk.Leave()
		}
	}()

	var ok []*user
	var joinErrs []string
	for _, u := range users {
		if u.err != nil {
			joinErrs = append(joinErrs, u.err.Error())
			continue
		}
		ok = append(ok, u)
	}
	fmt.Printf("  joins: %d ok, %d failed, total %s\n", len(ok), len(joinErrs), joinTotal.Round(time.Millisecond))

	// K speakers (taken after the evil ones) start PTT simultaneously.
	var speakers []*user
	var pubErrs atomic.Int64
	for i := *evil; i < len(ok) && len(speakers) < *k; i++ {
		speakers = append(speakers, ok[i])
	}
	var pwg sync.WaitGroup
	for i, s := range speakers {
		pwg.Add(1)
		go func() {
			defer pwg.Done()
			tone := []string{"tone_660.ogg", "tone_880.ogg", "tone_990.ogg"}[i%3]
			if _, err := s.talk.Publish("testdata/" + tone); err != nil {
				pubErrs.Add(1)
			}
		}()
	}
	pwg.Wait()
	time.Sleep(5 * time.Second) // warm-up
	if *windowStart > 0 {
		if d := time.Until(time.Unix(*windowStart, 0)); d > 0 {
			time.Sleep(d)
		} else {
			fmt.Println("WARNING: window-start already passed; windows not aligned")
		}
	}

	// Steady-state window.
	type snap struct{ host, fromHost []int64 }
	take := func() snap {
		s := snap{fromHost: make([]int64, len(ok))}
		for i, u := range ok {
			s.fromHost[i] = u.listen.Received("host")
		}
		if hostT != nil {
			for _, sp := range speakers {
				s.host = append(s.host, hostT.Received(sp.id))
			}
		}
		return s
	}
	stats0 := statsNow(*container)
	cpu0 := procCPUSeconds()
	var prom0 map[string]float64
	if *promURL != "" {
		prom0, _ = scrape(*promURL)
	}
	s0 := take()
	var hostSnap0 map[string]int64
	if hostT != nil {
		hostSnap0 = hostT.Snapshot()
	}
	t0 := time.Now()
	var samples []sample
	stop := make(chan struct{})
	var sw sync.WaitGroup
	sw.Add(1)
	go func() {
		defer sw.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if r := statsNow(*container); r.err == nil {
				samples = append(samples, r.s)
			}
		}
	}()
	fmt.Println("window_start_unix    ", t0.Unix())
	time.Sleep(*window)
	s1 := take()
	elapsed := time.Since(t0).Seconds()
	var hostSnap1 map[string]int64
	if hostT != nil {
		hostSnap1 = hostT.Snapshot()
	}
	var prom1 map[string]float64
	if *promURL != "" {
		prom1, _ = scrape(*promURL)
	}
	genCPU := (procCPUSeconds() - cpu0) / elapsed * 100
	close(stop)
	sw.Wait()
	stats1 := statsNow(*container)
	netElapsed := time.Since(t0).Seconds()
	fmt.Println("window_end_unix      ", time.Now().Unix())

	// ---- analysis ----
	expected := 50.0 * elapsed // 20 ms Opus frames
	var rates []float64
	good := 0
	for i := range ok {
		r := float64(s1.fromHost[i]-s0.fromHost[i]) / expected
		rates = append(rates, r)
		if r >= 0.95 {
			good++
		}
	}
	sort.Float64s(rates)
	spGood := 0
	var spRates []float64
	for i := range s1.host {
		r := float64(s1.host[i]-s0.host[i]) / expected
		spRates = append(spRates, r)
		if r >= 0.95 {
			spGood++
		}
	}
	sort.Float64s(spRates)
	var leaked int64
	for i := 0; i < *evil && i < len(ok); i++ {
		leaked += ok[i].talk.ReceivedFromOthers() + ok[i].listen.ReceivedFromOthers("host")
	}
	var joins []float64
	for _, u := range ok {
		joins = append(joins, u.joinDur.Seconds())
	}
	sort.Float64s(joins)

	var cpuAvg, cpuMax, memMax float64
	for _, s := range samples {
		cpuAvg += s.cpu
		cpuMax = math.Max(cpuMax, s.cpu)
		memMax = math.Max(memMax, s.memMiB)
	}
	if len(samples) > 0 {
		cpuAvg /= float64(len(samples))
	}
	var rxMbps, txMbps float64
	if stats0.err == nil && stats1.err == nil {
		rxMbps = (stats1.s.rxBytes - stats0.s.rxBytes) * 8 / netElapsed / 1e6
		txMbps = (stats1.s.txBytes - stats0.s.txBytes) * 8 / netElapsed / 1e6
	}

	fmt.Println("\n== results")
	fmt.Printf("users_joined          %d/%d (failures %d)\n", len(ok), *n, len(joinErrs))
	if len(joinErrs) > 0 {
		fmt.Printf("first_join_error      %s\n", joinErrs[0])
	}
	fmt.Printf("join_seconds          p50=%.2f p95=%.2f max=%.2f (total %.1fs, parallel=%d)\n",
		pct(joins, 50), pct(joins, 95), pct(joins, 100), joinTotal.Seconds(), *par)
	fmt.Printf("host_audio_delivery   %d/%d users >=95%% of expected packets; min=%.3f p5=%.3f median=%.3f\n",
		good, len(ok), pct(rates, 0), pct(rates, 5), pct(rates, 50))
	fmt.Printf("ptt_at_host           %d/%d speakers >=95%%; min=%.3f median=%.3f (publish errors %d)\n",
		spGood, len(speakers), pct(spRates, 0), pct(spRates, 50), pubErrs.Load())
	fmt.Printf("isolation_leak_pkts   %d (from %d modified clients; must be 0)\n", leaked, min(*evil, len(ok)))
	fmt.Printf("livekit_cpu_percent   avg=%.0f max=%.0f (100 = one core; %d samples)\n", cpuAvg, cpuMax, len(samples))
	fmt.Printf("livekit_mem_mib       max=%.0f (idle baseline %.0f)\n", memMax, base.s.memMiB)
	fmt.Printf("livekit_net_mbps      in=%.2f out=%.2f\n", rxMbps, txMbps)
	fmt.Printf("generator_cpu_percent %.0f (load generator shares this machine)\n", genCPU)
	if base.err != nil {
		fmt.Println("docker stats unavailable:", base.err)
	}
	if hostSnap1 != nil {
		// PTT reception at the Host from every speaker, including other generators.
		var all []float64
		for id, v := range hostSnap1 {
			if r := float64(v-hostSnap0[id]) / expected; r > 0.05 {
				all = append(all, r)
			}
		}
		sort.Float64s(all)
		goodAll := 0
		for _, r := range all {
			if r >= 0.95 {
				goodAll++
			}
		}
		fmt.Printf("ptt_at_host_all       %d/%d active speakers >=95%%; min=%.3f median=%.3f\n", goodAll, len(all), pct(all, 0), pct(all, 50))
	}
	if prom0 != nil && prom1 != nil {
		printPromDiff(prom0, prom1, elapsed)
	}
}

type statsResult struct {
	s   sample
	err error
}

func statsNow(container string) statsResult {
	if container == "" {
		return statsResult{err: errors.New("docker stats disabled")}
	}
	out, err := exec.Command("docker", "stats", "--no-stream", "--format", "{{.CPUPerc}};{{.MemUsage}};{{.NetIO}}", container).Output()
	if err != nil {
		return statsResult{err: err}
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ";")
	if len(parts) != 3 {
		return statsResult{err: errors.New("unexpected docker stats output: " + string(out))}
	}
	var s sample
	s.cpu, _ = strconv.ParseFloat(strings.TrimSuffix(parts[0], "%"), 64)
	s.memMiB = bytesOf(strings.Split(parts[1], "/")[0]) / (1 << 20)
	io := strings.Split(parts[2], "/")
	s.rxBytes, s.txBytes = bytesOf(io[0]), bytesOf(io[1])
	return statsResult{s: s}
}

// bytesOf parses docker sizes such as "12.3MB", "1.2GiB", "512kB".
func bytesOf(s string) float64 {
	s = strings.TrimSpace(s)
	units := []struct {
		suf string
		mul float64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"B", 1}}
	for _, u := range units {
		if strings.HasSuffix(s, u.suf) {
			v, _ := strconv.ParseFloat(strings.TrimSuffix(s, u.suf), 64)
			return v * u.mul
		}
	}
	return 0
}

func (s statsResult) String() string { return fmt.Sprint(s.s) }

func pct(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	i := int(math.Ceil(p/100*float64(len(xs)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(xs) {
		i = len(xs) - 1
	}
	return xs[i]
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}
