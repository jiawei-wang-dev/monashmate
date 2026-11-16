"use client";

import { departmentLabel } from "@/lib/department-label";

import { useCallback, useEffect, useState } from "react";
import { getHITLEvidence, type HITLEvidenceExcerpt, getHITLTrace, listHITLCases, resolveHITLCase, reviewHITLCase, type HITLCase, type HITLTraceView, type User } from "@/lib/api";
import styles from "./admin.module.css";

const groups = [
  { id: "pending_review", label: "Needs review" },
  { id: "approved", label: "Awaiting resolution" },
  { id: "closed", label: "Closed" },
] as const;

function groupFor(status: HITLCase["status"]) {
  return status === "resolved" || status === "rejected" ? "closed" : status;
}

export default function ReviewPanel({ refresh, user }: { refresh: () => void; user: User }) {
  const [cases, setCases] = useState<HITLCase[]>([]);
  const [status, setStatus] = useState<(typeof groups)[number]["id"]>("pending_review");
  const [department, setDepartment] = useState("");
  const [expanded, setExpanded] = useState("");
  const [loading, setLoading] = useState(true);
  const [detailLoading, setDetailLoading] = useState("");
  const [busy, setBusy] = useState("");
  const [details, setDetails] = useState<Record<string, HITLTraceView>>({});
  const [error, setError] = useState("");
  const isSystemAdmin = user.campus_role === "system_admin";

  const load = useCallback(async () => {
    if (!isSystemAdmin) return;
    try {
      const statuses = ["pending_review", "approved", "rejected", "resolved"] as const;
      const batches = await Promise.all(statuses.map((stage) => listHITLCases(stage)));
      const unique = new Map(batches.flat().map((item) => [item.case_id, item]));
      setCases([...unique.values()].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at)));
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setLoading(false);
    }
  }, [isSystemAdmin]);

  useEffect(() => { void load(); }, [load]);

  async function transition(item: HITLCase, action: "approved" | "rejected" | "resolved") {
    setBusy(item.case_id);
    setError("");
    try {
      if (action === "resolved") await resolveHITLCase(item.case_id);
      else await reviewHITLCase(item.case_id, action);
      await load();
      refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy("");
    }
  }

  if (!isSystemAdmin) {
    return <div className={styles.empty}>Cross-department reviews require a system administrator.</div>;
  }

  const departments = [...new Set(cases.flatMap((item) => item.department_ids || []))]
    .sort((a, b) => departmentLabel(a).localeCompare(departmentLabel(b)));
  const scoped = cases.filter((item) => !department || item.department_ids?.includes(department));
  const visible = scoped.filter((item) => groupFor(item.status) === status);

  async function toggleDetail(id: string) {
    if (expanded === id) { setExpanded(""); return; }
    setExpanded(id);
    if (details[id]) return;
    setDetailLoading(id);
    setError("");
    try {
      const detail = await getHITLTrace(id);
      setDetails((current) => ({ ...current, [id]: detail }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setDetailLoading("");
    }
  }

  return <div className={styles.panelStack}>
    <div className={styles.row} role="group" aria-label="Review stage">
      {groups.map((group) => <button key={group.id} type="button" className={status === group.id ? styles.btn : styles.btnGhost}
        aria-pressed={status === group.id} onClick={() => { setStatus(group.id); setExpanded(""); }}>
        {group.label} ({scoped.filter((item) => groupFor(item.status) === group.id).length})
      </button>)}
    </div>
    <div className={styles.browseControls}>
      <label>Department<select className={styles.select} value={department} onChange={(event) => { setDepartment(event.target.value); setExpanded(""); }}>
        <option value="">All departments</option>
        {departments.map((id) => <option key={id} value={id}>{departmentLabel(id)}</option>)}
      </select></label>
      <button className={styles.btnGhost} onClick={() => void load()}>Refresh queue</button>
    </div>
    {error && <div role="alert" className={styles.errorBanner}>{error}</div>}
    {loading && <p role="status">Loading reviews…</p>}
    {!loading && !error && !visible.length && <div className={styles.empty}>No cases in this stage match the selected department.</div>}
    {visible.map((item) => {
      const demo = item.case_id.startsWith("preview-");
      return <article className={styles.browseItem} key={item.case_id}>
        <div className={styles.browseLine}>
          <div><strong>{demo ? "Policy scope review" : item.reason === "semantic_support_uncertain" ? "Evidence needs review" : item.reason.replaceAll("_", " ")}</strong>
            <small>{item.department_ids?.map((id) => departmentLabel(id)).join(", ") || "Unknown department"}</small></div>
          <div><span className={styles.badge + " " + (item.status === "pending_review" ? styles.badgeAmber : styles.badgeBlue)}>{statusLabel(item.status)}</span>{demo && <small>Demo</small>}</div>
          <div><small>Created</small>{new Date(item.created_at).toLocaleDateString("en-AU")}</div>
          <button className={styles.btnGhost} aria-expanded={expanded === item.case_id} disabled={Boolean(detailLoading)} onClick={() => void toggleDetail(item.case_id)}>
            {detailLoading === item.case_id ? "Loading…" : expanded === item.case_id ? "Hide details" : "View details"}
          </button>
        </div>
        {expanded === item.case_id && <div className={styles.browseDetail}>
          <p className={styles.muted}>{item.case_id} · Trace {item.trace_id}</p>
          <p>{item.evidence_ids?.length || 0} evidence items · Missing requirements: {demo && item.missing_requirements?.length ? "Confirm policy scope" : item.missing_requirements?.join("; ") || "None"}</p>
          {item.conflict_summary && <p>{demo ? "Local preview example" : item.conflict_summary}</p>}
          {details[item.case_id] && <TraceDetail caseId={item.case_id} trace={details[item.case_id]} />}
          <div className={styles.row}>
            {item.status === "pending_review" && <><button className={styles.btn} disabled={Boolean(busy)} onClick={() => void transition(item, "approved")}>Approve</button><button className={styles.btnGhost} disabled={Boolean(busy)} onClick={() => void transition(item, "rejected")}>Reject</button></>}
            {(item.status === "approved" || item.status === "rejected") && <button className={styles.btn} disabled={Boolean(busy)} onClick={() => void transition(item, "resolved")}>Mark as resolved</button>}
          </div>
        </div>}
      </article>;
    })}
  </div>;
}

function statusLabel(status: HITLCase["status"]) {
  return ({ pending_review: "Pending review", approved: "Approved", rejected: "Rejected", resolved: "Resolved" } as const)[status];
}

function TraceDetail({ caseId, trace }: { caseId: string; trace: HITLTraceView }) {
  const [excerpt, setExcerpt] = useState<HITLEvidenceExcerpt | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function openEvidence(evidenceId: string) {
    setLoading(true);
    setError("");
    setExcerpt(null);
    try {
      setExcerpt(await getHITLEvidence(caseId, evidenceId));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setLoading(false);
    }
  }

  return <section className={styles.card}>
    <p><b>Question: </b>{trace.query}</p>
    <p><b>Outcome: </b>{trace.outcome || trace.status}</p>
    <h4>Verification: {trace.verification?.outcome || "No record"}</h4>
    {trace.verification?.issues?.map((issue, index) => <p key={index}>{issue.message || issue.code}</p>)}
    <h4>Evidence</h4>
    {!trace.evidence?.length && <p>No evidence was recorded for this case.</p>}
    {trace.evidence?.map((item, index) => <div className={styles.artifactRow} key={index}>
      <div>
        <b>{item.evidence_id} · {item.accepted ? "Accepted" : "Not accepted"}</b>
        <small>{[item.department_id && departmentLabel(item.department_id), item.document_id, item.version_id, item.reject_reason].filter(Boolean).join(" · ")}</small>
      </div>
      {item.accepted && item.citable && item.document_id && <button type="button" className={styles.btnGhost} disabled={loading} onClick={() => void openEvidence(item.evidence_id)}>View policy excerpt</button>}
    </div>)}
    {error && <p role="alert">{error}</p>}
    {excerpt && <div className={styles.card}>
      <h4>{excerpt.title} · V{excerpt.version}</h4>
      <p>{excerpt.section_path?.join(" / ")} {excerpt.page_start && `Page ${excerpt.page_start}${excerpt.page_end && excerpt.page_end !== excerpt.page_start ? `–${excerpt.page_end}` : ""}`}</p>
      <p style={{ whiteSpace: "pre-wrap" }}>{excerpt.content}</p>
    </div>}
    <details><summary>View routing details</summary><pre>{JSON.stringify(trace.route, null, 2)}</pre></details>
  </section>;
}
