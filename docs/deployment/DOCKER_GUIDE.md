# Docker guide

One backend image (`backend/Dockerfile`) is used for all environments.
- **Build:** multi-stage, producing a distroless runtime that runs as non-root user 65532.
- **Contents:** `/app/api`, `/app/migrate`, `/app/bootstrap`.
- **Health check:** the image runs `/app/api -healthcheck`, which probes `/readyz`.
- **Build context:** `backend/.dockerignore` excludes env files, tests and local data, so no secret
  enters an image.

## Compose files

| File | Services | Recording storage | Published ports |
|---|---|---|---|
| `deploy/dev/docker-compose.yml` | redis, livekit, backend (`app`), egress (`recording`), livekit-bench (`bench`), migrate (`migrate`) | bind mount `D:/MeetingApplication/Recordings:/app/data/recordings` | backend and Redis on 127.0.0.1 only; LiveKit on all interfaces (phones on the LAN) |
| `deploy/uat/docker-compose.yml` | redis, backend, migrate (`migrate`) | **none** (AWS S3) | backend on 127.0.0.1:8080 (behind the TLS proxy); Redis unpublished |
| `deploy/prod/docker-compose.yml` | redis, backend, migrate (`migrate`) | **none** (AWS S3) | as UAT; `restart: always`, `LOG_FORMAT=json` |

The root `docker-compose.yml` only includes `deploy/dev` (kept for convenience).

Not included on purpose:
- **PostgreSQL:** every environment uses a managed cloud database.
- **Mailpit:** SMTP is used directly.
- **MinIO:** UAT and PROD use AWS S3.
- **LiveKit in UAT/PROD:** dedicated LiveKit servers are configured by URL.
- **Egress in UAT/PROD:** to be added with the recording pipeline (Phase 7).

The DEV project name stays `voicemeeting`, so the existing Redis volume `voicemeeting_redis-data`
is reused.

## Commands

```powershell
# DEV (tested)
.\scripts\dev\start.ps1
.\scripts\dev\stop.ps1
docker compose -f deploy/dev/docker-compose.yml --env-file .env.dev ps
docker compose -f deploy/dev/docker-compose.yml --env-file .env.dev logs -f backend
docker compose -f deploy/dev/docker-compose.yml --env-file .env.dev --profile migrate run --rm migrate version
```

```bash
# Validate a Compose file without starting anything (tested for all three; UAT/PROD with a copy of the template)
docker compose -f deploy/uat/docker-compose.yml --env-file .env.uat config --quiet
```

Never run `docker compose down -v` or `docker volume rm` on these stacks: the volumes hold Redis
data. Recordings live on the D: drive (DEV) or in S3 (UAT/PROD), never in a Docker volume.
