> **Superseded for environment setup (2026-11-14):** see [docs/environment/ENVIRONMENT_SETUP.md](../environment/ENVIRONMENT_SETUP.md). Commands below that use `.env`, `APP_ENV=local` or the root `docker-compose.yml` are historical.

# Local development setup

Tested on Windows 11 with Docker Desktop. All commands run from the repository root unless noted.

## 1. Prerequisites

| Tool | Version used | Notes |
|---|---|---|
| Docker Desktop + Compose | 29.x / v5.x | Allocate ≥ 8 GB RAM if running Egress |
| Go | 1.26 | |
| Flutter | 3.41 (Dart 3.11) | `flutter doctor` |
| Android SDK | 36 | Run `flutter doctor --android-licenses` once |
| Chrome | any current | Flutter Web target |

Not required on the host: `psql`, `redis-cli`, `migrate`, `livekit-cli` — use the Docker commands
below.

## 2. Configure environment

```bash
cp .env.example .env
```

Replace every `CHANGE_ME_*` value. Generate secrets with `openssl rand -base64 48`.
`LIVEKIT_API_SECRET` must be at least 32 characters. Keep the `DATABASE_URL` password in sync with
`POSTGRES_PASSWORD`. `.env` is gitignored — never commit it.

## 3. Ports

All host ports are non-default to avoid clashing with other local stacks.

| Service | Host port | Bound to |
|---|---|---|
| Backend API | 58080 | 127.0.0.1 |
| PostgreSQL | 55433 | 127.0.0.1 |
| Redis | 56380 | 127.0.0.1 |
| LiveKit HTTP/WS | 57880 | all interfaces |
| LiveKit RTC TCP | 57881 | all interfaces |
| LiveKit RTC UDP (single-port mux) | 57882/udp | all interfaces |
| Mailpit UI / SMTP | 58025 / 58125 | 127.0.0.1 |
| Admin Dashboard (flutter run) | 58100 | — |
| User App web (flutter run) | 58200 | — |

## 4. Start infrastructure

```bash
docker compose up -d                       # postgres, redis, livekit, mailpit
docker compose ps                          # all should be running / healthy
docker compose --profile recording up -d   # optional: LiveKit Egress (heavy)
```

Useful commands:

```bash
docker compose exec postgres psql -U voicemeeting -d voicemeeting
docker compose exec redis redis-cli          # auth is preconfigured via REDISCLI_AUTH
docker compose logs -f livekit
```

To test LiveKit from a physical Android device, set `LIVEKIT_NODE_IP` in `.env` to this machine's LAN
IP and `docker compose up -d livekit`.

## 5. Apply database migrations

Migrations are embedded in the `migrate` binary (`backend/migrations/*.sql`).

```bash
cd backend
go run ./cmd/migrate --env-file ../.env up            # apply all pending
go run ./cmd/migrate --env-file ../.env version       # show current version
go run ./cmd/migrate --env-file ../.env down -steps 1 # roll back one (refused in production)
```

In Docker: `docker compose --profile app run --rm --entrypoint /app/migrate backend up`.

## 5a. Create the first Super Admin

There is no public registration. The first Super Admin is created once with `cmd/bootstrap`, which
refuses to run if any Super Admin already exists (pending, active or deactivated; concurrent runs
are serialised).

**Default: invitation (no password passes through the operator).** The account is created in
`PENDING_INVITATION` without a password; a single-use link (valid `INVITATION_TTL`, default 72 h)
is emailed via the configured SMTP to the owner, who chooses the password at
`ADMIN_DASHBOARD_URL/accept-invitation`. Only a hash of the link token is stored; the command never
prints it.

```bash
cd backend
go run ./cmd/bootstrap --env-file ../.env --username platform.superadmin --display-name "Platform Owner" --email owner@example.test
# email failed or link expired (account still pending): revoke the old link and send a new one
go run ./cmd/bootstrap --env-file ../.env --resend --username platform.superadmin --email owner@example.test
```

Legacy alternative: `--temporary-password` reads a temporary password from
`BOOTSTRAP_SUPER_ADMIN_PASSWORD` or stdin; it must be changed at first login.

Emails (invitations, password resets, retention notices) are delivered to Mailpit in development:
<http://localhost:58025>.

## 6. Run the backend

On the host (fast iteration):

```bash
cd backend
go run ./cmd/api --env-file ../.env
```

Or in Docker:

```bash
docker compose --profile app up -d --build backend
```

Verify:

```bash
curl http://localhost:58080/livez
curl http://localhost:58080/readyz      # checks postgres + redis
```

## 7. Backend tests

```bash
cd backend
go vet ./...
golangci-lint run ./...
go test ./...                                          # unit tests
go test -tags=integration -count=1 ./tests/integration/...   # needs the Docker stack
```

Integration tests create a throwaway database (`vmtest_*`), apply all migrations, and drop it
afterwards, so they never touch your development data.

The race detector needs cgo. On Windows without a C toolchain, run it in a Linux container:

```bash
docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=1 golang:1.26 go test -race ./...
```

(Git Bash on Windows: prefix with `MSYS_NO_PATHCONV=1`.)

## 8. Flutter apps

Configuration is passed with `--dart-define`; nothing is hardcoded.

```bash
cd admin-dashboard
flutter pub get
flutter run -d chrome --web-port 58100 \
  --dart-define=API_BASE_URL=http://localhost:58080 --dart-define=APP_ENV=local

cd ../user-app
flutter pub get
flutter run -d chrome --web-port 58200 \
  --dart-define=API_BASE_URL=http://localhost:58080 --dart-define=APP_ENV=local
```

Android emulator (User App with meeting audio): forward the API and the LiveKit signalling port
into the emulator, so the same `localhost` URLs work there, and advertise this machine's LAN IP
for media (`LIVEKIT_NODE_IP` in `.env`, then `docker compose up -d livekit`; LiveKit listens on the
same RTC ports it publishes, 57881/tcp and 57882/udp):

```bash
adb reverse tcp:58080 tcp:58080
adb reverse tcp:57880 tcp:57880
cd user-app && flutter build apk --debug --dart-define=API_BASE_URL=http://localhost:58080 --dart-define=APP_ENV=local
adb install -r build/app/outputs/flutter-apk/app-debug.apk
```

Debug builds only allow plain HTTP (`android/app/src/debug/AndroidManifest.xml`); release builds
require HTTPS. A Host for testing without the dashboard: `poc/hostbot` (`seed` creates a test
Admin/User in a fresh database; `host` starts a meeting, plays a tone, prints the audio received
from Users and accepts `mute`, `muteall`, `unmuteall`, `end`).

Tests and analysis (each app):

```bash
flutter analyze
flutter test
```

The Phase 1 landing page performs a live readiness check against the backend, which also verifies
CORS from the browser origin.

## 9. Reset local data

```bash
docker compose down -v      # removes postgres-data and redis-data volumes
```

## 8. Hosted database and real SMTP (optional)

- `DATABASE_URL` may point at a hosted PostgreSQL (e.g. Neon). Use the **direct** endpoint (not the
  pooler) and **quote** URLs containing `&`. Apply migrations with `go run ./cmd/migrate up`.
- Integration tests and `admin-dashboard/tool/run-live-test.sh` create and drop databases, so they
  use `LOCAL_DATABASE_URL` (local Docker) and refuse non-local hosts.
- The Compose backend container uses `CONTAINER_DATABASE_URL` / `SMTP_CONTAINER_HOST` /
  `SMTP_CONTAINER_PORT` when set, otherwise the local postgres service and Mailpit.
- Real SMTP (e.g. Gmail app password on port 587) requires `SMTP_USERNAME`/`SMTP_PASSWORD`; the
  mailer upgrades to STARTTLS and never sends credentials unencrypted. Test runs always use Mailpit.
