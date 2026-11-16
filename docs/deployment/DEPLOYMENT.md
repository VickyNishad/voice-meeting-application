# Deployment: UAT and PROD (unverified)

No UAT or production infrastructure exists yet. Everything below has been reviewed, and the
scripts' safety checks were exercised on a development PC (missing env file, template with
placeholders, wrong environment's file), but **no real deployment has been run**. Nothing here
provisions paid infrastructure.

## 1. One-time prerequisites (per environment)

1. **Host:** Linux with Docker Engine and Compose v2, plus a TLS reverse proxy (e.g. Nginx or Caddy)
   that forwards `https://<api-domain>` to `127.0.0.1:8080`.
2. **PostgreSQL:** a dedicated cloud database for this environment. Use the direct (non-pooled)
   endpoint and `sslmode=require` or stricter. Credentials differ from every other environment.
3. **LiveKit:** a dedicated server or project for this environment, `wss://` URL, its own API key
   and secret.
4. **S3:** a bucket per environment (recommended), or one shared bucket with strictly separate
   prefixes `uat/` and `prod/`. Use SSE-S3 or SSE-KMS (`S3_KMS_KEY_ID`). Block all public access.
5. **IAM:** the host's instance role may only use `s3:PutObject`, `s3:GetObject`,
   `s3:DeleteObject` and `s3:ListBucket` on `arn:aws:s3:::<bucket>/<env>/*`. If no role is
   possible, use access keys in the host's secret store, never committed.
6. **SMTP account** for this environment.
7. **Env file:** copy `.env.<env>.example` to `.env.<env>` on the host (`chmod 600`), and replace
   every `CHANGE_ME`. The backend refuses to start while any remain, including
   `RECORDING_CONSENT_NOTICE` (legal blocker L-1).
8. **Flutter URLs:** set `API_BASE_URL` in `admin-dashboard/config/<env>.json` and
   `user-app/config/<env>.json` to the real https API URL.

## 2. Build

```bash
scripts/uat/build.sh     # or scripts/prod/build.sh
```

Before building, the script:
- validates `.env.<env>` (environment name, S3-only storage, `S3_PREFIX` beginning with the
  environment name, expected database name, no placeholders);
- validates the Flutter config (https, no placeholder, no local host);
- builds the backend image and runs `--check-config` inside it.

Then it builds both web apps and the release APK. iOS builds run on macOS:
`flutter build ipa --dart-define-from-file=config/<env>.json`. Release signing for Android and iOS
must be set up first; it isn't configured yet.

## 3. Deploy

```bash
scripts/uat/deploy.sh               # build + start/update Redis and the backend
scripts/uat/deploy.sh --migrate     # also apply migrations first

scripts/prod/deploy.sh              # also asks you to type: deploy prod
scripts/prod/deploy.sh --migrate
```

With `--migrate`, the script prints the target database and its version, asks you to type the
database name, and then runs `migrate --env <env> --confirm-database <name> up`. Without the flag,
migrations are never applied. The deploy never runs `down`, never removes volumes and never touches
the database contents. The script finishes when the backend's health check reports healthy.

## 4. Rollback

- **Application:** redeploy the previous image tag or commit.
- **Schema:** UAT can run `migrate --env uat --confirm-database <name> down -steps 1`.
- **PROD:** `down` is disabled for prod. Plan forward-fixing migrations and take a provider
  backup or snapshot before every PROD migration.

## 5. After deployment

1. Check readiness: `curl -fsS https://<api-domain>/readyz`.
2. Check the backend log line `configuration loaded`. It must show the right `env`, database, and
   storage `s3`.
3. Create the first Super Admin once with `cmd/bootstrap` (see `docs/setup/local-development.md` §5a).
