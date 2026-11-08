# Phase 14 TLS and Ingress Security

## Application-side controls

- Gin trusted proxies are disabled by default. Forwarded client addresses are
  not used for authentication or authorization.
- Browser responses include CSP, `X-Content-Type-Options`, `X-Frame-Options`,
  Referrer Policy, and Permissions Policy headers.
- HSTS is intentionally not emitted by the application because it cannot know
  whether a private-network request arrived through an approved TLS ingress.
  The TLS terminator owns HSTS.
- Server read-header, read, write, idle, shutdown, and maximum-header limits
  are configured and validated.
- Document upload size is bounded by the Campus ingestion limit.
- No permissive CORS middleware exists; the embedded console uses same-origin
  requests.
- Admin routes require authentication and the system-admin role.
- Datastore and observability ports in the local Compose file bind only to
  `127.0.0.1`. Production must not publish them.

There is no QUIC server or internal QUIC RPC path in this repository. Internal
communications are HTTP/TCP datastore connections and must be isolated by the
deployment network policy.

## Platform-neutral production ingress contract

The selected ingress must enforce all of the following before cutover:

1. TLS 1.2 minimum, TLS 1.3 preferred; weak ciphers and renegotiation disabled.
2. Managed certificate issuance, renewal monitoring, and expiry alerting.
3. HTTP-to-HTTPS redirect and `Strict-Transport-Security` at the public host.
4. Maximum request body aligned with the 20-MiB document limit, with smaller
   defaults for chat/auth endpoints.
5. Request-header and upstream timeouts no looser than the application limits.
6. Per-principal and per-source rate limits, with stricter auth/login limits.
7. Only the public API service reachable; `/metrics`, datastore endpoints,
   tracing UI, and administrative observability UIs restricted to the
   operations network.
8. Forwarded headers overwritten by the ingress, not appended from the client.
9. Network policies permitting only required API-to-datastore and
   worker-to-provider flows.
10. Access logs that exclude JWTs, request bodies, raw Evidence, and chat text.

## Status

Security-header and trusted-proxy tests pass. Actual certificate validation,
TLS negotiation, WAF/rate-limit behavior, private network policy, and external
penetration testing are **PENDING** because the production ingress platform,
DNS name, and certificate authority have not been selected. No certificate,
private key, or DNS record was created in Phase 14.
