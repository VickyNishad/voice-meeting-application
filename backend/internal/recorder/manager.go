// Package recorder records every LIVE meeting automatically (Phase 7).
//
// A hidden "recorder:<meetingId>" participant joins both rooms of the meeting
// (LISTEN: the Host's audio; TALK: Users' audio) as soon as the meeting starts
// and captures every audio track (design: docs/architecture/05-recording-design-
// and-poc-plan.md, approach #2/#5; PoC: docs/poc/recording-results.md, E6).
//
//   - PTT recording: one file per granted PTT segment, containing the Host and
//     that User ONLY. The User's audio is taken strictly from the server lease
//     [granted_at, ended_at] (ADR-0005); other Users' audio is never an input.
//   - COMPLETE recording: one file per meeting with the Host and every User,
//     produced when the meeting ends.
//
// Files are Opus in Ogg, written through RecordingStorage (local disk in dev,
// S3 in uat/prod); metadata goes to the recordings table. Nobody has to press
// anything: recording starts with the meeting.
package recorder

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"

	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/livekit"
	"voicemeetingplatform/backend/internal/recordingname"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/storage"
)

// Minter mints recorder tokens.
type Minter interface {
	Token(room, identity, name string, g livekit.Grant, ttl time.Duration) (string, time.Time, error)
	ServerWSURL() string
}

// Settings tune the pipeline.
type Settings struct {
	// SegmentDelay is how long after a PTT segment ends its file is produced
	// (the last packets are still in flight when the lease ends).
	SegmentDelay time.Duration
	// HostPad is the Host audio kept before and after a PTT segment.
	HostPad time.Duration
	// Interval is how often ended PTT segments are looked for.
	Interval time.Duration
	// Location is the time zone used in readable recording names
	// (RECORDING_TIME_ZONE; default UTC when nil).
	Location *time.Location
}

func (s *Settings) defaults() {
	if s.SegmentDelay <= 0 {
		s.SegmentDelay = 1500 * time.Millisecond
	}
	if s.HostPad <= 0 {
		s.HostPad = 300 * time.Millisecond
	}
	if s.Interval <= 0 {
		s.Interval = 2 * time.Second
	}
	if s.Location == nil {
		s.Location = time.UTC
	}
}

// Manager runs one recorder per LIVE meeting.
type Manager struct {
	mint    Minter
	store   *repository.Store
	objects storage.RecordingStorage
	mixer   Mixer
	set     Settings
	log     *slog.Logger

	mu   sync.Mutex
	recs map[uuid.UUID]*meetingRec
}

// New creates a manager.
func New(mint Minter, store *repository.Store, objects storage.RecordingStorage, mixer Mixer, set Settings, log *slog.Logger) *Manager {
	set.defaults()
	return &Manager{mint: mint, store: store, objects: objects, mixer: mixer, set: set, log: log, recs: map[uuid.UUID]*meetingRec{}}
}

// track is one captured audio track.
type track struct {
	room     string
	identity string
	mu       sync.Mutex
	pkts     []Packet
}

func (t *track) snapshot() []Packet {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Packet, len(t.pkts))
	copy(out, t.pkts)
	return out
}

// meetingRec is the recorder state of one meeting.
type meetingRec struct {
	meeting *repository.Meeting
	started time.Time

	mu       sync.Mutex
	rooms    map[string]*lksdk.Room
	tracks   []*track
	joining  bool
	finished bool
	adminPub string     // cached ADM… of the owning Admin
	segMu    sync.Mutex // serialises PTT processing for this meeting
}

// Start begins (or repairs) recording a LIVE meeting: creates its COMPLETE
// recording row and joins any room the recorder is not connected to. It is
// idempotent; the reconciler calls it periodically.
func (m *Manager) Start(mt *repository.Meeting) {
	m.mu.Lock()
	rec := m.recs[mt.ID]
	if rec == nil {
		rec = &meetingRec{meeting: mt, started: time.Now(), rooms: map[string]*lksdk.Room{}}
		m.recs[mt.ID] = rec
		m.mu.Unlock()
		m.ensureCompleteRow(rec)
		m.mu.Lock()
	}
	m.mu.Unlock()

	rec.mu.Lock()
	if rec.joining || rec.finished {
		rec.mu.Unlock()
		return
	}
	var need []string
	for _, name := range []string{mt.ListenRoom, mt.TalkRoom} {
		if rec.rooms[name] == nil {
			need = append(need, name)
		}
	}
	if len(need) == 0 {
		rec.mu.Unlock()
		return
	}
	rec.joining = true
	rec.mu.Unlock()

	go func() {
		for _, name := range need {
			r, err := m.join(rec, name)
			rec.mu.Lock()
			if err == nil && !rec.finished {
				rec.rooms[name] = r
			}
			fin := rec.finished
			rec.mu.Unlock()
			switch {
			case err != nil:
				m.log.Error("recorder: join failed (retried by the reconciler)", slog.String("room", name), slog.Any("error", err))
			case fin:
				go r.Disconnect()
			default:
				m.log.Info("recorder: recording room", slog.String("meeting", mt.ID.String()), slog.String("room", name))
			}
		}
		rec.mu.Lock()
		rec.joining = false
		rec.mu.Unlock()
	}()
}

// Rejoin reconnects after the meeting's rooms were recreated. Audio captured so
// far is kept.
func (m *Manager) Rejoin(mt *repository.Meeting) {
	m.mu.Lock()
	rec := m.recs[mt.ID]
	m.mu.Unlock()
	if rec != nil {
		rec.mu.Lock()
		rooms := rec.rooms
		rec.rooms = map[string]*lksdk.Room{}
		rec.mu.Unlock()
		for _, r := range rooms {
			go r.Disconnect()
		}
	}
	m.Start(mt)
}

func (m *Manager) ensureCompleteRow(rec *meetingRec) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	mt := rec.meeting
	started := mt.StartedAt
	if _, err := m.store.R().Recordings.CreateProcessing(ctx, repository.NewRecording{
		ID: uuid.New(), AdminID: mt.AdminID, MeetingID: mt.ID, Type: "COMPLETE", StartedAt: &started,
	}); err != nil {
		m.log.Error("recorder: create complete recording row", slog.String("meeting", mt.ID.String()), slog.Any("error", err))
	}
}

func (m *Manager) join(rec *meetingRec, room string) (*lksdk.Room, error) {
	ident := "recorder:" + rec.meeting.ID.String()
	tok, _, err := m.mint.Token(room, ident, "recorder", livekit.Grant{CanSubscribe: true, Hidden: true}, 6*time.Hour)
	if err != nil {
		return nil, err
	}
	var self *lksdk.Room
	cb := lksdk.NewRoomCallback()
	cb.OnTrackSubscribed = func(t *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
		if t.Kind() != webrtc.RTPCodecTypeAudio {
			return
		}
		tr := &track{room: room, identity: rp.Identity()}
		rec.mu.Lock()
		rec.tracks = append(rec.tracks, tr)
		rec.mu.Unlock()
		go capture(t, tr)
	}
	cb.OnDisconnected = func() {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		if self != nil && rec.rooms[room] == self {
			delete(rec.rooms, room) // the reconciler's next Start rejoins
		}
	}
	r, err := lksdk.ConnectToRoomWithToken(m.mint.ServerWSURL(), tok, cb, lksdk.WithAutoSubscribe(true))
	if err != nil {
		return nil, err
	}
	rec.mu.Lock()
	self = r
	rec.mu.Unlock()
	return r, nil
}

// capture reads RTP until the track ends. Packets are placed on the wall-clock
// timeline by RTP timestamp relative to the first packet (jitter-free).
func capture(t *webrtc.TrackRemote, tr *track) {
	var (
		first    = true
		anchorAt time.Time
		base     int64 // extended timestamp of the first packet
		ext      int64
		last     uint32
	)
	clock := int64(t.Codec().ClockRate)
	if clock <= 0 {
		clock = sampleRate
	}
	for {
		p, _, err := t.ReadRTP()
		if err != nil {
			return
		}
		if len(p.Payload) == 0 {
			continue
		}
		now := time.Now()
		if first {
			first, anchorAt, ext, base, last = false, now, int64(p.Timestamp), int64(p.Timestamp), p.Timestamp
		} else {
			ext += int64(int32(p.Timestamp - last)) // handles wrap-around and reordering
			last = p.Timestamp
		}
		at := anchorAt.Add(time.Duration((ext - base) * int64(time.Second) / clock))
		// A long silence (track muted) resets the anchor so RTP clock drift
		// never accumulates across pauses.
		if d := now.Sub(at); d > 2*time.Second || d < -2*time.Second {
			anchorAt, base, at = now, ext, now
		}
		payload := append([]byte(nil), p.Payload...)
		tr.mu.Lock()
		tr.pkts = append(tr.pkts, Packet{At: at, Payload: payload})
		tr.mu.Unlock()
	}
}

// Stop finishes a meeting's recording in the background: remaining PTT
// segments, then the COMPLETE recording, then the captured audio is released.
func (m *Manager) Stop(meetingID uuid.UUID) {
	m.mu.Lock()
	rec := m.recs[meetingID]
	m.mu.Unlock()
	if rec == nil {
		m.log.Warn("recorder: meeting ended but it was not being recorded by this instance", slog.String("meeting", meetingID.String()))
		return
	}
	m.log.Info("recorder: stop requested", slog.String("meeting", meetingID.String()))
	go m.finish(rec)
}

func (m *Manager) finish(rec *meetingRec) {
	rec.mu.Lock()
	if rec.finished {
		rec.mu.Unlock()
		return
	}
	rec.finished = true
	rooms := rec.rooms
	rec.rooms = map[string]*lksdk.Room{}
	rec.mu.Unlock()

	m.log.Info("recorder: meeting ended, finishing recordings", slog.String("meeting", rec.meeting.ID.String()))
	// Let in-flight packets arrive, then stop capturing. Disconnect can block
	// when the SFU already closed the room, so it never holds up the files.
	time.Sleep(m.set.SegmentDelay)
	disconnectAll(rooms)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	m.processSegments(ctx, rec, time.Now())
	m.produceComplete(ctx, rec)

	m.mu.Lock()
	if m.recs[rec.meeting.ID] == rec {
		delete(m.recs, rec.meeting.ID)
	}
	m.mu.Unlock()
}

// disconnectAll leaves rooms without waiting (Disconnect may block on a room
// the SFU has already deleted).
func disconnectAll(rooms map[string]*lksdk.Room) {
	for _, r := range rooms {
		go r.Disconnect()
	}
}

// Run produces PTT recordings for ended segments until ctx is cancelled, and
// fails recordings left PROCESSING by an earlier process.
func (m *Manager) Run(ctx context.Context) {
	if n, err := m.store.R().Recordings.FailStaleProcessing(ctx, time.Now().Add(-10*time.Minute),
		"Recording was interrupted (server restart)."); err == nil && n > 0 {
		m.log.Warn("recorder: marked interrupted recordings as failed", slog.Int64("count", n))
	}
	t := time.NewTicker(m.set.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			m.finishAll()
			return
		case <-t.C:
			m.mu.Lock()
			recs := make([]*meetingRec, 0, len(m.recs))
			for _, r := range m.recs {
				recs = append(recs, r)
			}
			m.mu.Unlock()
			for _, r := range recs {
				r.mu.Lock()
				fin := r.finished
				r.mu.Unlock()
				if !fin {
					m.processSegments(ctx, r, time.Now().Add(-m.set.SegmentDelay))
				}
			}
		}
	}
}

// finishAll is used at shutdown: PTT segments already ended are still produced;
// complete recordings of meetings that are still LIVE stay PROCESSING and are
// marked failed by the next start (their audio is lost with the process).
func (m *Manager) finishAll() {
	m.mu.Lock()
	recs := make([]*meetingRec, 0, len(m.recs))
	for _, r := range m.recs {
		recs = append(recs, r)
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, r := range recs {
		m.processSegments(ctx, r, time.Now())
		r.mu.Lock()
		for _, room := range r.rooms {
			go room.Disconnect()
		}
		r.rooms = map[string]*lksdk.Room{}
		r.mu.Unlock()
	}
}

// Active reports how many meetings are being recorded.
func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.recs)
}

func (rec *meetingRec) tracksOf(room, identity string) [][]Packet {
	rec.mu.Lock()
	ts := append([]*track(nil), rec.tracks...)
	rec.mu.Unlock()
	var out [][]Packet
	for _, t := range ts {
		if t.room == room && (identity == "" || t.identity == identity) {
			out = append(out, t.snapshot())
		}
	}
	return out
}

func flatten(groups [][]Packet) []Packet {
	var out []Packet
	for _, g := range groups {
		out = append(out, g...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

func (m *Manager) processSegments(ctx context.Context, rec *meetingRec, endedBefore time.Time) {
	rec.segMu.Lock()
	defer rec.segMu.Unlock()
	segs, err := m.store.R().Recordings.UnrecordedPTTSegments(ctx, rec.meeting.ID, rec.started, endedBefore)
	if err != nil {
		m.log.Warn("recorder: list PTT segments", slog.Any("error", err))
		return
	}
	for _, s := range segs {
		m.producePTT(ctx, rec, s)
	}
}

// producePTT writes one PTT recording: Host + this User only.
func (m *Manager) producePTT(ctx context.Context, rec *meetingRec, s repository.RecordablePTTSegment) {
	id := uuid.New()
	uid, eid := s.UserID, s.EventID
	granted, ended := s.GrantedAt, s.EndedAt
	ok, err := m.store.R().Recordings.CreateProcessing(ctx, repository.NewRecording{
		ID: id, AdminID: s.AdminID, MeetingID: s.MeetingID, Type: "PTT", UserID: &uid, PTTEventID: &eid,
		StartedAt: &granted, EndedAt: &ended,
	})
	if err != nil || !ok {
		if err != nil {
			m.log.Error("recorder: create PTT recording row", slog.Any("error", err))
		}
		return
	}
	from, to := granted.Add(-m.set.HostPad), ended.Add(m.set.HostPad)
	// The User's audio strictly inside the server lease (ADR-0005), nothing else.
	var user []Packet
	for _, p := range flatten(rec.tracksOf(rec.meeting.TalkRoom, s.Identity)) {
		if !p.At.Before(granted) && !p.At.After(ended) {
			user = append(user, p)
		}
	}
	if len(user) == 0 {
		reason := "No audio was received from the User during this PTT segment."
		if rec.started.After(granted) {
			reason = "The recorder was not yet connected when this PTT segment started."
		}
		m.fail(ctx, id, reason)
		return
	}
	host := flatten(rec.tracksOf(rec.meeting.ListenRoom, ""))
	key := recordingname.StorageKey(recordingname.Info{ID: id, Type: "PTT", PublicAdminID: m.adminPublicID(ctx, rec),
		PublicUserID: m.userPublicID(ctx, s.AdminID, s.UserID), MeetingStartedAt: rec.meeting.StartedAt, StartedAt: granted},
		m.set.Location, ".ogg")
	m.produce(ctx, id, key, [][]Packet{host, user}, from, to, &ended)
}

// produceComplete writes the COMPLETE recording: the Host and every User.
func (m *Manager) produceComplete(ctx context.Context, rec *meetingRec) {
	id, err := m.store.R().Recordings.ProcessingComplete(ctx, rec.meeting.ID)
	if err != nil {
		m.log.Warn("recorder: no processing complete recording", slog.String("meeting", rec.meeting.ID.String()), slog.Any("error", err))
		return
	}
	end := time.Now()
	if mt, err := m.store.R().Meetings.Get(ctx, nil, rec.meeting.ID); err == nil && mt.EndedAt != nil {
		end = *mt.EndedAt
	}
	from := rec.meeting.StartedAt
	if rec.started.After(from) {
		from = rec.started // audio before the recorder joined does not exist
	}
	var inputs [][]Packet
	if host := flatten(rec.tracksOf(rec.meeting.ListenRoom, "")); len(host) > 0 {
		inputs = append(inputs, host)
	}
	// One input per User identity (several tracks of one session are merged).
	byIdent := map[string][]Packet{}
	for _, t := range func() []*track { rec.mu.Lock(); defer rec.mu.Unlock(); return append([]*track(nil), rec.tracks...) }() {
		if t.room == rec.meeting.TalkRoom && strings.HasPrefix(t.identity, "user:") {
			byIdent[t.identity] = append(byIdent[t.identity], t.snapshot()...)
		}
	}
	for _, p := range byIdent {
		inputs = append(inputs, p)
	}
	if len(inputs) == 0 {
		m.fail(ctx, id, "No audio was captured in this meeting.")
		return
	}
	key := recordingname.StorageKey(recordingname.Info{ID: id, Type: "COMPLETE", PublicAdminID: m.adminPublicID(ctx, rec),
		MeetingStartedAt: rec.meeting.StartedAt}, m.set.Location, ".ogg")
	m.produce(ctx, id, key, inputs, from, end.Add(m.set.HostPad), &end)
}

// produce builds aligned timelines, mixes them, stores the file and finishes
// the row. Any failure leaves an explicit FAILED status (never a wrong file).
func (m *Manager) produce(ctx context.Context, id uuid.UUID, key string, sources [][]Packet, from, to time.Time, ended *time.Time) {
	dir, err := os.MkdirTemp("", "vm-rec-*")
	if err != nil {
		m.fail(ctx, id, "Could not create a temporary directory.")
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()

	var inputs []string
	for i, src := range sources {
		p := filepath.Join(dir, fmt.Sprintf("in%d.ogg", i))
		f, err := os.Create(p)
		if err != nil {
			m.fail(ctx, id, "Could not write temporary audio.")
			return
		}
		_, werr := WriteOgg(f, src, from, to)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			m.log.Error("recorder: write timeline", slog.Any("error", werr), slog.Any("close", cerr))
			m.fail(ctx, id, "Could not assemble the audio.")
			return
		}
		inputs = append(inputs, p)
	}
	out := filepath.Join(dir, "out.ogg")
	if err := m.mixer.Mix(ctx, inputs, out); err != nil {
		m.log.Error("recorder: mix", slog.String("recording", id.String()), slog.Any("error", err))
		m.fail(ctx, id, "Mixing the audio failed.")
		return
	}
	f, err := os.Open(out)
	if err != nil {
		m.fail(ctx, id, "Mixed audio is missing.")
		return
	}
	st, _ := f.Stat()
	err = m.objects.Put(ctx, key, f, storage.PutOptions{ContentType: "audio/ogg"})
	_ = f.Close()
	if err != nil {
		m.log.Error("recorder: store", slog.String("recording", id.String()), slog.Any("error", err))
		m.fail(ctx, id, "Storing the recording failed.")
		return
	}
	size, dur, ct := st.Size(), to.Sub(from).Milliseconds(), "audio/ogg"
	if err := m.store.R().Recordings.Finish(ctx, id, repository.RecordingResult{
		Status: "COMPLETED", StorageKey: &key, ContentType: &ct, DurationMs: &dur, SizeBytes: &size, EndedAt: ended,
	}); err != nil {
		m.log.Error("recorder: finish recording", slog.String("recording", id.String()), slog.Any("error", err))
		return
	}
	m.log.Info("recorder: recording stored", slog.String("recording", id.String()), slog.String("key", key),
		slog.Int64("bytes", size), slog.Int64("duration_ms", dur))
}

func (m *Manager) fail(ctx context.Context, id uuid.UUID, reason string) {
	if err := m.store.R().Recordings.Finish(ctx, id, repository.RecordingResult{Status: "FAILED", FailureReason: &reason}); err != nil {
		m.log.Error("recorder: mark failed", slog.String("recording", id.String()), slog.Any("error", err))
	}
	m.log.Warn("recorder: recording failed", slog.String("recording", id.String()), slog.String("reason", reason))
}

// adminPublicID returns the owning Admin's sign-in User ID (ADM…) for readable
// names; looked up once per meeting. "" (fallback name) if unavailable.
func (m *Manager) adminPublicID(ctx context.Context, rec *meetingRec) string {
	rec.mu.Lock()
	cached := rec.adminPub
	rec.mu.Unlock()
	if cached != "" {
		return cached
	}
	a, err := m.store.R().Admins.GetByID(ctx, rec.meeting.AdminID)
	if err != nil || a.PublicAdminID == nil {
		return ""
	}
	rec.mu.Lock()
	rec.adminPub = *a.PublicAdminID
	rec.mu.Unlock()
	return *a.PublicAdminID
}

// userPublicID returns a User's public User ID (USR…), "" if unavailable.
func (m *Manager) userPublicID(ctx context.Context, adminID, userID uuid.UUID) string {
	u, err := m.store.R().Users.Get(ctx, authorization.Tenant(adminID), userID)
	if err != nil {
		return ""
	}
	return u.PublicUserID
}
