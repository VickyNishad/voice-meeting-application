// Package app is the composition root: it wires configuration, infrastructure
// and services. Shared by cmd/api, cmd/bootstrap and API integration tests so
// tests exercise the production wiring.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/guard"
	"voicemeetingplatform/backend/internal/handler"
	"voicemeetingplatform/backend/internal/livekit"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/realtime"
	"voicemeetingplatform/backend/internal/recorder"
	"voicemeetingplatform/backend/internal/recordingname"
	"voicemeetingplatform/backend/internal/redisclient"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/server"
	"voicemeetingplatform/backend/internal/service"
	"voicemeetingplatform/backend/internal/storage"
)

// Overrides replace infrastructure in tests. Nil fields use production defaults.
type Overrides struct {
	Mailer       mailer.Mailer
	Objects      storage.RecordingStorage
	Argon2Params *auth.Argon2Params
	// LiveKit replaces the SFU client (fake in tests). Minter and Webhooks default to the real client.
	LiveKit  livekit.RoomAPI
	Minter   service.TokenMinter
	Webhooks handler.WebhookVerifier
	// DisableGuard skips the in-room lease guard (tests without a real SFU).
	DisableGuard bool
	// DisableRecorder skips the meeting recorder (tests without a real SFU).
	DisableRecorder bool
	// EventsPingInterval overrides the meeting event stream ping (and session
	// re-check) interval; zero uses the default (25 s).
	EventsPingInterval time.Duration
}

// maxEventStreamsPerUser bounds concurrent meeting event streams per User and instance.
const maxEventStreamsPerUser = 3

// App holds wired components.
type App struct {
	Services *service.Services
	Handler  http.Handler
	guard    *guard.Manager
	recorder *recorder.Manager
	events   *realtime.Broker
	cfg      *config.Config
	log      *slog.Logger
}

// New wires the application.
func New(cfg *config.Config, pool *pgxpool.Pool, rdb *redis.Client, log *slog.Logger, o Overrides) (*App, error) {
	tokens, err := auth.NewTokenIssuer(cfg.Auth.JWTSigningKey, "voicemeeting", cfg.Auth.AccessTokenTTL)
	if err != nil {
		return nil, err
	}
	params := auth.DefaultArgon2Params
	if o.Argon2Params != nil {
		params = *o.Argon2Params
	}
	m := o.Mailer
	if m == nil {
		m = mailer.NewSMTP(mailer.SMTPConfig{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, From: cfg.SMTP.From,
			Username: cfg.SMTP.Username, Password: cfg.SMTP.Password})
	}
	objs := o.Objects
	if objs == nil {
		// Provider is validated against APP_ENV (config); no fallback between providers.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		objs, err = storage.New(ctx, cfg.Storage.StorageConfig())
		cancel()
		if err != nil {
			return nil, fmt.Errorf("recording storage (%s): %w", cfg.Storage.Provider, err)
		}
		log.Info("recording storage ready", slog.String("driver", objs.Name()))
	}

	deps := &service.Deps{
		Store:  repository.NewStore(pool),
		Hasher: auth.NewPasswordHasher(params),
		Tokens: tokens,
		// Deny-list entries must outlive any access token issued before revocation.
		Denylist: redisclient.NewSessionDenylist(rdb, cfg.Redis.KeyPrefix, cfg.Auth.AccessTokenTTL+time.Minute),
		Limiter:  redisclient.NewRateLimiter(rdb, cfg.Redis.KeyPrefix),
		Mailer:   m,
		Objects:  objs,
		Log:      log,
		Settings: service.Settings{
			PublicBaseURL:     cfg.URLs.PublicBase,
			AdminDashboardURL: cfg.URLs.AdminDashboard,
			AdminRefreshTTL:   cfg.Auth.AdminRefreshTTL,
			UserRefreshTTL:    cfg.Auth.UserRefreshTTL,
			InvitationTTL:     cfg.Auth.InvitationTTL,
			PasswordResetTTL:  cfg.Auth.PasswordResetTTL,
			EmailChangeTTL:    cfg.Auth.EmailChangeTTL,
			LoginLimit:        cfg.Auth.LoginLimit,
			LoginIPLimit:      cfg.Auth.LoginIPLimit,
			LoginWindow:       cfg.Auth.LoginWindow,
			RetentionLimits:   cfg.Retention,
		},
	}
	svc := service.New(deps)

	// ---- LiveKit, meetings and server-enforced PTT (Phase 6) ----
	lkc := livekit.New(cfg.LiveKit.APIURL, cfg.LiveKit.URL, cfg.LiveKit.APIKey, cfg.LiveKit.APISecret)
	var rooms livekit.RoomAPI = lkc
	if o.LiveKit != nil {
		rooms = o.LiveKit
	}
	var minter service.TokenMinter = lkc
	if o.Minter != nil {
		minter = o.Minter
	}
	var hooks handler.WebhookVerifier = lkc
	if o.Webhooks != nil {
		hooks = o.Webhooks
	}
	pttSvc := service.NewPTTService(deps, service.LiveKitPTTPermissions{Rooms: rooms}, service.PTTSettings{
		LeaseTTL: cfg.PTT.LeaseTTL, GrantTimeout: cfg.PTT.GrantTimeout, RevokeTimeout: cfg.PTT.RevokeTimeout,
		StartLimit: cfg.PTT.StartLimit, StartWindow: cfg.PTT.StartWindow, BatchSize: 200}).
		WithLeaseIndex(redisclient.NewLeaseCache(rdb, cfg.Redis.KeyPrefix))
	meetings := service.NewMeetingService(deps, rooms, minter, pttSvc, service.MeetingSettings{
		MaxParticipants: cfg.Meetings.MaxParticipants, TokenTTL: cfg.LiveKit.TokenTTL, ConsentNotice: cfg.Meetings.ConsentNotice})
	svc.Meetings, svc.PTT = meetings, pttSvc
	nameZone := recordingname.Location(cfg.Meetings.RecordingTimeZone)
	recordings := service.NewRecordingService(deps, []byte(cfg.Auth.JWTSigningKey), cfg.Storage.PlaybackURLTTL, cfg.Storage.DownloadURLTTL).
		WithTimeZone(nameZone)
	svc.Recordings = recordings
	deps.SessionsClosed = meetings.DisconnectSessions
	// Meeting event stream (SSE): lifecycle hooks publish on Redis Pub/Sub; every
	// instance fans out to its local streams of the same tenant.
	broker := realtime.NewBroker(rdb, cfg.Redis.KeyPrefix, realtime.NewHub(maxEventStreamsPerUser), log)
	notifier := &realtime.MeetingNotifier{Pub: broker, Log: log,
		Lookup: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
			m, err := deps.Store.R().Meetings.Get(ctx, nil, id)
			if err != nil {
				return uuid.Nil, err
			}
			return m.AdminID, nil
		}}
	hooksStarted, hooksEnded := notifier.Started, notifier.Ended
	var gm *guard.Manager
	var rejoin func(*repository.Meeting)
	if cfg.Meetings.GuardEnabled && !o.DisableGuard {
		gm = guard.New(guardMinter(minter), meetings.OnParticipantSeen, log)
		hooksStarted = func(m *repository.Meeting) { gm.Start(m); notifier.Started(m) }
		hooksEnded = func(id uuid.UUID) { gm.Stop(id); notifier.Ended(id) }
		rejoin = gm.Rejoin
	}
	// Recording starts automatically with every meeting (no consent prompt or
	// button); the informational RECORDING_CONSENT_NOTICE is still shown.
	var rm *recorder.Manager
	if cfg.Meetings.RecordingEnabled && !o.DisableRecorder {
		mixer := recorder.Mixer{FFmpeg: cfg.Meetings.FFmpegPath}
		if err := mixer.Available(); err != nil {
			return nil, err
		}
		rm = recorder.New(guardMinter(minter), deps.Store, objs, mixer, recorder.Settings{Location: nameZone}, log)
		prevStarted, prevEnded, prevRejoin := hooksStarted, hooksEnded, rejoin
		hooksStarted = func(m *repository.Meeting) { rm.Start(m); prevStarted(m) }
		hooksEnded = func(id uuid.UUID) { rm.Stop(id); prevEnded(id) }
		rejoin = func(m *repository.Meeting) {
			rm.Rejoin(m)
			if prevRejoin != nil {
				prevRejoin(m)
			}
		}
	}
	meetings.Hooks = service.MeetingHooks{Started: hooksStarted, Ended: hooksEnded, RoomsRecreated: rejoin}
	events := &handler.MeetingEvents{
		Tickets:  realtime.NewTicketStore(realtime.RedisKV{RDB: rdb}, cfg.Redis.KeyPrefix, realtime.DefaultTicketTTL),
		Broker:   broker,
		Sessions: deps.Denylist,
		Stream:   realtime.StreamSettings{PingInterval: o.EventsPingInterval},
	}

	health := handler.NewHealthHandler(log, 3*time.Second, map[string]handler.Checker{
		"postgres": handler.CheckerFunc(pool.Ping),
		"redis":    handler.CheckerFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
	})
	api := &handler.API{S: svc, Log: log, Cookie: handler.CookieSettings{
		Secure: cfg.Meetings.AdminRefreshCookieSecure, AllowedOrigins: cfg.HTTP.CORSAllowedOrigins}}
	events.API = api
	h := server.NewRouter(server.Deps{
		Log:                log,
		CORSAllowedOrigins: cfg.HTTP.CORSAllowedOrigins,
		TrustedProxies:     cfg.Auth.TrustedProxies,
		Health:             health,
		API:                api,
		Auth:               svc.Auth,
		Meetings:           &handler.Meetings{API: api, M: meetings, PTT: pttSvc, Webhooks: hooks},
		Recordings:         &handler.Recordings{API: api, R: recordings},
		Events:             events,
	})
	return &App{Services: svc, Handler: h, guard: gm, recorder: rm, events: broker, cfg: cfg, log: log}, nil
}

// Run starts the background workers until ctx is cancelled:
//   - PTT lease expiry + revoke outbox (every PTT_WORKER_INTERVAL),
//   - LiveKit reconciliation (every MEETING_RECONCILE_INTERVAL),
//   - the in-room guard for meetings already LIVE at startup.
//
// The meeting event broker subscribes to Redis lazily (first stream) and is
// closed when Run returns.
func (a *App) Run(ctx context.Context) {
	defer a.events.Close()
	m, p := a.Services.Meetings, a.Services.PTT
	// Re-register owned TALK rooms (Redis may have been flushed) — used by the
	// guard and webhook fast path, independent of whether the guard runs here.
	if live, err := m.LiveMeetings(ctx); err == nil {
		for _, mt := range live {
			p.RegisterTalkRoom(ctx, mt.TalkRoom)
		}
	}
	if a.recorder != nil {
		// Meetings already LIVE at startup are recorded from now on.
		if live, err := a.Services.Meetings.LiveMeetings(ctx); err == nil {
			for _, mt := range live {
				a.recorder.Start(mt)
			}
		}
		recDone := make(chan struct{})
		go func() { a.recorder.Run(ctx); close(recDone) }()
		defer func() { <-recDone }()
	}
	if a.guard != nil {
		if live, err := a.Services.Meetings.LiveMeetings(ctx); err == nil {
			for _, mt := range live {
				a.guard.Start(mt)
			}
		}
		defer a.guard.StopAll()
	}
	pt := time.NewTicker(a.cfg.PTT.WorkerInterval)
	rt := time.NewTicker(a.cfg.Meetings.ReconcileInterval)
	defer pt.Stop()
	defer rt.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-pt.C:
			if _, err := p.ExpireLeases(ctx); err != nil {
				a.log.Error("ptt lease expiry failed", slog.Any("error", err))
			}
			if _, err := p.ProcessRevokeOutbox(ctx); err != nil {
				a.log.Warn("ptt revoke outbox incomplete", slog.Any("error", err))
			}
		case <-rt.C:
			if err := m.Reconcile(ctx); err != nil {
				a.log.Warn("livekit reconcile failed", slog.Any("error", err))
			}
		}
	}
}

// guardMinter returns m when it knows a server-side LiveKit URL; otherwise
// (test minters) the client URL is used for the guard as well.
func guardMinter(m service.TokenMinter) guard.Minter {
	if gm, ok := m.(guard.Minter); ok {
		return gm
	}
	return sameURLMinter{m}
}

type sameURLMinter struct{ service.TokenMinter }

func (s sameURLMinter) ServerWSURL() string { return s.WSURL() }
