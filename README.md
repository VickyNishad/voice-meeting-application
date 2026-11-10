# VoiceMeetingPlatform

Voice-only, multi-tenant meeting platform: Admins host meetings for up to 300 Users with
Push-to-Talk, host-only audio routing, server-enforced mute controls, and complete plus per-User
PTT recordings.

| Component | Path | Stack |
|---|---|---|
| Backend API | [`backend/`](backend/) | Go, PostgreSQL (pgx), Redis, LiveKit |
| Admin Dashboard | [`admin-dashboard/`](admin-dashboard/) | Flutter Web, Riverpod, GoRouter |
| User App | [`user-app/`](user-app/) | Flutter Android / iOS / Web |
| Infrastructure | [`docker-compose.yml`](docker-compose.yml), [`infra/`](infra/) | Docker, LiveKit, Egress, Nginx |

## Status

Phase 3 (backend core) — authentication, Admin/User management, retention policies, access links
and audit logging are implemented and tested. **Meetings, LiveKit integration, recordings,
notifications and both Flutter UIs are not implemented yet.** Audio isolation has PoC evidence only
(see [E9](docs/poc/e9-audio-routing-results.md)). Capacity (300 Users) is a design target and has **not**
been validated.

## Quick start

```bash
cp .env.example .env          # then replace CHANGE_ME values
docker compose up -d
cd backend
go run ./cmd/migrate --env-file ../.env up
go run ./cmd/bootstrap --env-file ../.env --username platform.superadmin --display-name "Platform Owner" --email you@example.test  # emails a set-password link
go run ./cmd/api --env-file ../.env
```

Full guide: [docs/setup/local-development.md](docs/setup/local-development.md)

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
- [Local development setup](docs/setup/local-development.md)
