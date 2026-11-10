# Data model (Phase 2)

Status: Implemented as migrations `000001`–`000012` (`backend/migrations/`).
Verified by `backend/tests/integration/schema_test.go`.

## 1. Principles

- **3NF, one fact in one place.** Current state lives on the entity (`users.status`,
  `meetings.global_mute`); history lives in append-style tables (`participant_mute_events`,
  `audit_logs`, retention policy versions).
- **Tenant integrity is structural.** Every tenant-owned table carries `admin_id` and references its
  parents through **composite foreign keys** `(admin_id, parent_id) → parent(admin_id, id)`. A row
  linking Admin A's meeting to Admin B's User cannot be inserted, whichever `admin_id` the caller
  claims. This backs, but does not replace, the repository/service-layer tenant checks.
- **Invariants the application must never violate are enforced in PostgreSQL** (CHECKs, partial
  unique indexes, triggers), with stable constraint names the service layer maps to API errors.
- **No binary data in PostgreSQL.** Recordings store an opaque `storage_key` only.
- **Nothing is silently erased.** Users are anonymised, not deleted; meetings, PTT events and
  recording metadata are kept; audit logs are append-only.

## 2. ERD

```mermaid
erDiagram
    admins ||--o{ admins : "created_by"
    admins ||--o{ admin_invitations : has
    admins ||--o{ admin_password_resets : has
    admins ||--o{ users : owns
    admins ||--o{ recording_retention_policies : "owns versions"
    admins ||--o{ meetings : hosts
    admins ||--o{ sessions : "ADMIN sessions"
    admins ||--o{ admin_notifications : receives
    admins ||--o{ admin_email_changes : "pending email"

    users ||--|| user_access_links : "has one"
    users ||--o{ user_password_resets : has
    users ||--o{ sessions : "USER sessions"
    users ||--o{ meeting_participants : joins
    users ||--o{ device_tokens : registers
    users ||--o{ notifications : receives

    recording_retention_policies ||--o{ meetings : "in force at start"
    recording_retention_policies ||--o{ recordings : "snapshot"

    meetings ||--o{ meeting_participants : has
    meetings ||--o{ meeting_user_mutes : "current mutes"
    meetings ||--o{ participant_mute_events : "mute history"
    meetings ||--o{ ptt_events : has
    meetings ||--o{ recordings : produces
    meetings ||--o{ notifications : about

    meeting_participants ||--o{ ptt_events : "session of"
    ptt_events ||--o| recordings : "PTT recording"

    notifications ||--o{ notification_deliveries : "push attempts"
    device_tokens ||--o{ notification_deliveries : via

    admins {
        uuid id PK
        text role "SUPER_ADMIN|ADMIN (immutable)"
        citext username UK "managed by Super Admin"
        text display_name "mandatory"
        citext email UK "verified changes"
        text mobile_number "optional +91 Indian mobile"
        text organization_name "optional"
        text status "PENDING_INVITATION|ACTIVE|DEACTIVATED"
        bool must_change_password
    }
    users {
        uuid id PK
        uuid admin_id FK
        text public_user_id UK "USR100001.. (immutable; ADR-0007)"
        text mobile_number "+91 Indian mobile; UK(admin_id, mobile_number)"
        text display_name "mandatory; 'Deleted User' when anonymised"
        citext email "optional"
        text status "ACTIVE|DEACTIVATED|DELETED"
    }
    user_access_links {
        uuid id PK
        uuid user_id UK
        text link_code UK "128-bit random"
    }
    recording_retention_policies {
        uuid id PK
        uuid admin_id FK
        int retention_days "1..1000000 (technical)"
        text status "ACTIVE|SUPERSEDED; 1 ACTIVE per admin"
        uuid created_by_admin_id "owner or Super Admin"
        text change_reason "required if set by Super Admin"
    }
    meetings {
        uuid id PK
        uuid admin_id FK
        uuid retention_policy_id FK "NOT NULL, must be ACTIVE"
        text status "LIVE|ENDING|ENDED; 1 active per admin"
        bool global_mute
        int max_participants "<=300"
        text livekit_room_name "LISTEN room"
        text livekit_talk_room_name "TALK room (ADR-0003)"
    }
    meeting_participants {
        uuid id PK
        uuid meeting_id FK
        uuid user_id FK
        timestamptz left_at "1 open session per user+meeting"
    }
    ptt_events {
        uuid id PK
        uuid participant_id FK
        bigint client_seq "UK(participant,seq)"
        timestamptz started_at "validation began"
        timestamptz granted_at "authoritative start (LiveKit grant)"
        timestamptz lease_expires_at "renewed while pressed"
        timestamptz ended_at "authoritative end"
        timestamptz revoked_at "revoke confirmed; NULL = outbox"
    }
    recordings {
        uuid id PK
        uuid meeting_id FK
        text type "COMPLETE|PTT"
        uuid user_id FK "required iff PTT"
        uuid ptt_event_id FK "required iff PTT"
        timestamptz expires_at "derived, immutable"
        text storage_key "never exposed"
        text deletion_reason "MANUAL|RETENTION_EXPIRED|USER_DELETION|LEGAL_REQUEST"
        timestamptz storage_deleted_at "object removed"
    }
    audit_logs {
        bigint id PK
        text actor_type
        uuid tenant_admin_id
        text action
        jsonb metadata
    }
```

## 3. Tables

| Migration | Tables | Notable rules |
|---|---|---|
| 000001 | — | `citext`; `set_updated_at()` |
| 000002 | `admins`, `admin_invitations`, `admin_password_resets` | case-insensitive unique username/email; role immutable; ACTIVE requires password; one open invitation per Admin; reset rows store token **hashes** only; `assert_tenant_admin()` helper |
| 000003 | `users`, `user_password_resets`, `user_access_links` | `USR-` ID from a never-reused sequence, immutable; `UNIQUE(admin_id, mobile_number)`; owner must be role ADMIN; owner immutable; DELETED ⇒ anonymised; one link per User |
| 000004 | `sessions` | hashed refresh tokens; rotation family; exactly one subject (Admin xor User) |
| 000005 | `recording_retention_policies` | immutable versions; one ACTIVE per Admin; no delete; owner must be ADMIN |
| 000006 | `meetings`, `meeting_participants`, `meeting_user_mutes`, `participant_mute_events`, `ptt_events` | retention gate trigger; one active meeting per Admin; status only moves forward; one open session per User per meeting; PTT dedup by `client_seq`; PTT bound to the User's own participant session |
| 000007 | `recordings` | COMPLETE/PTT field rules; one COMPLETE per meeting; one recording per PTT event; expiry derived and immutable; DELETED is terminal; manual deletion requires actor |
| 000008 | `device_tokens`, `notifications`, `notification_deliveries` | read state separate from push delivery state; meeting notifications reference the same tenant's meeting |
| 000009 | `audit_logs` | append-only (UPDATE/DELETE/TRUNCATE rejected); no FKs so history survives |
| 000010 | `admin_notifications`; changes to `users`, `recording_retention_policies`, `recordings`, `sessions` | ADR-0002: optional `users.email`; mobile **E.164** (`users_mobile_e164`); anonymised Users must have `display_name='Deleted User'` and no mobile/email/password; Super Admin policy changes require `change_reason`; recording deletion reasons `USER_DELETION`, `LEGAL_REQUEST` (note required) and `storage_deleted_at` for retryable object removal; `ACCOUNT_DELETED` session revoke reason |
| 000011 | `admin_email_changes`; `admins` profile columns | ADR-0004: mandatory `display_name`, optional E.164 `mobile_number` and `organization_name`; verified email changes (token hash, expiry, single use, one open per Admin) |
| 000012 | `ptt_events` lease columns; `meetings.livekit_talk_room_name` | ADR-0005 server-enforced PTT: open segment only if meeting LIVE, own open session, User ACTIVE, not muted, not globally muted (trigger, row locks); mute/global mute/end/leave/deactivation close open leases atomically; ended segments immutable; dedup `(participant_id, client_seq)`; revoke outbox (`revoked_at IS NULL`) |
| 000015 | `users`, `admins` (data + constraints) | ADR-0007: sign-in IDs without hyphen (`USR100001`, `ADM100001`; existing rows converted, down migration restores); Indian-mobile checks `users_mobile_india`, `admins_mobile_india` |

### Deliberate deviations from the suggested entity list

| Suggested | Decision | Reason |
|---|---|---|
| `super_admins` + `admin_users` | single `admins` table with immutable `role` | identical credentials/lifecycle; avoids duplicated auth paths |
| `notification_read_status` | `notifications.read_at` | each notification has exactly one recipient (1:1 table adds nothing) |
| `recording_segments`, egress jobs | **deferred to Phase 7** | structure depends on the recording PoC outcome (Master Prompt §11); designing it now would encode an unvalidated assumption |
| — | `meeting_user_mutes` added | current individual mute state must survive reconnects and be enforced at re-join |
| — | `sessions` added | refresh-token rotation and revocation |

## 4. Error mapping

Constraint names are stable API surface for the service layer. Examples:

| Constraint | API error |
|---|---|
| `meetings_retention_policy_active` | `409 RETENTION_POLICY_REQUIRED` |
| `meetings_one_active_per_admin` | `409 MEETING_ALREADY_ACTIVE` |
| `users_admin_mobile_key` | `409 CONFLICT` (mobile number already used by this Admin) |
| `admins_username_key` / `admins_email_key` | `409 CONFLICT` |
| `ptt_events_participant_seq_key`, `ptt_events_one_open_per_participant` | concurrent duplicate start → re-read, same lease (idempotent) |
| `ptt_meeting_live` / `ptt_participant_open` | `409 MEETING_NOT_LIVE` / `409 PTT_NOT_IN_MEETING` |
| `ptt_user_active` | `403 FORBIDDEN` |
| `ptt_not_muted` / `ptt_not_global_muted` | `403 PTT_MUTED` / `403 PTT_GLOBAL_MUTED` |
| any other | `500 INTERNAL_ERROR` (logged, never exposed) |

## 5. Resolved in Phase 3 (ADR-0002)

- **User profile fields:** User ID, display name (mandatory), mobile (mandatory), optional email,
  password hash, status, timestamps. Photos out of scope.
- **Permanent deletion:** anonymisation with `Deleted User` placeholder; PTT recordings deleted;
  complete meeting recordings untouched pending a compliance-aware process (see `docs/risks.md`
  L-3).
- **Mobile numbers:** Indian mobiles only, stored as `+91` + 10 digits (ADR-0007).
