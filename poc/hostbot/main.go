// Command hostbot plays the Host of a meeting for manual and automated tests
// of the User App (the Admin Dashboard has no meeting screens yet).
//
//	hostbot -api http://localhost:58081 seed -out accounts.env
//	    Creates (through the public API) an Admin and a User in a fresh database
//	    whose only account is a Super Admin bootstrapped with a temporary
//	    password (SA_USERNAME / SA_PASSWORD). Writes the test credentials to -out.
//
//	hostbot -api http://localhost:58081 -accounts accounts.env host
//	    Signs in as the Admin, starts a meeting, publishes a test tone as the Host
//	    (LISTEN room) and prints, every second, the audio packets received from each
//	    User in the TALK room. Commands on stdin: mute <userId>, unmute <userId>,
//	    muteall, unmuteall, end, quit.
//
// Test accounts only: never point this at a database with real users.
package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
)

var (
	apiBase  = flag.String("api", "http://localhost:58081", "backend base URL")
	accounts = flag.String("accounts", "accounts.env", "credentials file (seed writes, host reads)")
	tone     = flag.String("tone", "testdata/host_440_long.ogg", "Ogg/Opus file the Host plays (looped)")
	out      = flag.String("out", "", "seed: output file (default: -accounts)")
	cmdFile  = flag.String("cmdfile", "", "host: also read commands appended to this file")
)

func main() {
	flag.Parse()
	var err error
	switch flag.Arg(0) {
	case "seed":
		err = seed()
	case "host":
		err = host()
	default:
		err = errors.New("usage: hostbot [flags] seed|host")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostbot:", err)
		os.Exit(1)
	}
}

// ---- HTTP helpers ------------------------------------------------------------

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
	defer resp.Body.Close()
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

type tokens struct {
	AccessToken string `json:"accessToken"`
}

func adminLogin(user, pw string) (string, error) {
	var t tokens
	err := call(http.MethodPost, "/auth/admin/login", "", map[string]string{"username": user, "password": pw}, &t)
	return t.AccessToken, err
}

// loginChanging signs in with a temporary password and replaces it.
func loginChanging(user, tmp, final string) (string, error) {
	tok, err := adminLogin(user, tmp)
	if err != nil {
		return "", err
	}
	var t tokens
	if err := call(http.MethodPost, "/auth/admin/change-password", tok,
		map[string]string{"currentPassword": tmp, "newPassword": final}, &t); err != nil {
		return "", err
	}
	return t.AccessToken, nil
}

func randPW() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return "Tst-" + hex.EncodeToString(b) + "-9a"
}

// ---- seed --------------------------------------------------------------------

func seed() error {
	saUser, saTmp := os.Getenv("SA_USERNAME"), os.Getenv("SA_PASSWORD")
	if saUser == "" || saTmp == "" {
		return errors.New("SA_USERNAME and SA_PASSWORD (bootstrap temporary password) are required")
	}
	sa, err := loginChanging(saUser, saTmp, randPW())
	if err != nil {
		return fmt.Errorf("super admin: %w", err)
	}
	suffix := hex.EncodeToString([]byte(time.Now().Format("150405")))[:6]
	adminUser, adminTmp, adminPW := "host."+suffix, randPW(), randPW()
	if err := call(http.MethodPost, "/admins", sa, map[string]string{"username": adminUser,
		"displayName": "Test Host", "email": adminUser + "@example.test", "temporaryPassword": adminTmp}, nil); err != nil {
		return err
	}
	adm, err := loginChanging(adminUser, adminTmp, adminPW)
	if err != nil {
		return fmt.Errorf("admin: %w", err)
	}
	userTmp := randPW()
	var u struct {
		ID           string `json:"id"`
		PublicUserID string `json:"publicUserId"`
		AccessLink   string `json:"accessLink"`
	}
	if err := call(http.MethodPost, "/users", adm, map[string]string{"mobileNumber": "+919800000001",
		"displayName": "Test User", "temporaryPassword": userTmp}, &u); err != nil {
		return err
	}
	file := *out
	if file == "" {
		file = *accounts
	}
	content := fmt.Sprintf("ADMIN_USERNAME=%s\nADMIN_PASSWORD=%s\nUSER_ID=%s\nUSER_UUID=%s\nUSER_TEMP_PASSWORD=%s\nUSER_MOBILE=+919800000001\nUSER_ACCESS_LINK=%s\n",
		adminUser, adminPW, u.PublicUserID, u.ID, userTmp, u.AccessLink)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		return err
	}
	fmt.Printf("seeded Admin %s and User %s (credentials in %s)\n", adminUser, u.PublicUserID, file)
	return nil
}

// ---- host --------------------------------------------------------------------

func readAccounts() (map[string]string, error) {
	b, err := os.ReadFile(*accounts)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			m[k] = v
		}
	}
	return m, nil
}

type conn struct {
	Listen struct{ URL, Token string } `json:"listen"`
	Talk   struct{ URL, Token string } `json:"talk"`
}

func host() error {
	acc, err := readAccounts()
	if err != nil {
		return err
	}
	tok, err := adminLogin(acc["ADMIN_USERNAME"], acc["ADMIN_PASSWORD"])
	if err != nil {
		return err
	}
	// A meeting cannot start without a retention policy (test value; ignored if already set).
	_ = call(http.MethodPut, "/retention-policy", tok, map[string]any{"retentionDays": 30}, nil)
	var m struct {
		ID string `json:"id"`
	}
	if err := call(http.MethodPost, "/meetings", tok, map[string]any{}, &m); err != nil {
		var cur struct {
			Meeting *struct {
				ID string `json:"id"`
			} `json:"meeting"`
		}
		if err2 := call(http.MethodGet, "/meetings/current", tok, nil, &cur); err2 != nil || cur.Meeting == nil {
			return err
		}
		m.ID = cur.Meeting.ID
		fmt.Println("re-using the live meeting", m.ID)
	} else {
		fmt.Println("meeting started", m.ID)
	}
	var c conn
	if err := call(http.MethodPost, "/meetings/"+m.ID+"/host-token", tok, nil, &c); err != nil {
		return err
	}

	// LISTEN: the Host speaks (looped test tone).
	listen, err := lksdk.ConnectToRoomWithToken(c.Listen.URL, c.Listen.Token, lksdk.NewRoomCallback(), lksdk.WithAutoSubscribe(false))
	if err != nil {
		return fmt.Errorf("listen room: %w", err)
	}
	defer listen.Disconnect()
	go loopTone(listen)

	// TALK: hear the Users (only while the server grants them).
	var mu sync.Mutex
	rx := map[string]*atomic.Int64{}
	cb := lksdk.NewRoomCallback()
	cb.ParticipantCallback.OnTrackSubscribed = func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
		mu.Lock()
		ctr, ok := rx[rp.Identity()]
		if !ok {
			ctr = &atomic.Int64{}
			rx[rp.Identity()] = ctr
		}
		mu.Unlock()
		fmt.Printf("%s  audio track from %s\n", ts(), rp.Identity())
		go func() {
			for {
				if _, _, err := tr.ReadRTP(); err != nil {
					return
				}
				ctr.Add(1)
			}
		}()
	}
	talk, err := lksdk.ConnectToRoomWithToken(c.Talk.URL, c.Talk.Token, cb, lksdk.WithAutoSubscribe(true))
	if err != nil {
		return fmt.Errorf("talk room: %w", err)
	}
	defer talk.Disconnect()
	fmt.Println("host connected; commands: mute <userUuid> | unmute <userUuid> | muteall | unmuteall | end | quit")

	go func() {
		last := map[string]int64{}
		for range time.Tick(time.Second) {
			mu.Lock()
			ids := make([]string, 0, len(rx))
			for id := range rx {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				n := rx[id].Load()
				if d := n - last[id]; d > 0 {
					fmt.Printf("%s  RX %s: %d packets/s (total %d)\n", ts(), id, d, n)
				}
				last[id] = n
			}
			mu.Unlock()
		}
	}()

	var src io.Reader = os.Stdin
	if *cmdFile != "" {
		src = tailFile(*cmdFile)
	}
	in := bufio.NewScanner(src)
	for in.Scan() {
		f := strings.Fields(in.Text())
		if len(f) == 0 {
			continue
		}
		// Access tokens are short-lived: sign in again for every command.
		if t, lerr := adminLogin(acc["ADMIN_USERNAME"], acc["ADMIN_PASSWORD"]); lerr == nil {
			tok = t
		}
		var err error
		switch f[0] {
		case "mute", "unmute":
			if len(f) < 2 {
				fmt.Println("usage: mute <userUuid>")
				continue
			}
			err = call(http.MethodPost, "/meetings/"+m.ID+"/participants/"+f[1]+"/"+f[0], tok, nil, nil)
		case "muteall":
			err = call(http.MethodPost, "/meetings/"+m.ID+"/mute-all", tok, nil, nil)
		case "unmuteall":
			err = call(http.MethodPost, "/meetings/"+m.ID+"/unmute-all", tok, nil, nil)
		case "end":
			err = call(http.MethodPost, "/meetings/"+m.ID+"/end", tok, nil, nil)
		case "quit":
			return nil
		default:
			fmt.Println("unknown command")
			continue
		}
		if err != nil {
			fmt.Printf("%s  %s failed: %v\n", ts(), f[0], err)
		} else {
			fmt.Printf("%s  %s ok\n", ts(), f[0])
		}
		if f[0] == "end" {
			return nil
		}
	}
	// stdin closed (e.g. running in the background): keep hosting until killed.
	select {}
}

func loopTone(r *lksdk.Room) {
	for {
		done := make(chan struct{})
		tr, err := lksdk.NewLocalFileTrack(*tone, lksdk.ReaderTrackWithFrameDuration(20*time.Millisecond),
			lksdk.ReaderTrackWithOnWriteComplete(func() { close(done) }))
		if err != nil {
			fmt.Println("tone:", err)
			return
		}
		pub, err := r.LocalParticipant.PublishTrack(tr, &lksdk.TrackPublicationOptions{Name: "host", Source: livekit.TrackSource_MICROPHONE})
		if err != nil {
			fmt.Println("publish:", err)
			return
		}
		<-done
		_ = r.LocalParticipant.UnpublishTrack(pub.SID())
	}
}

func ts() string { return time.Now().Format("15:04:05.000") }

// tailFile streams lines appended to path (created empty if missing).
func tailFile(path string) io.Reader {
	_ = os.WriteFile(path, nil, 0o600)
	pr, pw := io.Pipe()
	go func() {
		var off int64
		for range time.Tick(200 * time.Millisecond) {
			b, err := os.ReadFile(path)
			if err != nil || int64(len(b)) <= off {
				continue
			}
			_, _ = pw.Write(b[off:])
			off = int64(len(b))
		}
	}()
	return pr
}
