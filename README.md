# VoiceMeetingPlatform

Voice-only, multi-tenant meeting platform: Admins host meetings for up to 300 Users with
Push-to-Talk, host-only audio routing, server-enforced mute controls, and complete plus per-User
PTT recordings.

| Component | Path | Stack |
|---|---|---|
| Backend API | [`backend/`](backend/) | Go, PostgreSQL (pgx), Redis, LiveKit |
| Admin Dashboard | [`admin-dashboard/`](admin-dashboard/) | Flutter Web, Riverpod, GoRouter |
| User App | [`user-app/`](user-app/) | Flutter Android / iOS / Web |
| Deployment | [`deploy/`](deploy/) (dev, uat, prod), [`scripts/`](scripts/), [`infra/`](infra/) | Docker Compose, LiveKit, Egress |

## Status

Backend, Admin Dashboard and User App are implemented and covered by automated tests on DEV.
Three environments exist: **dev** (this PC, recordings in `D:\MeetingApplication\Recordings`),
**uat** and **prod** (AWS S3 recordings; prepared, not yet deployed). Open blockers: real-device
testing, Firebase push, the recording pipeline and the legal consent text. See
[docs/status/OPEN_BLOCKERS.md](docs/status/OPEN_BLOCKERS.md). Capacity (300 Users) is a design
target and has **not** been validated.

## Quick start (DEV, Windows)

```powershell
Copy-Item .env.dev.example .env.dev      # then replace CHANGE_ME values
.\scripts\dev\start.ps1                  # Redis, LiveKit, backend -> http://localhost:58080
.\scripts\dev\migrate.ps1 up             # DEV database only
.\scripts\dev\build-admin.ps1 -Run       # Admin Dashboard -> http://localhost:58100
.\scripts\dev\build-user-app.ps1 -Target web -Run   # User App -> http://localhost:58200
```

- Environments: [docs/environment/ENVIRONMENT_SETUP.md](docs/environment/ENVIRONMENT_SETUP.md)
- UAT/PROD deployment: [docs/deployment/DEPLOYMENT.md](docs/deployment/DEPLOYMENT.md) · [Docker guide](docs/deployment/DOCKER_GUIDE.md)
- Repository layout: [docs/architecture/PROJECT_STRUCTURE.md](docs/architecture/PROJECT_STRUCTURE.md)

## Documentation

- [Initial architecture assessment](docs/architecture/01-initial-assessment.md)
- [ADR-0001: Initial product decisions](docs/adr/0001-initial-product-decisions.md)
- [ADR-0002: Phase 3 product decisions](docs/adr/0002-phase3-decisions.md)
- [ADR-0003: Audio isolation via split rooms (conditional target)](docs/adr/0003-audio-isolation-split-rooms.md)
- [ADR-0004: Admin profile](docs/adr/0004-admin-profile.md)
- [ADR-0005: Server-enforced Push-to-Talk](docs/adr/0005-server-enforced-ptt.md)
- [ADR-0006: Phase 6 meeting runtime, PTT integration, dashboard sessions](docs/adr/0006-phase6-meeting-runtime.md)
- [E9 audio-routing PoC results](docs/poc/e9-audio-routing-results.md)
- [Capacity benchmark (300 + 1, split rooms)](docs/poc/capacity-benchmark.md)
- [Recording PoC results](docs/poc/recording-results.md)
- [Server-enforced PTT PoC results](docs/poc/ptt-grant-results.md)
- [E1 Egress latency](docs/poc/e1-egress-latency-results.md) · [E2 recorder benchmark](docs/poc/recorder-benchmark.md) · [E6 failure cases](docs/poc/e6-recording-failures-results.md) · [Recorder failover](docs/poc/recorder-failover-results.md) · [Phase 6 latency](docs/poc/phase6-latency.md)
- [Test plan](docs/testing/test-plan.md)
- [Risk register (legal and technical)](docs/risks.md)
- [Data model / ERD](docs/architecture/02-data-model.md)
- [Authentication, authorization and tenant isolation](docs/architecture/03-auth-and-authorization.md)
- [LiveKit integration](docs/architecture/04-livekit-integration.md)
- [Recording design and PoC plan](docs/architecture/05-recording-design-and-poc-plan.md)
- [Business rules register](docs/requirements/business-rules.md)
- [API contract (OpenAPI 3.1)](backend/api/openapi.yaml)
- [Environment setup (DEV/UAT/PROD)](docs/environment/ENVIRONMENT_SETUP.md)
- [ADR-0007: Passwords, sign-in IDs, Indian mobiles](docs/adr/0007-short-passwords-alnum-ids-indian-mobiles.md)
- [Open blockers](docs/status/OPEN_BLOCKERS.md)
- [Local development setup (older, Phase 3)](docs/setup/local-development.md)
