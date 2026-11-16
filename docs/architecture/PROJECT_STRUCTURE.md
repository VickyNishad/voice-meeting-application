# Project structure

```
VoiceMeeting/
├─ backend/                      Go API (one module)
│  ├─ cmd/api                    HTTP API  (--env-file, --check-config, -healthcheck)
│  ├─ cmd/migrate                schema migrations (--env dev|uat|prod, --confirm-database for uat/prod)
│  ├─ cmd/bootstrap              first Super Admin (one-time)
│  ├─ internal/config            ALL configuration: typed structs, validation, env isolation rules
│  ├─ internal/storage           RecordingStorage: LocalRecordingStorage (dev), S3RecordingStorage (uat/prod)
│  ├─ internal/{app,handler,service,repository,…}
│  ├─ migrations/                golang-migrate SQL (embedded)
│  ├─ api/openapi.yaml           API contract
│  └─ Dockerfile                 single image for every environment
├─ admin-dashboard/              Flutter web (Admin + Super Admin)
│  └─ config/{dev,uat,prod}.json public build configuration (--dart-define-from-file)
├─ user-app/                     Flutter Android / iOS / web
│  └─ config/{dev,dev-android-emulator,uat,prod}.json
├─ deploy/{dev,uat,prod}/docker-compose.yml
├─ scripts/
│  ├─ dev/*.ps1                  start, stop, migrate, build-backend, build-admin, build-user-app
│  ├─ uat/{build,deploy}.sh      thin wrappers → scripts/lib
│  ├─ prod/{build,deploy}.sh
│  └─ lib/                       shared validation, build and deploy logic
├─ infra/redis/redis.conf
├─ .env.{dev,uat,prod}.example   templates (real .env.* files are git-ignored)
├─ docs/                         environment, deployment, architecture, ADRs, PoCs, testing
└─ poc/                          proof-of-concept tools and benchmarks (documented in docs/poc)
```

Configuration flows in one direction:
- **Backend:** the env file or the host environment is read by `internal/config`, which passes
  typed settings to the rest of the code. Nothing else reads environment variables, except the
  migrate and bootstrap CLIs (database URL and environment only).
- **Flutter:** `config/<env>.json` is passed at build time to `AppConfig` and is read through
  `appConfigProvider`. No URL is hardcoded in feature code, and no secret is in any app.
