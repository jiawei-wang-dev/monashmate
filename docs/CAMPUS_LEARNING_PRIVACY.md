# Campus learning data retention and privacy

Campus Business Trace is separate from OpenTelemetry. It records structured business decisions needed for audit, feedback attribution, replay, and regression. The default retention marker is 30 days and can be changed through `campusgraph.Config.TraceRetention`. Phase 10 stores the marker but intentionally does not add a deletion worker.

Persisted data:

- request, response, session, trace, Stable Evidence, document, version, chunk, requirement, claim, and department identities;
- the user ID required for ownership checks, a hashed principal subject, role and department-scope snapshot;
- the replay-required query, structured input after metadata redaction, `AsOf`, outcomes, scores, ranks, bounded summaries, strategy versions, latency, budget use, and display-to-stable citation mapping;
- feedback comment or correction only when explicitly supplied.

Not persisted:

- chain-of-thought, hidden model reasoning, full prompts, repeated chunk bodies, unlimited tool payloads, Authorization headers, bearer tokens, passwords, HMAC secrets, or provider API secrets;
- usernames and display names in replay snapshots;
- live Session or user/episodic Memory mutations during replay.

Replay retains the query because it is required to reproduce the case. Trace-derived replay cases replace the real user identity with a one-way synthetic subject while preserving role and department scope. Feedback Evidence IDs and Claim IDs are accepted only when they belong to the referenced response trace.

Historical replay is a separate capability boundary. The online retrieval path remains active-only. A historical case requires an explicitly injected replay-only historical executor; otherwise execution returns `ErrHistoricalReplayUnavailable`.
