# Environment setup: DEV, UAT and PROD

Status (2026-11-14):
- **DEV** is set up and tested on this Windows PC.
- **UAT** and **PROD** are prepared but **unverified**: no hosts, databases, buckets or domains exist
  yet. Commands marked **(tested)** were run successfully on this PC; all others are unverified.

## 1. Architecture

There are exactly three environments. `APP_ENV` must be `dev`, `uat` or `prod`. Any other value,
including the old `local`, `development` and `production`, stops the backend at startup.

| | DEV | UAT | PROD |
|---|---|---|---|
| Backend | this PC: Docker (default) or native `go run` | UAT host, `deploy/uat` | production host, `deploy/prod` |
| PostgreSQL | DEV cloud database (Neon `meet`) | dedicated UAT cloud database | dedicated PROD cloud database |
| Redis | container (`deploy/dev`), `127.0.0.1:56380` | private container in `deploy/uat` (or managed TLS Redis) | private container in `deploy/prod` (or managed TLS Redis) |
| LiveKit | container (`deploy/dev`), `ws://localhost:57880` | UAT LiveKit server (`wss://`) | PROD LiveKit server (`wss://`) |
| Recording storage | **local disk `D:\MeetingApplication\Recordings`** | **AWS S3 only**, prefix `uat/...` | **AWS S3 only**, prefix `prod/...` |
| Admin Dashboard | `config/dev.json` → `http://localhost:58080` | `config/uat.json` (placeholder) | `config/prod.json` (placeholder) |
| User App | `config/dev.json` / `dev-android-emulator.json` | `config/uat.json` (placeholder) | `config/prod.json` (placeholder) |
| Env file | `.env.dev` | `.env.uat` (on the UAT host) | `.env.prod` (on the PROD host) |
| Migrations | `scripts/dev/migrate.ps1 up` | `scripts/uat/deploy.sh --migrate` (typed confirmation) | `scripts/prod/deploy.sh --migrate` (two typed confirmations) |

## 2. Safety rules enforced by the backend at startup

All configuration is read and validated in one place, `backend/internal/config`. Every problem is
reported together and the process refuses to start. There are no silent defaults for the
environment or the storage provider. Credentials are never logged; the startup log shows only
`env`, the database host and name, the Redis address, the LiveKit URL and the storage provider.

| Rule | dev | uat | prod |
|---|---|---|---|
| `STORAGE_PROVIDER` required and must be | `local` | `s3` | `s3` |
| `LOCAL_RECORDING_PATH` | required, absolute | must be empty | must be empty |
| `S3_BUCKET`, `S3_PREFIX`, `S3_ENDPOINT` | must be empty (no S3 in dev) | bucket required | bucket required |
| `S3_PREFIX` | — | must start with `uat/` | must start with `prod/` |
| `AWS_REGION` | — | required | required |
| `DATABASE_EXPECTED_NAME` (compared with `current_database()` on connect) | optional | required | required |
| Database host | any | not localhost | not localhost |
| `sslmode=disable` | allowed | rejected | rejected |
| `REDIS_PASSWORD` | optional | required | required |
| `CHANGE_ME` placeholders in secrets, URLs or the consent notice | allowed | rejected | rejected |
| `https`/`wss` for URLs, CORS and LiveKit; no `localhost` | — | recommended | required |
| `LOG_LEVEL=debug` | allowed | allowed | rejected |
| `LOG_FORMAT` | any | any | `json` |
| Renamed settings (`STORAGE_DRIVER`, `STORAGE_LOCAL_ROOT`, `STORAGE_S3_*`, `RECORDING_URL_TTL`) | rejected with a rename hint | same | same |

Check an env file without starting the server **(tested)**:

```powershell
cd backend
go run ./cmd/api --env-file ../.env.dev --check-config
```

## 3. Variables

Full, commented templates: [`.env.dev.example`](../../.env.dev.example),
[`.env.uat.example`](../../.env.uat.example), [`.env.prod.example`](../../.env.prod.example).
The real files `.env.dev`, `.env.uat` and `.env.prod` are git-ignored and excluded from Docker
build contexts.

| Group | Variables |
|---|---|
| Application | `APP_ENV`, `PUBLIC_BASE_URL`, `ADMIN_DASHBOARD_URL`, `APK_DOWNLOAD_URL` |
| HTTP / CORS | `API_HTTP_ADDR`, `API_HOST_PORT`, `API_CORS_ALLOWED_ORIGINS`, `TRUSTED_PROXIES` |
| Logging | `LOG_LEVEL` (debug/info/warn/error), `LOG_FORMAT` (text/json) |
| PostgreSQL | `DATABASE_URL`, `DATABASE_EXPECTED_NAME`, `DATABASE_MAX_CONNS`, `DATABASE_MIN_CONNS`, `DATABASE_CONNECT_TIMEOUT` |
| Redis | `REDIS_ADDR`, `REDIS_PASSWORD`, `REDIS_DB`, `REDIS_KEY_PREFIX`, `REDIS_TLS`, `REDIS_DIAL_TIMEOUT` |
| LiveKit | `LIVEKIT_URL` (sent to clients), `LIVEKIT_API_URL` (server-to-server), `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`, `LIVEKIT_TOKEN_TTL` |
| Recording storage | `STORAGE_PROVIDER`, `LOCAL_RECORDING_PATH`, `AWS_REGION`, `S3_BUCKET`, `S3_PREFIX`, `S3_KMS_KEY_ID`, `S3_ENDPOINT`, `S3_FORCE_PATH_STYLE`, `RECORDING_PLAYBACK_URL_TTL`, `RECORDING_DOWNLOAD_URL_TTL` |
| Authentication / sessions | `JWT_SIGNING_KEY`, `ACCESS_TOKEN_TTL`, `ADMIN_REFRESH_TTL`, `USER_REFRESH_TTL`, `INVITATION_TTL`, `PASSWORD_RESET_TTL`, `EMAIL_CHANGE_TTL`, `ADMIN_REFRESH_COOKIE_SECURE` |
| Rate limiting | `LOGIN_RATE_LIMIT`, `LOGIN_IP_RATE_LIMIT`, `LOGIN_RATE_WINDOW`, `PTT_START_LIMIT`, `PTT_START_WINDOW` |
| SMTP | `SMTP_HOST`, `SMTP_PORT`, `SMTP_FROM`, `SMTP_USERNAME`, `SMTP_PASSWORD` |
| Recording | `RECORDING_ENABLED` (default true: every meeting is recorded automatically), `FFMPEG_PATH` (default `ffmpeg`; included in the backend image), `RECORDING_TIME_ZONE` (default `Asia/Kolkata`; used in readable recording names) |
| Meetings / PTT | `MEETING_MAX_PARTICIPANTS`, `MEETING_RECONCILE_INTERVAL`, `PTT_*`, `RECORDING_CONSENT_NOTICE` (legal blocker L-1) |
| Retention | `RETENTION_MIN_DAYS`, `RETENTION_MAX_DAYS` |
| Tests (DEV only) | `TEST_DATABASE_URL`, `ALLOW_REMOTE_TEST_DB` |

AWS credentials are **not** application settings. The AWS SDK default chain supplies them: an IAM
role on the host (preferred), or `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY` from the host's secret
store. They never go into Flutter builds or committed files.

## 4. DEV setup (Windows)

Required software (versions on this PC): Docker Desktop 29.5, Go 1.26, Flutter 3.41 (Dart 3),
Android SDK for APK builds. No local PostgreSQL is needed.

1. Copy `.env.dev.example` to `.env.dev` and fill in the DEV values. The DEV cloud database URL
   and `DATABASE_EXPECTED_NAME` must match each other.
2. Start the stack **(tested)**:
   ```powershell
   .\scripts\dev\start.ps1              # Redis + LiveKit + backend container -> http://localhost:58080
   .\scripts\dev\start.ps1 -Native      # backend via `go run` on Windows (writes D:\MeetingApplication\Recordings directly)
   .\scripts\dev\start.ps1 -Recording   # + LiveKit Egress
   .\scripts\dev\stop.ps1               # stops containers; keeps all data (never `down -v`)
   ```
3. Migrations (DEV only) **(tested: `version`)**:
   ```powershell
   .\scripts\dev\migrate.ps1            # shows target database and version (read-only)
   .\scripts\dev\migrate.ps1 up         # applies pending migrations to the DEV database
   ```
4. Apps:
   ```powershell
   .\scripts\dev\build-admin.ps1 -Run                  # Admin Dashboard on http://localhost:58100
   .\scripts\dev\build-user-app.ps1 -Target web -Run   # User App on http://localhost:58200
   .\scripts\dev\build-user-app.ps1 -Target apk        # debug APK for the Android emulator (not installed)
   .\scripts\dev\build-backend.ps1                     # gofmt, vet, tests, config check, Docker image
   ```

### DEV recording storage

| Backend mode | Path used by the backend | Physical location |
|---|---|---|
| Docker (`deploy/dev`) | `LOCAL_RECORDING_PATH=/app/data/recordings` | bind mount `D:/MeetingApplication/Recordings:/app/data/recordings` |
| Native Windows | `LOCAL_RECORDING_PATH=D:/MeetingApplication/Recordings` | the same folder |

- The backend creates `complete/` and `ptt/` inside the folder, and checks at startup that it can
  write there. `start.ps1` creates the folder if it is missing.
- Nothing ever deletes or moves existing recordings. Recording metadata stays in the DEV database.
- **(tested)** A file written in a container as the backend's runtime user (UID 65532) at
  `/app/data/recordings` appears in `D:\MeetingApplication\Recordings`.
- **(tested 2026-11-16)** Real meeting recordings: PTT and complete files are produced automatically
  and land in this folder (`ptt/` and `complete/`); see ADR-0008.

## 5. UAT and PROD setup (unverified)

You must provide:
- the host;
- the dedicated cloud PostgreSQL database;
- the LiveKit server (`wss://`);
- the S3 bucket, ideally one per environment;
- an IAM role with S3 access limited to the bucket and prefix;
- an SMTP account;
- a TLS reverse proxy;
- the domains;
- the approved consent text (blocker L-1).

Then follow [docs/deployment/DEPLOYMENT.md](../deployment/DEPLOYMENT.md).

## 6. Flutter environments

Each app has `config/<env>.json`, which holds public values only (`APP_ENV`, `API_BASE_URL`). It is
passed with `--dart-define-from-file`. Without it, `APP_ENV` is empty and the app shows its startup
configuration page instead of running.

The app rejects:
- a missing or unknown `APP_ENV`;
- placeholder URLs (`*.invalid`, `CHANGE_ME`);
- in UAT and PROD, any non-https URL or a local or LAN host (`localhost`, `10.0.2.2`, private IP ranges).

DEV and UAT builds show a small corner badge; PROD shows none. The UAT and PROD URLs are
placeholders until the domains exist; the build scripts refuse them.

| App / target | DEV | UAT | PROD |
|---|---|---|---|
| Admin web | `flutter build web --release --dart-define-from-file=config/dev.json` **(tested)** | `... config/uat.json` | `... config/prod.json` |
| User App web | `flutter build web --release --dart-define-from-file=config/dev.json` **(tested)** | `... config/uat.json` | `... config/prod.json` |
| User App Android | `flutter build apk --debug --dart-define-from-file=config/dev-android-emulator.json` **(tested)** | `flutter build apk --release --dart-define-from-file=config/uat.json` | `flutter build apk --release --dart-define-from-file=config/prod.json` |
| User App iOS (macOS only) | `flutter build ios --dart-define-from-file=config/dev.json` | `flutter build ipa --dart-define-from-file=config/uat.json` | `flutter build ipa --dart-define-from-file=config/prod.json` |

**Decision: one application ID per app, not per environment.** Android App Links and iOS Universal
Links are bound to the package or bundle ID, so separate IDs would need separate link
registrations. The environment is identified by its config file and the in-app badge instead. If
side-by-side installs of DEV and UAT are needed later, add Android `productFlavors` and iOS schemes
with matching link registrations.

## 7. Migrations

The API never migrates by itself; it refuses to start when the schema is older than the code. The
`migrate` command:
- requires `--env`, which must equal `APP_ENV` in the loaded configuration;
- prints the environment, the database host and name, and the current and latest versions before
  any change;
- for UAT and PROD, requires `--confirm-database <name>` for `up`, `down` and `force`;
- never offers `down` for PROD.

Docker equivalent:

```bash
docker compose -f deploy/<env>/docker-compose.yml --env-file .env.<env> --profile migrate run --rm migrate version
```

## 8. Troubleshooting

| Message | Fix |
|---|---|
| `APP_ENV "local" is no longer supported` | set `APP_ENV=dev` (or `uat`/`prod`) |
| `STORAGE_DRIVER was renamed to STORAGE_PROVIDER` | update the env file with the new names (section 3) |
| `APP_ENV=uat requires STORAGE_PROVIDER=s3` | UAT and PROD never use local storage |
| `S3_BUCKET is set but APP_ENV=dev stores recordings locally` | remove S3 settings from `.env.dev` |
| `connected to database "x" but DATABASE_EXPECTED_NAME is "y"` | the URL points to another environment's database; fix `DATABASE_URL` |
| `recording storage directory ... is not writable` | check that `D:\MeetingApplication\Recordings` exists and Docker Desktop file sharing includes drive D: |
| Meeting starts but Host/User stay "not connected" (no audio, the User App rejoins every ~30 s) | LiveKit advertises an old LAN IP (`LIVEKIT_NODE_IP`) after the PC changed network. `scriptsdevstart.ps1` now detects the current IP on every start and recreates LiveKit; or run it again after switching Wi-Fi |
| App shows its "Configuration problem" page | build with `--dart-define-from-file=config/<env>.json` |
| Backend container `unhealthy` | `docker compose -f deploy/dev/docker-compose.yml --env-file .env.dev logs backend` |
