"use client";
import { useCallback, useEffect, useState } from "react";
import { systemInsights, type SystemInsights, type User } from "@/lib/api";
import Icon, { type IconName } from "../Icon";
import styles from "./admin.module.css";

const PLANE_ICON: Record<string, IconName> = { working: "activity", episodic: "clock", user: "agent", organization: "building", learning: "loop" };
const PLANE_LABEL: Record<string, string> = {
  working: "Working memory",
  episodic: "Conversation memory",
  user: "User preferences",
  organization: "Organisational memory",
  learning: "Feedback and learning",
};
const SIGNAL_LABEL: Record<string,string> = { up:"Helpful",down:"Needs improvement",correction:"Corrections",copy:"Copies",follow_up:"Follow-ups",abandon:"Abandoned",verifier_pass:"Verification passed",verifier_fail:"Verification failed" };
export default function InsightsPanel({ user }: { user: User }) {
  const [data,setData]=useState<SystemInsights|null>(null); const [error,setError]=useState("");
  const load=useCallback(()=>(user.campus_role !== "system_admin") ? Promise.resolve() : systemInsights().then(setData).catch(e=>setError(String(e))),[(user.campus_role !== "system_admin")]);
  useEffect(()=>{load()},[load]);
  if((user.campus_role !== "system_admin")) return <div className={styles.empty}>System administrator access is required to view campus-wide insights.</div>;
  if(error) return <div className={styles.errorBanner}>{error}</div>;
  if(!data) return <div className={styles.loading}><span/><b>Loading system insights…</b></div>;
  const f=data.fact_plane,e=data.evolution;
  return <div className={styles.panelStack}>
    <section className={styles.heroPanel}><div><span className={styles.eyebrow}>MEMORY GOVERNANCE</span><h2>Memory and policy sources</h2><p>View saved context and the active policy sources used for answers.</p></div><div className={styles.heroBadge}><Icon name="brain" size={28}/><span><b>{data.memory_planes.reduce((n,p)=>n+p.count,0)}</b><small>Memory records</small></span></div></section>
    <div className={styles.memoryMap}>
      <div className={styles.planeRail}>{data.memory_planes.map((p,i)=><div className={styles.memoryPlane} key={p.key}><span className={styles.planeIndex}>0{i+1}</span><span className={styles.planeIcon}><Icon name={PLANE_ICON[p.key]} size={19}/></span><div><b>{PLANE_LABEL[p.key] ?? p.key}</b><code>{p.store}</code></div><strong>{p.count}</strong></div>)}</div>
      <div className={styles.factCore}><div className={styles.orbit}/><span className={styles.factIcon}><Icon name="database" size={28}/></span><small>INDEPENDENT SOURCE OF TRUTH</small><h3>Policy sources</h3><p>Policy documents, versions and excerpts</p><div className={styles.factStats}><span><b>{f.active_documents}</b>Active documents</span><span><b>{f.chunks}</b>Excerpts</span><span><b>{f.relations}</b>Relationships</span><span><b>{f.conflicts ?? "Not measured"}</b>Conflicts</span></div></div>
    </div>
    <div className={styles.grid3}>
      <div className={styles.card}><div className={styles.cardTitle}><span><Icon name="shield" size={17}/>Memory governance</span><em>GUARDRAIL</em></div><div className={styles.statRows}><span>Usage records<b>{data.governance.usage_records}</b></span><span>Stale organisational memories<b>{data.governance.stale_org_memory ?? "Not measured"}</b></span><span>Pending candidates<b>{data.governance.pending_candidates}</b></span><span>Access scope<b>{(user.campus_role !== "system_admin") ? "Department only" : "Campus-wide"}</b></span></div></div>
      <div className={styles.card}><div className={styles.cardTitle}><span><Icon name="layers" size={17}/>Strategy activity</span><em>VERSIONED</em></div><div className={styles.statRows}><span>Strategy versions<b>{e.strategy_versions ?? "Not measured"}</b></span><span>Executions<b>{e.executions}</b></span><span>Active experiments<b>{e.experiments?.filter(x=>x.status==="running").length ?? "Not measured"}</b></span><span>Proposals<b>{e.proposal_count ?? e.proposals.length}</b></span></div></div>
      <div className={styles.card}><div className={styles.cardTitle}><span><Icon name="activity" size={17}/>Experiment traffic</span><em>A/B BUCKET</em></div>{e.treatment == null || e.control == null || e.treatment + e.control === 0 ? <div className={styles.empty}>Experiment traffic is not measured.</div> : <div className={styles.bucket}><div style={{flex:e.treatment||1}}>Treatment <b>{e.treatment}</b></div><div style={{flex:e.control||1}}>Control <b>{e.control}</b></div></div>}</div>
    </div>
    <div className={styles.grid2}>
      <div className={styles.card}><div className={styles.cardTitle}><span><Icon name="activity" size={17}/>Feedback signals</span><em>OBSERVE</em></div><div className={styles.signalGrid}>{Object.entries(data.signals).map(([k,v])=><div key={k}><span>{SIGNAL_LABEL[k]||k}</span><b>{v ?? "Not measured"}</b><i style={{width:`${Math.min(100,(v ?? 0)*8)}%`}}/></div>)}</div></div>
      <div className={styles.card}><div className={styles.cardTitle}><span><Icon name="clock" size={17}/>Recent traces</span><em>TRACEABLE</em></div><div className={styles.traceList}>{data.recent_traces.length===0?<div className={styles.empty}>No recent traces</div>:data.recent_traces.slice(0,7).map(t=><div key={t.id}><span className={t.success?styles.traceOk:styles.traceFail}/><span><b>{t.query||"System review"}</b><small>{t.intent||"review"} · {t.latency_ms}ms</small></span><time>{t.created_at.slice(5,16).replace("T"," ")}</time></div>)}</div></div>
    </div>
  </div>;
}
