# ADR-0004: Admin profile fields and ownership

- Status: Accepted
- Date: 2026-11-07
- Deciders: Product owner

## Decision

| Field | Required | Unique | Changed by |
|---|---|---|---|
| Admin ID | generated | yes | nobody (immutable) |
| Username | yes | yes (case-insensitive) | Super Admin (`PATCH /admins/{adminId}`) |
| Display name | yes | no | the Admin (`PATCH /me/profile`) |
| Email | yes | yes (case-insensitive) | the Admin, **after verification** (`POST /me/email-change` → `POST /auth/admin/email-change/confirm`) |
| Mobile number | no | no | the Admin (Indian mobile only since ADR-0007) |
| Organization name | no | no | the Admin |
| Role | yes | — | nobody (immutable, DB trigger) |
| Account status | yes | — | Super Admin only |
| Created / updated at | yes | — | system |

Profile photos are out of scope. Password recovery remains a separate workflow.

## Implementation

- Migration `000011_admin_profile`: `display_name` (NOT NULL, 1–100), `mobile_number`
  (E.164 check), `organization_name` (≤ 200); existing development rows were backfilled with
  `display_name = username`.
- `admin_email_changes`: pending changes with token **hash**, expiry (`EMAIL_CHANGE_TTL`, default
  24 h), single use, at most one open per Admin.
- Email change flow: current password required → verification link to the **new** address and a
  notice to the **current** address → on confirmation the email is updated (uniqueness re-checked
  at that moment; `409` if another account took it), outstanding password-reset links are
  invalidated, the old address is told the change happened, and the change is audited.
- Super Admin create/invite now require `displayName`; `cmd/bootstrap` requires `--display-name`.
- Self-service applies to both Admins and Super Admins for their **own** account.

## Notes / assumptions made explicit

- Re-authentication with the current password before an email change is a security measure added
  in implementation (not specified); it prevents a stolen session from redirecting account email.
- Admin mobile numbers are not unique (uniqueness was not requested).

## Verification

`TestAPI_AdminProfileSelfService`, `TestAPI_AdminEmailChangeRequiresVerification`,
`TestAPI_EmailChangeLosesRaceToAnotherAccount`, `TestAPI_SuperAdminManagesUsernamesNotProfiles`,
`TestAdmins_ProfileConstraints`, contract checks in `api/openapi_test.go`.
