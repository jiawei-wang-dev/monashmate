# Campus capability orchestration

The server owns the capability catalogue in department/capabilities.go. Every department supports search_policy. Student Finance additionally supports get_my_refund_status. Capability definitions declare execution type, deadline, owner-only access and replay policy. Runner validates each task against this catalogue and the current principal before execution.

Graph routing now emits an explicit operation for each department task. TaskPlan rejects empty or duplicate task identities and unknown operations before fanout. Per-task authorization is enforced by Runner so successful departments can complete alongside a denied or unavailable task. Historical in-process callers using the refund boolean remain compatible. The original query and requirement keys remain attached to each task. The current scheduler executes independent tasks concurrently with the existing department limit. Dependent operations require a future scheduler extension.

BusinessResult records operation, task identity, authenticated owner, source, observation time and enumerated status. Refund outputs use this envelope. Business results remain excluded from serialized traces and model prompts. The graph Verify step and response renderer share ValidateBusinessResult, checking source, ownership, time, department, execution mode and status. Demo results additionally require matching owner/status, AUD cents, DEMO reference and the approved Monash source link. Policy claims continue through the existing evidence and semantic verifier.

No external model requests are required for the fixed refund lookup. Policy retrieval, optional department generation, ReAct for configured tools and partial-success behavior remain available. The preview retains the labelled three-account AUD demo fixtures.

## Acceptance on 2026-11-19

The task began at fd446fc with a clean tracked tree. The two protected untracked files and the earlier architecture SVG remain untouched. Capability definitions and task plans were committed as f7ee650. Runtime integration and business-result verification were committed as 1d436b8.

Formatting and diff checks passed. go vet ./..., go test -p=2 -count=1 ./... and department/graph race tests passed. Final graph/readiness tests passed after advancing route, department and verification strategy versions. External integration tests retain their environment-controlled skip behavior. No real model API requests were made.

The local preview runs at http://127.0.0.1:3005/ with API port 8085 and the task-owned MySQL, Redis and Elasticsearch preview containers. Login and chat requests succeeded for student, refund_pending and refund_paid. Their respective processing AUD 1250.00, pending AUD 800.00 and paid AUD 2400.00 replies passed result verification and retained DEMO DATA labels and the official source link. Frontend returned HTTP 200.

The preview currently uses local unavailable model endpoints for its dedicated refund demonstration. Model-dependent policy answers require separately configured providers. Existing frozen quality Gates have not been re-certified by this offline task.

The capability catalogue currently has two operation types. Adding further business integrations still requires a registered server implementation and its authorization rules. Current task plans support independent fanout tasks. Dependency scheduling and further departmental tools remain future extensions.
