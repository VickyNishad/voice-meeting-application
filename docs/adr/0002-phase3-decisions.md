# ADR-0002: Phase 3 product decisions

- Status: Accepted
- Date: 2026-11-07
- Deciders: Product owner

## 1. Super Admin and retention — Accepted

Supersedes the "read-only oversight" interpretation in ADR-0001 §7.

- Super Admin can view **and manage** any Admin's retention policy
  (`GET|PUT /admins/{adminId}/retention-policy`).
- Every Super Admin change requires a reason (DB constraint
  `recording_retention_policies_reason_required`) and is audited with old value, new value,
  reason, actor and timestamp (`retention.policy.set`).
- The affected Admin is notified in-app (`admin_notifications`) and by email (best effort; the
  in-app record is the system of record).
- Super Admin still cannot own a policy or start meetings; the retention gate applies to everyone.

## 2. Retention policy versioning — Accepted

Confirms ADR-0001 §7: the meeting snapshots the policy version at start; its recordings follow
that version; changes apply only to future meetings; expiries are never recalculated.

## 3. User profile — Accepted

- Fields: generated globally unique User ID, display name (mandatory), mobile number (mandatory),
  password hash, status, created/updated timestamps, **optional email**. No photos.
- Only the owning Admin updates profiles (Super Admin cannot — `PATCH /users/{id}` is ADMIN-only).

## 4. Permanent User deletion — Accepted

Audited anonymisation (`DELETE /users/{id}`, Super Admin only, confirmation + reason):

- display name → `Deleted User`; mobile, email, password removed; User ID retained, never reused;
- sessions revoked; access link revoked; push devices and in-app notifications removed;
- the User's **individual PTT recordings are deleted** (row marked `DELETED` with
  `deletion_reason='USER_DELETION'`, then the audio object is removed; failures are audited and
  retried — `storage_deleted_at IS NULL`);
- **complete meeting recordings are not modified** — they contain other participants' voices and
  require a separate, compliance-aware process. A `LEGAL_REQUEST` deletion reason (with mandatory
  note) exists in the schema for that workflow; the workflow itself is not yet implemented.
- Removing database PII does **not** anonymise audio; no such claim is made anywhere.

## 5. Mobile number — Accepted

**Superseded by ADR-0007 (2026-11-10): Indian mobile numbers only.** Country code required; validated with libphonenumber; stored in E.164 (DB check
`users_mobile_e164`); uniqueness `(admin_id, mobile_number)`; same number allowed across Admins;
backend validation mandatory.

## 6. Recording and audio security — Accepted

- Recording pipeline schema stays deferred until PoC results.
- E9 executed against modified clients — see [results](../poc/e9-audio-routing-results.md) and
  [ADR-0003](0003-audio-isolation-split-rooms.md) (Proposed).
- Audio isolation is **not** marked complete.

## Implementation references

Migration `000010_phase3_decisions`; services `RetentionService`, `UserService`; tests
`TestAPI_RetentionPolicyByAdminAndSuperAdmin`, `TestAPI_ProfileUpdateOwningAdminOnly`,
`TestAPI_PermanentDeletionAnonymisesAndDeletesPTTRecordingsOnly`,
`TestAPI_UserCreationE164AndAdminWiseMobileUniqueness`, `TestUsers_MobileMustBeE164`,
`TestRetention_SuperAdminChangeRequiresReason`, `TestRecordings_LegalRequestDeletionRequiresNote`.
