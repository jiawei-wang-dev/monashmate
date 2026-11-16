"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { listReviewReadyCandidates, type Dashboard, type StrategyCandidate, type User } from "@/lib/api";
import { createFeedbackReplay, getLoopCandidate, getLoopFeedback, getReplayReview, runLoopAction, type LoopCandidateDetail, type LoopFeedbackDetail, type ReplayReview } from "@/lib/api";
import Icon from "../Icon";
import styles from "./admin.module.css";
import { LOOP_STAGES, PHASE_DESC, PHASE_LABEL } from "./labels";

export default function LoopPanel({ data, refresh, user }: { data: Dashboard; refresh: () => void; user: User }) {
  const [candidates, setCandidates] = useState<StrategyCandidate[]>([]);
  const [error, setError] = useState("");
  const [detail, setDetail] = useState<{ id: string; value: LoopFeedbackDetail }>();
  const [proposal, setProposal] = useState<LoopCandidateDetail>();
  const [replayID, setReplayID] = useState("");
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState("");
  const [classification, setClassification] = useState("answer");
  const [selectedReplay, setSelectedReplay] = useState("");
  const [notice, setNotice] = useState("");
  const [review, setReview] = useState<ReplayReview>();
  const [requiredFacts,setRequiredFacts]=useState("");
  const [forbiddenClaims,setForbiddenClaims]=useState("");
  const [expectedOutcome, setExpectedOutcome] = useState<"answered" | "needs_human_review">("answered");
  const [requiredDocuments, setRequiredDocuments] = useState<string[]>([]);
  const [progress, setProgress] = useState("");
  const actionPanel = useRef<HTMLDivElement>(null);
  const approvedReplays = data.loop_activity?.replays.filter(item => item.status === "approved" && item.detail === "admin-feedback") ?? [];
  const isSystemAdmin = user.campus_role === "system_admin";

  const load = useCallback(async () => {
    if (!isSystemAdmin) return;
    try {
      setCandidates(await listReviewReadyCandidates());
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    }
  }, [isSystemAdmin]);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    if (detail || proposal || review || error || progress || notice) {
      actionPanel.current?.scrollIntoView({ block: "start" });
    }
  }, [detail, proposal, review, error, progress, notice]);

  async function openFeedback(id: string) {
    setReview(undefined);
    setDetail(undefined);
    setProposal(undefined);
    setNotice("");
    setProgress("Loading feedback…");
    setBusy(true);
    setError("");
    setReplayID("");
    try {
      const value = await getLoopFeedback(id);
      setDetail({ id, value });
      setClassification(value.classification || "answer");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
      setProgress("");
    }
  }

  async function openProposal(id: string) {
    setReview(undefined);
    setDetail(undefined);
    setProposal(undefined);
    setSelectedReplay("");
    setReason("");
    setNotice("");
    setProgress("Loading strategy proposal…");
    setBusy(true);
    setError("");
    try {
      setProposal(await getLoopCandidate(id));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
      setProgress("");
    }
  }

  async function openReplay(id: string) {
    setDetail(undefined);
    setProposal(undefined);
    setReview(undefined);
    setNotice("");
    setError("");
    setBusy(true);
    setProgress("Loading replay expectations…");
    try {
      const value = await getReplayReview(id);
      setReview(value);
      setRequiredFacts(value.expectations.required_facts?.join("\n") ?? "");
      setForbiddenClaims(value.expectations.forbidden_claims?.join("\n") ?? "");
      setExpectedOutcome("answered");
      setRequiredDocuments(value.documents.filter(doc => value.expectations.document_ids?.includes(doc.id)).map(doc => doc.id));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
      setProgress("");
    }
  }

  async function decide(decision: "approve" | "reject") {
    if (!proposal?.run || !reason.trim()) return;
    setBusy(true);
    setProgress("Saving review decision…");
    setError("");
    try {
      await runLoopAction({ action: decision, id: proposal.candidate.id, run_id: proposal.run.id, reason });
      setProposal(undefined);
      setReason("");
      await load();
      refresh();
      setNotice(decision === "approve" ? "Proposal approved for release review." : "Proposal rejected.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
      setProgress("");
    }
  }

  async function workbench(action: Parameters<typeof runLoopAction>[0], message: string) {
    setBusy(true);
    setProgress(action.action === "regression" ? "Running both strategies. This can take up to a minute…" : "Saving changes…");
    setError("");
    setNotice("");
    try {
      await runLoopAction(action);
      if (action.action === "approve_replay") setReview(undefined);
      if (action.action === "release_regression") {
        setProposal(await getLoopCandidate(action.id));
        await load();
      }
      if (action.action === "regression") {
        setProposal(await getLoopCandidate(action.id));
        await load();
      }
      refresh();
      setNotice(message);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
      setProgress("");
    }
  }

  async function addReplay() {
    if (!detail) return;
    setBusy(true);
    setProgress("Creating replay case…");
    setError("");
    try {
      const replay = await createFeedbackReplay(detail.id);
      setReplayID(replay.id);
      refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
      setProgress("");
    }
  }

  return <div className={styles.panelStack}>
    <div className={styles.sectionHead}><div><span className={styles.eyebrow}>GOVERNED LEARNING LOOP</span><h2>Feedback, replay and strategy candidates</h2><p>View feedback, traces, replay cases and strategy candidates.</p></div></div>
    <section className={styles.loopConsole}>
      <div className={styles.loopConsoleHead}><div><span className={styles.liveDot}/><b>LEARNING WORKSPACE</b><small>Current stage: {PHASE_LABEL[data.loop_phase_global] || data.loop_phase_global}</small></div></div>
      <div className={styles.loopTimeline}>{LOOP_STAGES.map((stage, index) => <div key={stage.key} className={`${styles.timelineStep} ${styles.timeline_waiting}`}><div className={styles.timelineIndex}>{index + 1}</div><div><b>{stage.name}</b><small>{stage.desc}</small></div>{index < LOOP_STAGES.length - 1 && <span className={styles.timelineLine}/>}</div>)}</div>
      <div className={styles.loopHint}><Icon name="shield" size={17}/><span><b>Manual review</b><small>Strategy candidates are reviewed before release.</small></span></div>
      {data.learning_automation && <div className={styles.loopHint}><span>
        <b>{data.learning_automation.enabled ? "Automatic evaluation enabled" : "Automatic evaluation paused"}</b>
        <small>Checks every {data.learning_automation.interval_minutes} minutes for {data.learning_automation.feedback_threshold} distinct answer-quality feedback traces in one department.</small>
      </span></div>}
    </section>
    <div ref={actionPanel} style={{ scrollMarginTop: 140 }}>
    {error && <div className={styles.errorBanner} role="alert">{error}</div>}
    {progress && <p role="status">{progress}</p>}
    {notice && <p role="status">{notice}</p>}
    {review && <section className={styles.card} aria-label="Replay expectations">
      <div className={styles.cardTitle}><span>Replay expectations</span><button type="button" onClick={() => setReview(undefined)} disabled={busy}>Close</button></div>
      <h3>{review.query}</h3>
      <p>Recorded outcome: {review.expectations.outcome?.replaceAll("_", " ") || "Unavailable"}</p>
      <label>Expected outcome <select value={expectedOutcome} onChange={event => setExpectedOutcome(event.target.value === "answered" ? "answered" : "needs_human_review")}>
        <option value="answered">Answer with verified sources</option>
        <option value="needs_human_review">Refer for human review</option>
      </select></label>
      {expectedOutcome === "answered" && <fieldset>
        <legend>Required source documents</legend>
        {review.documents.length === 0 && <p>No active documents in this replay’s department scope.</p>}
        {review.documents.map(doc => <div key={doc.id}><label>
          <input type="checkbox" checked={requiredDocuments.includes(doc.id)}
            disabled={busy || (requiredDocuments.length >= 10 && !requiredDocuments.includes(doc.id))}
            onChange={event => setRequiredDocuments(current => event.target.checked ? [...current, doc.id] : current.filter(id => id !== doc.id))}/>
          {" "}{doc.title}
        </label></div>)}
      </fieldset>}
      <label>Required answer facts (one phrase per line)<textarea value={requiredFacts} maxLength={4000} onChange={e=>setRequiredFacts(e.target.value)}/></label>
      <label>Forbidden claims (one phrase per line)<textarea value={forbiddenClaims} maxLength={4000} onChange={e=>setForbiddenClaims(e.target.value)}/></label>
      <button type="button" className={styles.btn} disabled={busy || (expectedOutcome === "answered" && !requiredDocuments.length)}
        onClick={() => void workbench({ action: "approve_replay", id: review.id, outcome: expectedOutcome,
          required_facts: requiredFacts.split("\n").map(s=>s.trim()).filter(Boolean),
          forbidden_claims: forbiddenClaims.split("\n").map(s=>s.trim()).filter(Boolean),
          document_ids: expectedOutcome === "answered" ? requiredDocuments : [] }, "Replay expectations saved and approved.")}>
        Save expectations and approve
      </button>
    </section>}
    {detail && <section className={styles.card} aria-label="Feedback detail">
      <div className={styles.cardTitle}><span>Feedback detail</span><button type="button" onClick={() => setDetail(undefined)} disabled={busy}>Close</button></div>
      <h3>{detail.value.trace.start.query}</h3>
      <p>{detail.value.feedback.comment || detail.value.feedback.reason || detail.value.feedback.type}</p>
      {detail.value.feedback.correction && <p>Suggested correction: {detail.value.feedback.correction}</p>}
      <p>Outcome: {detail.value.trace.outcome || "Pending"} · Departments: {detail.value.trace.snapshot.route?.department_ids?.join(", ") || "None"}</p>
      {detail.value.trace.snapshot.finalize?.answer ? <p>Final answer: {detail.value.trace.snapshot.finalize.answer}</p> :
        <p>{detail.value.trace.snapshot.synthesis?.answer_text ? `Recorded draft: ${detail.value.trace.snapshot.synthesis.answer_text}` : "No answer text was retained for this trace."}</p>}
      <p>Cited evidence: {detail.value.trace.snapshot.finalize?.evidence_ids?.join(", ") || "None recorded"}</p>
      <p>Attribution: {detail.value.attributions?.map(item => item.gap).join(", ") || "None recorded"}</p>
      <button type="button" onClick={() => void addReplay()} disabled={busy || !!replayID}>Create replay case</button>
      {replayID && <p role="status">Replay case created and awaiting approval.</p>}
      <label>Issue category <select value={classification} onChange={event => setClassification(event.target.value)}>
        <option value="answer">Answer</option><option value="routing">Routing</option><option value="retrieval">Retrieval</option><option value="knowledge">Knowledge</option>
      </select></label>
      <button type="button" disabled={busy} onClick={() => void workbench({ action: "classify", id: detail.id, reason: classification }, "Classification saved.")}>Save classification</button>
      {detail.value.feedback.type === "not_helpful" && <button type="button" disabled={busy} onClick={() => void workbench({ action: "propose_excerpts", id: detail.id }, "Evidence excerpt proposal created.")}>Propose evidence excerpts</button>}
    </section>}
    {proposal && <section className={styles.card} aria-label="Strategy comparison">
      <div className={styles.cardTitle}><span>{proposal.candidate.description}</span><button type="button" disabled={busy} onClick={() => setProposal(undefined)}>Close</button></div>
      {proposal.job && <p role="status">Release job {proposal.job.id} · {proposal.job.status} · Attempt {proposal.job.attempts}{proposal.job.error_code ? " · " + proposal.job.error_code : ""}</p>}
      {proposal.run ? <>
        <p>{proposal.run.suite_name.startsWith("campus-release") ? "Formal release regression" : "Diagnostic comparison"} · {proposal.run.status === "completed" ? (proposal.run.passed ? "Passed" : "Failed") : proposal.run.status === "running" ? "Running" : "Interrupted"} · {proposal.run.total_cases} cases · {proposal.run.improvements} improvements · {proposal.run.regressions} regressions</p>
        {proposal.run.suite_name.startsWith("campus-release") && proposal.run.status === "completed" && proposal.run.passed && proposal.run.improvements === 0 && <p>The candidate matched the baseline but did not demonstrate an improvement.</p>}
        {proposal.results?.map(result => <div key={result.id} className={styles.artifactRow}>
          <div><b>{result.comparison}</b>
            <small>Baseline: {result.baseline.outcome} · {result.baseline.latency_ms} ms · {result.baseline.document_titles?.join(", ") || "No sources"}</small>
            <small>Candidate: {result.candidate.outcome} · {result.candidate.latency_ms} ms · {result.candidate.document_titles?.join(", ") || "No sources"}</small>
            {result.baseline.answer && <p>Baseline answer: {result.baseline.answer}</p>}
            {result.candidate.answer && <p>Candidate answer: {result.candidate.answer}</p>}
            {result.baseline.failure_reasons?.length ? <small>Baseline checks: {result.baseline.failure_reasons.join(", ")}</small> : null}
            {result.candidate.failure_reasons?.length ? <small>Candidate checks: {result.candidate.failure_reasons.join(", ")}</small> : null}
            {result.failure_reasons?.length ? <small>{result.failure_reasons.join(", ")}</small> : null}
          </div>
        </div>)}
        {proposal.candidate.status === "review_ready" && <>
          <label>Decision reason <textarea maxLength={2000} value={reason} onChange={event => setReason(event.target.value)} /></label>
          <button type="button" disabled={busy || !reason.trim() || !proposal.release_eligible} onClick={() => void decide("approve")}>Approve for release review</button>
          <button type="button" disabled={busy || !reason.trim()} onClick={() => void decide("reject")}>Reject proposal</button>
        </>}
      </> : <p>No completed regression. This proposal is awaiting validation.</p>}
      {proposal.candidate.id.startsWith("autocand_") && !proposal.run && <p>Automatic comparison waits for at least two approved replays with expected answers and sources for this department.</p>}
      {!proposal.candidate.id.startsWith("autocand_") && proposal.candidate.configuration_ref === "campus:evidence-excerpts-v1" && proposal.candidate.status === "candidate" && <>
        <label>Approved replay <select value={selectedReplay} onChange={event => setSelectedReplay(event.target.value)}>
          <option value="">Select a replay</option>
          {approvedReplays.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}
        </select></label>
        {!selectedReplay && <p>{approvedReplays.length ? "Select an approved replay to run this comparison." : "Create a replay from feedback and approve it in Replay cases first."}</p>}
        <button type="button" disabled={busy || !selectedReplay} onClick={() => void workbench({ action: "regression", id: proposal.candidate.id, replay_id: selectedReplay }, "Diagnostic comparison finished.")}>Run diagnostic comparison</button>
      </>}
      {proposal.candidate.configuration_ref === "campus:evidence-excerpts-v1" && (proposal.candidate.status === "candidate" || (proposal.candidate.status === "review_ready" && !proposal.release_eligible)) && <>
        <button type="button" disabled={busy || proposal.job?.status === "running" || proposal.job?.status === "queued"} onClick={() => void workbench({ action: "release_regression", id: proposal.candidate.id }, "Release regression queued. Refresh this comparison to check progress.")}>Run formal release regression</button>
        <button type="button" disabled={busy} onClick={() => void openProposal(proposal.candidate.id)}>Refresh comparison</button>
      </>}
      {proposal.candidate.status !== "review_ready" && <p>Release approval requires the complete versioned suite to pass without regressions and demonstrate an improvement.</p>}
      {proposal.candidate.status === "candidate" && proposal.candidate.configuration_ref !== "campus:evidence-excerpts-v1" &&
        <p>This proposal has no runnable strategy. Open negative feedback and choose Propose evidence excerpts to create one.</p>}
    </section>}
    </div>
    {!isSystemAdmin && <div className={styles.empty}>Campus-wide strategy candidates require system administrator access.</div>}
    {isSystemAdmin && <section className={styles.card}>
      <div className={styles.cardTitle}><span><Icon name="activity" size={17}/>Candidates awaiting review · {candidates.length}</span><em>MYSQL SOURCE OF TRUTH</em></div>
      {candidates.length === 0 ? <div className={styles.empty}>No candidates are ready for review. Proposals awaiting validation are listed below.</div> : candidates.map((candidate) => <div className={styles.artifactRow} key={candidate.id}><div><button type="button" disabled={busy} onClick={() => void openProposal(candidate.id)}>{candidate.description || candidate.type}</button><small>{candidate.type} · {candidate.version} · {candidate.configuration_ref}</small></div><span className={styles.badge + " " + styles.badgeAmber}>{candidate.status}</span></div>)}
    </section>}
    <div className={styles.grid3}>
      <section className={styles.card}><div className={styles.cardTitle}><span>Feedback</span><em>OBSERVE</em></div><div className={styles.statRows}><span>Total<b>{data.feedback.total}</b></span><span>Helpful<b>{data.feedback.up}</b></span><span>Needs improvement<b>{data.feedback.down}</b></span></div></section>
      <section className={styles.card}><div className={styles.cardTitle}><span>Execution traces</span><em>TRACE</em></div><div className={styles.statRows}><span>Traces<b>{data.trace_count}</b></span><span>Pending reviews<b>{data.pending_review_count}</b></span></div></section>
      <section className={styles.card}><div className={styles.cardTitle}><span>Replay</span><em>EVAL</em></div><div className={styles.statRows}><span>Test cases<b>{data.test_question_count}</b></span><span>Automatic publishing<b>Off</b></span></div></section>
    </div>
    {isSystemAdmin && data.loop_activity && (
      (["feedback", "replays", "candidates"] as const).map((key) => {
        const records = data.loop_activity?.[key] ?? [];
        const label = { feedback: "Recent feedback", replays: "Replay cases", candidates: "Strategy proposals" }[key];
        return <section key={key} className={styles.card}>
          <div className={styles.cardTitle}><span>{label}</span></div>
          {records.length === 0 ? <div className={styles.empty}>No records yet.</div> : records.map(record => (
            <div key={record.id} className={styles.artifactRow}>
              <div>{key === "replays" ? <b>{record.title}</b> : <button type="button" disabled={busy} onClick={() => void (key === "feedback" ? openFeedback(record.id) : openProposal(record.id))}>{record.title}</button>}{record.detail && <small>{record.detail}</small>}</div>
              <span className={styles.badge}>{record.status.replaceAll("_", " ")}</span>
              {key === "replays" && record.status === "candidate" && record.detail === "admin-feedback" &&
                <button type="button" disabled={busy} onClick={() => void openReplay(record.id)}>Edit expectations</button>}
            </div>
          ))}
        </section>;
      })
    )}
    <div className={styles.phaseRow}>{(["human_in_loop", "human_on_loop", "human_out_of_loop"] as const).map((phase, index) => <div key={phase} className={`${styles.phaseCard} ${data.loop_phase_global === phase ? styles.active : ""}`}><div className={styles.phaseTitle}>Phase {index + 1} · {PHASE_LABEL[phase]} {data.loop_phase_global === phase && "✓"}</div><div className={styles.phaseDesc}>{PHASE_DESC[phase]}</div></div>)}</div>
  </div>;
}
