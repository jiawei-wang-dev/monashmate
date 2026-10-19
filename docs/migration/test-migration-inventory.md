# Original MonashMate test migration inventory

Source baseline: `wenshu-project` commit
`bc63b9e32c91c84a891dc7e3593ed1b603a6ccce`.

The target phase column binds tests to a capability phase, not to the legacy
Python implementation. Phase numbering remains owned by the approved migration
blueprint; Phase 0 does not introduce replacement implementations.

`Mandatory` means the behavior is a migration invariant. `Adapt` means the
intent remains mandatory but storage/runtime-specific assertions must be
rewritten for the target Go architecture. `Reference` means useful coverage
that must not lock the new design to MongoDB, in-memory indexes, FastAPI, or
the old runtime.

| Source test | Behavior locked by the original test | Target phase/capability | Regression status |
|---|---|---|---|
| `test_document_versions.py::test_duplicate_and_version_chain` | Identical bytes are rejected; changed content advances `1.0` to `1.1`, links `supersedes`, archives the old version, and activates the new version. | Document Fact Plane and version workflow | Mandatory |
| `test_department_agents.py::test_department_client_parallel_partial_success` | Department calls overlap in time and a timed-out department is reported without discarding successful results. | Department multi-agent orchestration | Mandatory |
| `test_department_agents.py::test_orchestrator_enforces_dept_id` | A department-scoped runtime rejects a request for another department. | Department authorization/tool guard | Mandatory |
| `test_department_agents.py::test_mongo_vector_store_is_shared` | Independently constructed readers/writers see a shared vector index and deletes propagate. | Elasticsearch vector retrieval | Adapt: preserve shared-store semantics, not MongoDB |
| `test_memory_architecture.py::test_fact_plane_only_returns_active_scoped_chunks` | Retrieval exposes only active chunks inside the requested department scope. | Fact Plane and retrieval filtering | Mandatory |
| `test_memory_architecture.py::test_organization_memory_requires_and_rechecks_sources` | Organization memory requires official sources, is department-scoped, and becomes stale when its source document is archived. | Source-backed organization memory | Mandatory |
| `test_memory_architecture.py::test_user_memory_consent_sensitivity_revision_and_forget` | Sensitive values are rejected; inferred unconsented memory stays pending; revisions supersede; user deletion is effective. | User semantic memory and privacy | Mandatory |
| `test_memory_architecture.py::test_working_memory_stores_chunk_ids_and_context_respects_budget` | Working memory stores chunk IDs rather than bodies and composed prompt context honors a size budget. | Session/context builder | Mandatory |
| `test_memory_architecture.py::test_episodic_sequence_history_and_retention` | Conversation events receive ordered sequence numbers and expired events are pruned. | Episodic memory/session history | Mandatory |
| `test_memory_architecture.py::test_hot_topics_use_atomic_aggregate` | Repeated department-topic increments update one aggregate atomically. | Department analytics memory | Mandatory |
| `test_memory_architecture.py::test_hot_topics_concurrent_increment` | Concurrent increments are lossless. | Department analytics memory | Mandatory |
| `test_memory_architecture.py::test_memory_usage_and_user_deletion` | Memory usage is auditable and user deletion removes both memory and its usage records. | Memory governance/privacy | Mandatory |
| `test_retrieval.py::test_hybrid_retrieve` | Hybrid lexical/vector retrieval returns ranked candidates. | Hybrid retrieval integration | Mandatory |
| `test_retrieval.py::test_vector_store_cosine` | Dense retrieval ranks the identical embedding first with a high similarity score. | Elasticsearch dense-vector retrieval | Adapt |
| `test_retrieval.py::test_retrieval_hydrates_vector_only_hit_and_filters_archived` | Vector-only hits are hydrated with chunk content and archived documents are excluded. | Fact-aware hybrid retrieval | Mandatory |
| `test_bm25.py::test_tokenize_chinese` | Chinese policy text produces usable lexical tokens. | BM25/lexical retrieval | Mandatory |
| `test_bm25.py::test_bm25_search` | A relevant campus-policy chunk ranks above unrelated chunks. | BM25/lexical retrieval | Mandatory |
| `test_bm25.py::test_bm25_dept_filter` | Lexical results obey department scope. | BM25/lexical retrieval | Mandatory |
| `test_bm25.py::test_bm25_filters_before_topk` | Department filtering happens before Top-K truncation, so out-of-scope high scorers cannot starve scoped results. | BM25/lexical retrieval | Mandatory |
| `test_auth.py::test_token_contains_expiry_and_verifies` | Issued tokens verify, carry an expiry, and tampering fails verification. | Compatibility auth and identity | Mandatory |
| `test_auth.py::test_expired_token_is_rejected` | Expired tokens are rejected. | Compatibility auth and identity | Mandatory |
| `test_memory_api.py::test_user_memory_api_ownership_and_sensitive_rejection` | The compatibility API supports own-memory create/list/delete and rejects sensitive content. | Memory compatibility API | Mandatory |
| `test_memory_api.py::test_student_cannot_publish_organization_memory` | Students cannot publish organization memory. | Role/permission enforcement | Mandatory |
| `test_memory_api.py::test_admin_system_insights_and_department_scope` | System insights expose five memory planes; department admins cannot trigger or inspect global loop jobs. | Admin compatibility API and RBAC | Mandatory |
| `test_loop_runtime.py::test_skill_treatment_changes_retrieval_plan` | A treatment strategy can change retrieval queries/Top-K/instructions and records treatment assignment. | Governed feedback/evolution loop | Mandatory |
| `test_loop_runtime.py::test_default_skills_are_idempotent_and_executable` | Baseline strategies seed idempotently and produce executable, department-specific plans. | Governed feedback/evolution loop | Adapt: do not migrate demo skill content as authority |
| `test_loop_runtime.py::test_recent_traces_are_sorted_newest_first` | Recent traces are newest-first. | Trace/admin observability | Mandatory |
| `test_loop_runtime.py::test_skill_control_keeps_baseline_plan` | Control-group assignment leaves the baseline retrieval plan unchanged. | Governed experiment runtime | Mandatory |
| `test_loop_runtime.py::test_department_rules_are_scoped` | Department rules do not leak to another department. | Department policy guard | Mandatory |
| `test_loop_runtime.py::test_failed_experiment_rolls_back` | A losing treatment is deprecated and its experiment is marked rolled back after the minimum sample threshold. | Governed feedback/evolution loop | Mandatory |
| `test_e2e.py::test_ingest_and_answer` | Offline ingest produces indexed chunks; answering returns a session and citation-capable output; ordered events and a summary are retained. | End-to-end campus assistant | Mandatory, rewritten across new components |
| `test_e2e.py::test_loop_cycle_offline` | Explicit negative feedback can drive a complete offline observation cycle. | Feedback/eval end-to-end | Mandatory |

## Explicit non-migration constraints

- Do not port FastAPI `TestClient`, pytest fixtures, MongoDB vector classes,
  `MemoryStore`, or Python asyncio orchestration as production code.
- Do not preserve the in-memory BM25 implementation merely to make the old
  tests pass; preserve tokenization, scoping, ranking, and filter-before-Top-K
  behavior against the selected target retrieval backend.
- Do not treat default seed skills, glossary entries, rules, hooks, or calendar
  values as authoritative campus facts.
- Partial success, department isolation, source revalidation, privacy deletion,
  experiment rollback, and archived-document filtering are behavioral
  invariants regardless of their new implementation.
