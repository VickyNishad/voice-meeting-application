// Command recording-e2e verifies automatic meeting recording end to end against
// a real backend and LiveKit (test accounts only, never real users):
//
//  1. the Admin starts a meeting; the Host publishes a 440 Hz tone (LISTEN room);
//  2. User A presses PTT and sends 1170 Hz for 3 s; User B presses PTT while A is
//     still speaking and sends 1630 Hz for 3 s (simultaneous speakers);
//  3. the Admin ends the meeting;
//  4. the recordings are fetched through the API and analysed (Goertzel):
//     - A's PTT file: Host 440 + A 1170, and NO 1630 (isolation);
//     - B's PTT file: Host 440 + B 1630, and NO 1170;
//     - the COMPLETE file: 440, 1170 and 1630.
//
// Credentials come from the environment: ADMIN_ID, ADMIN_PASSWORD, USER_A_ID,
// USER_A_PASSWORD, USER_B_ID, USER_B_PASSWORD (never printed).
//
//	go run ./recording-e2e -api http://localhost:58081 -ffmpeg "docker run --rm -i --entrypoint ffmpeg voicemeeting-backend:dev"
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

var (
	apiBase  = flag.String("api", "http://localhost:58081", "backend base URL")
	toneDir  = flag.String("tones", "testdata", "directory with tone_440.ogg, tone_1170.ogg, tone_1630.ogg")
	ffmpegCm = flag.String("ffmpeg", "ffmpeg", "ffmpeg command (may be a docker run ... prefix); reads stdin, writes stdout")
)

type envelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Error   struct {
		Code string `json:"code"`
	} `json:"error"`
}

func call(method, path, token string, body, into any) error {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, strings.TrimRight(*apiBase, "/")+"/api/v1"+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("%s %s: HTTP %d, undecodable body", method, path, resp.StatusCode)
	}
	if !env.Success {
		return fmt.Errorf("%s %s: HTTP %d %s: %s", method, path, resp.StatusCode, env.Error.Code, env.Message)
	}
	if into != nil {
		return json.Unmarshal(env.Data, into)
	}
	return nil
}

type conn struct {
	Listen struct{ URL, Token string } `json:"listen"`
	Talk   struct{ URL, Token string } `json:"talk"`
}

func must(err error, what string) {
	if err != nil {
		fmt.Printf("FAIL %s: %v\n", what, err)
		os.Exit(1)
	}
}

func ts() string { return time.Now().Format("15:04:05.000") }

func login(path string, body map[string]string) string {
	var t struct {
		AccessToken string `json:"accessToken"`
	}
	must(call(http.MethodPost, path, "", body, &t), "login "+path)
	return t.AccessToken
}

// publishTone publishes an Ogg file as a microphone track until stop is closed.
func publishTone(r *lksdk.Room, file string, stop <-chan struct{}) error {
	tr, err := lksdk.NewLocalFileTrack(file, lksdk.ReaderTrackWithFrameDuration(20*time.Millisecond))
	if err != nil {
		return err
	}
	pub, err := r.LocalParticipant.PublishTrack(tr, &lksdk.TrackPublicationOptions{Name: "mic", Source: livekit.TrackSource_MICROPHONE})
	if err != nil {
		return err
	}
	<-stop
	return r.LocalParticipant.UnpublishTrack(pub.SID())
}

// userPTT joins as a User and holds PTT from start for dur, sending the tone.
type userBot struct {
	name, token, meeting string
	room                 *lksdk.Room
}

func joinUser(name, id, pw, meeting string) *userBot {
	tok := login("/auth/user/login", map[string]string{"method": "USER_ID", "userId": id, "password": pw})
	var c conn
	must(call(http.MethodPost, "/meetings/"+meeting+"/join", tok, map[string]any{}, &c), name+" join")
	room, err := lksdk.ConnectToRoomWithToken(c.Talk.URL, c.Talk.Token, lksdk.NewRoomCallback(), lksdk.WithAutoSubscribe(false))
	must(err, name+" connect TALK")
	fmt.Printf("%s  %s joined the meeting\n", ts(), name)
	return &userBot{name: name, token: tok, meeting: meeting, room: room}
}

func (u *userBot) press(tone string, dur time.Duration, done chan<- error) {
	var lease struct {
		PTTID string `json:"pttId"`
	}
	if err := call(http.MethodPost, "/meetings/"+u.meeting+"/ptt/start", u.token, map[string]any{"clientSeq": 1}, &lease); err != nil {
		done <- fmt.Errorf("%s ptt start: %w", u.name, err)
		return
	}
	fmt.Printf("%s  %s PTT granted (%s)\n", ts(), u.name, lease.PTTID)
	stop := make(chan struct{})
	perr := make(chan error, 1)
	go func() { perr <- publishTone(u.room, tone, stop) }()
	time.Sleep(dur)
	close(stop)
	if err := <-perr; err != nil {
		done <- fmt.Errorf("%s publish: %w", u.name, err)
		return
	}
	err := call(http.MethodPost, "/meetings/"+u.meeting+"/ptt/stop", u.token, map[string]any{"clientSeq": 1}, nil)
	fmt.Printf("%s  %s PTT released\n", ts(), u.name)
	done <- err
}

type rec struct {
	ID            string  `json:"id"`
	Type          string  `json:"type"`
	Status        string  `json:"status"`
	DurationMs    *int64  `json:"durationMs"`
	PublicUserID  *string `json:"publicUserId"`
	FailureReason *string `json:"failureReason"`
}

func main() {
	flag.Parse()
	env := func(k string) string {
		v := os.Getenv(k)
		if v == "" {
			fmt.Println("FAIL missing environment variable", k)
			os.Exit(2)
		}
		return v
	}
	admin := login("/auth/admin/login", map[string]string{"userId": env("ADMIN_ID"), "password": env("ADMIN_PASSWORD")})
	_ = call(http.MethodPut, "/retention-policy", admin, map[string]any{"retentionDays": 30}, nil)

	// End any meeting left LIVE by earlier runs, then start a fresh one.
	var cur struct {
		Meeting *struct{ ID string } `json:"meeting"`
	}
	if call(http.MethodGet, "/meetings/current", admin, nil, &cur) == nil && cur.Meeting != nil {
		_ = call(http.MethodPost, "/meetings/"+cur.Meeting.ID+"/end", admin, nil, nil)
		time.Sleep(2 * time.Second)
	}
	var m struct{ ID string }
	must(call(http.MethodPost, "/meetings", admin, map[string]any{}, &m), "start meeting")
	fmt.Printf("%s  meeting started %s (recording must start automatically)\n", ts(), m.ID)

	var hc conn
	must(call(http.MethodPost, "/meetings/"+m.ID+"/host-token", admin, nil, &hc), "host token")
	listen, err := lksdk.ConnectToRoomWithToken(hc.Listen.URL, hc.Listen.Token, lksdk.NewRoomCallback(), lksdk.WithAutoSubscribe(false))
	must(err, "host connect LISTEN")
	hostStop := make(chan struct{})
	go func() { _ = publishTone(listen, *toneDir+"/tone_440.ogg", hostStop) }()
	fmt.Printf("%s  Host publishing 440 Hz\n", ts())

	a := joinUser("User A", env("USER_A_ID"), env("USER_A_PASSWORD"), m.ID)
	b := joinUser("User B", env("USER_B_ID"), env("USER_B_PASSWORD"), m.ID)
	time.Sleep(3 * time.Second) // recorder joined, tracks settled

	da, db := make(chan error, 1), make(chan error, 1)
	go a.press(*toneDir+"/tone_1170.ogg", 3*time.Second, da)
	time.Sleep(1500 * time.Millisecond) // B starts while A is still speaking
	go b.press(*toneDir+"/tone_1630.ogg", 3*time.Second, db)
	must(<-da, "User A PTT")
	must(<-db, "User B PTT")
	time.Sleep(4 * time.Second) // PTT recordings are produced ~2 s after release

	a.room.Disconnect()
	b.room.Disconnect()
	close(hostStop)
	time.Sleep(500 * time.Millisecond)
	listen.Disconnect()
	must(call(http.MethodPost, "/meetings/"+m.ID+"/end", admin, nil, nil), "end meeting")
	fmt.Printf("%s  meeting ended\n", ts())

	// Wait for all recordings of this meeting to leave PROCESSING.
	var list []rec
	deadline := time.Now().Add(90 * time.Second)
	for {
		var page struct {
			Items []rec `json:"items"`
		}
		must(call(http.MethodGet, "/recordings?meetingId="+m.ID+"&pageSize=50", admin, nil, &page), "list recordings")
		list = page.Items
		pending := len(list) < 3
		for _, r := range list {
			if r.Status == "PROCESSING" || r.Status == "PENDING" {
				pending = true
			}
		}
		if !pending || time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Second)
	}

	failures := 0
	check := func(ok bool, msg string, args ...any) {
		status := "PASS"
		if !ok {
			status, failures = "FAIL", failures+1
		}
		fmt.Printf("%s %s\n", status, fmt.Sprintf(msg, args...))
	}
	check(len(list) == 3, "3 recordings for the meeting (1 COMPLETE + 2 PTT), got %d", len(list))
	for _, r := range list {
		who := "COMPLETE"
		if r.PublicUserID != nil {
			who = "PTT " + *r.PublicUserID
		}
		reason := ""
		if r.FailureReason != nil {
			reason = " (" + *r.FailureReason + ")"
		}
		check(r.Status == "COMPLETED", "%s recording status %s%s", who, r.Status, reason)
		if r.Status != "COMPLETED" {
			continue
		}
		pcm, err := download(admin, r.ID)
		if err != nil {
			check(false, "%s download/decode: %v", who, err)
			continue
		}
		cov := func(f float64) float64 { return coverage(pcm, f) }
		h, ta, tb := cov(440), cov(1170), cov(1630)
		fmt.Printf("     %s: %.1f s, 440 Hz %.0f%%, 1170 Hz %.0f%%, 1630 Hz %.0f%% of 100 ms frames\n",
			who, float64(len(pcm))/16000, h*100, ta*100, tb*100)
		switch {
		case r.Type == "COMPLETE":
			check(h > 0.5 && ta > 0.05 && tb > 0.05, "COMPLETE contains the Host and both Users")
		case r.PublicUserID != nil && *r.PublicUserID == env("USER_A_ID"):
			check(h > 0.8 && ta > 0.5, "User A's PTT file contains the Host and User A")
			check(tb < 0.02, "User A's PTT file contains NO audio of User B (isolation)")
		case r.PublicUserID != nil && *r.PublicUserID == env("USER_B_ID"):
			check(h > 0.8 && tb > 0.5, "User B's PTT file contains the Host and User B")
			check(ta < 0.02, "User B's PTT file contains NO audio of User A (isolation)")
		}
	}
	if failures > 0 {
		fmt.Printf("RESULT: %d check(s) failed\n", failures)
		os.Exit(1)
	}
	fmt.Println("RESULT: all checks passed")
}

// download fetches a recording through the API (signed URL) and decodes it to
// 16 kHz mono PCM with ffmpeg.
func download(token, id string) ([]int16, error) {
	var u struct {
		URL string `json:"url"`
	}
	if err := call(http.MethodPost, "/recordings/"+id+"/download-url", token, nil, &u); err != nil {
		return nil, err
	}
	url := u.URL
	if strings.HasPrefix(url, "/") {
		url = strings.TrimRight(*apiBase, "/") + url
	}
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("content HTTP %d", resp.StatusCode)
	}
	ogg, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	parts := strings.Fields(*ffmpegCm)
	args := append(parts[1:], "-hide_banner", "-loglevel", "error", "-i", "pipe:0", "-f", "s16le", "-ac", "1", "-ar", "16000", "pipe:1")
	cmd := exec.Command(parts[0], args...)
	cmd.Stdin = bytes.NewReader(ogg)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("decode: %v: %s", err, stderr.String())
	}
	b := out.Bytes()
	if len(b) < 3200 {
		return nil, errors.New("decoded audio is empty")
	}
	pcm := make([]int16, len(b)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return pcm, nil
}

// coverage is the share of 100 ms frames in which freq clearly dominates
// (Goertzel power well above the frame's background).
func coverage(pcm []int16, freq float64) float64 {
	const n = 1600 // 100 ms at 16 kHz
	frames, hits := 0, 0
	for off := 0; off+n <= len(pcm); off += n {
		frames++
		var energy float64
		for _, s := range pcm[off : off+n] {
			energy += float64(s) * float64(s)
		}
		if energy/n < 1000 { // silence
			continue
		}
		if goertzel(pcm[off:off+n], freq) > 0.1*energy*n/2 {
			hits++
		}
	}
	if frames == 0 {
		return 0
	}
	return float64(hits) / float64(frames)
}

func goertzel(x []int16, freq float64) float64 {
	k := 2 * math.Cos(2*math.Pi*freq/16000)
	var s1, s2 float64
	for _, v := range x {
		s0 := float64(v) + k*s1 - s2
		s2, s1 = s1, s0
	}
	return s1*s1 + s2*s2 - k*s1*s2
}
