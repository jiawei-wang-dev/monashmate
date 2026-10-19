# MonashMate compatibility contract fixtures

These fixtures freeze the HTTP contract consumed by the existing MonashMate
frontend. They are transport examples, not the domain model for the new Go
implementation.

Source of truth at freeze time:

- repository: `wenshu-project`
- branch: `migration/go-gin-eino`
- commit: `bc63b9e32c91c84a891dc7e3593ed1b603a6ccce`
- client: `web/src/lib/api.ts`
- client SHA-256: `ff96ef35118e188018d42da2ee59a37740ee7111570db91b0d94a82e3a90da8c`
- verified against the importing React components under `web/src/`

Compatibility rules:

1. JSON API responses use `{ "code": number, "message": string, "data": T }`.
2. A non-zero `code` is an application error even when the HTTP status is 2xx.
3. Authenticated requests send `Authorization: Bearer <token>`; the frontend
   stores the token under the local-storage key `wenshu_token`.
4. `/healthz` is the exception: the frontend only checks the HTTP success
   status and does not require the JSON envelope.
5. Document upload is `multipart/form-data` with `file`, `dept_id`, and
   `uploaded_by`; every other request body represented here is JSON.
6. Only a future `transport/http/compat` adapter should map these legacy
   payloads to new internal DTOs. Internal graph state must not depend on them.

`endpoints.json` is the complete endpoint inventory from the client. The other
files are representative request/response fixtures for every externally
visible data family, including auth, chat/session, feedback, document/admin,
department, and user-memory behavior. Optional TypeScript fields are included
where they materially affect current UI rendering.
