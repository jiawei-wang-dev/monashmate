# Phase 2: Campus auth, department scope, and compatibility API

Phase 2 adds the identity and authorization boundary used by the MonashMate
compatibility routes. It does not change the WatchOps Agent, Chat, Retrieval,
Evidence, Redis, or Elasticsearch paths.

## Identity and current permissions

`internal/campus/auth` defines the internal roles `student`,
`department_admin`, and `system_admin`, plus the `active` and `disabled` user
states. Passwords are stored as bcrypt hashes. No default user or fixed
password is seeded by the production migrations.

Tokens use a compact `v1.<payload>.<signature>` format with JSON `sub`, `iat`,
and `exp` claims protected by HMAC-SHA256. Role and department claims are only
snapshots. Every authenticated request verifies the signature and expiry, then
reloads the user, status, role, and department scopes from MySQL. Disabling a
user or deleting a scope therefore takes effect for already-issued tokens.

Campus auth is disabled by default. When enabled, MySQL must also be enabled,
the token TTL must be positive, and `WATCHOPS_AUTH_HMAC_SECRET` must contain at
least 32 bytes. Invalid configuration fails closed during configuration or
application construction.

## Scope and ownership policies

Department scope is represented by rows in
`campus_user_department_scopes`; a system administrator is represented as a
global scope in policy code rather than seven duplicated rows. The policy
package provides explicit requested/permitted intersection, department access,
role permission, user ownership, and global-resource checks. An empty requested
department list remains empty and is never interpreted as all departments.

## Database migration

`0003_campus_auth.up.sql` creates:

- `campus_users`, with unique username, role/status constraints, and role and
  status indexes;
- `campus_user_department_scopes`, with a composite `(user_id, department_id)`
  primary key, a department index, and foreign keys to users and Phase 1
  departments.

The migration contains no production or demonstration accounts.

## Compatibility transport

The existing Gin router now also registers:

- `POST /api/v1/auth/login`
- `GET /api/v1/auth/me`
- `GET /api/v1/departments`
- `POST /api/v1/departments`

All four use the legacy `{code,message,data}` envelope. Login is public;
`/auth/me` and department listing require an active current user; department
creation requires the internal `system_admin` role. The adapter maps both
internal administrator roles to legacy `role: "admin"`, while authorization
continues to use the internal role. Known English department names are display
metadata in the adapter; department identities, Chinese names, and categories
come from the Phase 1 fact store.

The WatchOps routes remain registered as before. In particular, `/healthz`
keeps its existing probe response and `/api/v1/chat` is not replaced by a
MonashMate handler in this phase.
