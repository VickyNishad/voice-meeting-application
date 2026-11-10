# ADR-0007: 6-character passwords, alphanumeric sign-in IDs, Indian mobile numbers

- Status: Accepted
- Date: 2026-11-10
- Deciders: Product owner
- Supersedes: the password policy in `internal/auth/password.go` (12–128 characters),
  ADR-0002 §5 and ADR-0004 (mobile numbers in any country, E.164).

## Decision

| Rule | Before | Now | Applies to |
|---|---|---|---|
| Password | 12–128 characters, any | **exactly 6 ASCII letters or digits** (`^[A-Za-z0-9]{6}$`), e.g. `Ab12cd` | Users, Admins and the Super Admin; new, changed, reset and temporary passwords |
| Sign-in User ID | `USR-100001`, `ADM-100001` | **`USR100001`, `ADM100001`** (letters and digits; same numbers) | Users, regular Admins (the Super Admin keeps its username) |
| Mobile number | any country, E.164 | **Indian mobile only**: 10 digits starting with 6–9; stored as `+91XXXXXXXXXX` | Users (required) and Admins (optional) |

Details:

- **Existing passwords keep working.** The policy applies only when a password is set (creation,
  change, reset, temporary password). Login never checks it, so a longer password set earlier
  works until it is changed.
- **Server-generated temporary passwords** are 6 characters from an unambiguous alphabet
  (no `0 O 1 l I`).
- **Existing IDs are converted** by migration `000015` (hyphen removed; the down migration
  restores it). Login also accepts the old hyphenated form and any letter case, so
  `usr-100001` signs in as `USR100001`. The IDs remain immutable after the conversion.
- **Mobile input** may be typed as `9876543210`, `09876543210`, `919876543210` or
  `+91 98765 43210` (spaces, hyphens, dots, parentheses allowed). Anything else, including any
  other country code, is rejected. The DB enforces `^\+91[6-9][0-9]{9}$`
  (`users_mobile_india`, `admins_mobile_india`). Before the migration, all existing numbers on
  the development database were checked: none violated the new rule.
- The client forms (Admin Dashboard, User App) mirror these rules; the backend stays
  authoritative.

## Consequences

- **Security trade-off (accepted by the product owner).** A 6-character alphanumeric password
  has about 62^6 ≈ 5.7 × 10^10 combinations, far fewer than the previous 12+ characters, and is
  weak against offline guessing if password hashes ever leak. Mitigations that remain in place:
  argon2id hashing, per-account and per-IP login rate limits, uniform login errors, audit of
  every failed login, forced change of temporary passwords. This is below common guidance for
  administrative accounts (Super Admin, Admins); revisit before production.
- The `github.com/nyaruka/phonenumbers` dependency is no longer used.
