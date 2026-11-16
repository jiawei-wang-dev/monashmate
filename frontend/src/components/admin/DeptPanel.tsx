"use client";

import { departmentLabel } from "@/lib/department-label";

import { useCallback, useEffect, useState } from "react";
import {
  createDepartment,
  getUploadJob,
  listDocuments,
  listDocumentVersions,
  updateDocumentStatus,
  uploadDocument,
  type Dashboard,
  type Document,
  type DocumentVersionView,
  type User,
} from "@/lib/api";
import styles from "./admin.module.css";

export default function DeptPanel({ data, refresh, user }: { data: Dashboard; refresh: () => void; user: User }) {
  const [deptId, setDeptId] = useState("");
  const [filterDept, setFilterDept] = useState("");
  const [publication, setPublication] = useState("current");
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [docs, setDocs] = useState<Document[]>([]);
  const [expanded, setExpanded] = useState<string | null>(null);
  const [versions, setVersions] = useState<Record<string, DocumentVersionView[]>>({});
  const [versionLabels, setVersionLabels] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");

  // Create a department表单
  const [nid, setNid] = useState("");
  const [nname, setNname] = useState("");
  const [ncat, setNcat] = useState("general");

  const loadDocs = useCallback(async () => {
    try {
      setDocs(await listDocuments());
    } catch (e) {
      setErr(String(e instanceof Error ? e.message : e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadDocs();
  }, [loadDocs]);

  async function onUpload(e: React.ChangeEvent<HTMLInputElement>, document?: Document) {
    const file = e.target.files?.[0];
    const target = e.target;
    const department = document?.dept_id || deptId;
    const version = document ? (versionLabels[document._id] || "").trim() : "";
    if (!file || !department) {
      setErr("Select a department and a file.");
      return;
    }
    if (document && !version) {
      setErr("Enter a version number first.");
      target.value = "";
      return;
    }
    setBusy(true);
    setMsg("");
    setErr("");
    try {
      const res = await uploadDocument(file, department, document ? { documentId: document._id, version } : undefined);
      setMsg(`《${res.file_name}》 was queued. Job ID: ${res.job_id}。`);
      let completed = false;
      for (let i = 0; i < 60; i += 1) {
        await new Promise((resolve) => setTimeout(resolve, 1000));
        const job = await getUploadJob(res.job_id);
        if (job.status === "completed") {
          setMsg(`Version published. Document ID: ${job.result?.document_id || "created"}。`);
          completed = true;
          break;
        }
        if (job.status === "failed") {
          throw new Error(job.result?.error || "Publishing failed");
        }
      }
      if (!completed) setMsg(`Submitted for processing. Job ID: ${res.job_id}；Publishing is still in progress. Check the version again shortly.`);
      target.value = "";
      await loadDocs();
      if (document) {
        const history = await listDocumentVersions(document._id);
        setVersions((current) => ({ ...current, [document._id]: history }));
        setVersionLabels((current) => ({ ...current, [document._id]: "" }));
      }
      refresh();
    } catch (ex) {
      setErr(String(ex instanceof Error ? ex.message : ex));
    } finally {
      setBusy(false);
    }
  }

  async function onCreateDept() {
    if (!nid || !nname) return;
    setErr("");
    try {
      await createDepartment({ id: nid, name: nname, category: ncat });
      setNid("");
      setNname("");
      await refresh();
    } catch (ex) {
      setErr(String(ex instanceof Error ? ex.message : ex));
    }
  }

  async function toggleStatus(doc: Document, status: string) {
    try {
      await updateDocumentStatus(doc._id, status);
      await loadDocs();
      refresh();
    } catch (ex) {
      setErr(String(ex instanceof Error ? ex.message : ex));
    }
  }

  async function showVersions(id: string) {
    if (expanded === id) { setExpanded(null); return; }
    try {
      const history = await listDocumentVersions(id);
      setVersions((current) => ({ ...current, [id]: history }));
      setExpanded(id);
      setErr("");
    } catch (cause) { setErr(cause instanceof Error ? cause.message : String(cause)); }
  }

  const depts = data.departments || [];
  const nameFor = (id: string) => departmentLabel(id, depts.find((dept) => dept._id === id)?.name);
  const departments = [...new Set(docs.map((doc) => doc.dept_id))].sort((a, b) => nameFor(a).localeCompare(nameFor(b)));
  const search = query.trim().toLowerCase();
  const matching = docs.filter((doc) =>
    (!filterDept || doc.dept_id === filterDept) &&
    (publication === "all" || (publication === "current" ? Boolean(doc.effective_version) : doc.status === publication)) &&
    (!search || [doc.title, doc.source?.file_name].some((value) => value?.toLowerCase().includes(search))));
  const isSuper = user.campus_role === "system_admin";

  return (
    <div>
      <div className={styles.sectionHead}><div><span className={styles.eyebrow}>KNOWLEDGE ASSETS</span><h2>Knowledge library</h2><p>{isSuper ? "Manage departments, upload policies and track publication." : "Manage policies for your authorised departments."}</p></div></div>
      <div className={styles.grid}>
        {isSuper && <div className={styles.card}>
          <h3>Create a department</h3>
          <div className={styles.row} style={{ marginBottom: 8 }}>
            <input className={styles.input} placeholder="ID (e.g. dept_services)" value={nid} onChange={(e) => setNid(e.target.value)} />
            <input className={styles.input} placeholder="Name (e.g. Student Services)" value={nname} onChange={(e) => setNname(e.target.value)} />
          </div>
          <div className={styles.row}>
            <select className={styles.select} value={ncat} onChange={(e) => setNcat(e.target.value)}>
              <option value="general">General</option>
              <option value="academic">Academic affairs</option>
              <option value="student">Student services</option>
              <option value="finance">Finance</option>
              <option value="admin">Administration</option>
              <option value="logistics">Campus services</option>
            </select>
            <button className={styles.btn} onClick={onCreateDept} disabled={!nid || !nname}>
              Create
            </button>
          </div>
        </div>}

        <div className={styles.card}>
          <h3>Upload a policy</h3>
          <div className={styles.row} style={{ marginBottom: 8 }}>
            <select className={styles.select} value={deptId} onChange={(e) => setDeptId(e.target.value)}>
              <option value="">Select a department</option>
              {depts.map((d) => (
                <option key={d._id} value={d._id}>
                  {departmentLabel(d._id, d.name)}
                </option>
              ))}
            </select>
          </div>
          <label className={styles.filePicker}><input type="file" accept=".pdf,.docx,.md,.txt,.html" onChange={onUpload} disabled={busy || !deptId} /><span>Choose a policy file</span></label>
          <div className={styles.muted} style={{ marginTop: 8 }}>
            Accepted formats: PDF, Word, Markdown, plain text and HTML.
          </div>
          {busy && <div className={styles.muted} style={{ marginTop: 8 }}>Processing…</div>}
        </div>
      </div>

      {msg && <div style={{ marginTop: 12, color: "#15803d", fontSize: 13 }}>{msg}</div>}
      {err && <div className={styles.error} style={{ marginTop: 12 }}>{err}</div>}

      <h2 className={styles.title} style={{ marginTop: 24 }}>Policies</h2>
      <div className={styles.browseControls}>
        <label>Search policies<input className={styles.input} type="search" placeholder="Title or file name" value={query} onChange={(e) => setQuery(e.target.value)} /></label>
        <label>Department<select className={styles.select} value={filterDept} onChange={(e) => setFilterDept(e.target.value)}>
          <option value="">All departments</option>{departments.map((id) => <option key={id} value={id}>{nameFor(id)}</option>)}
        </select></label>
        <label>Publication<select className={styles.select} value={publication} onChange={(e) => setPublication(e.target.value)}>
          <option value="current">Currently effective</option><option value="all">All policies</option><option value="pending">Awaiting publication</option><option value="failed">Publication failed</option><option value="archived">Archived</option>
        </select></label>
      </div>
      <p className={styles.muted} role="status">{loading ? "Loading policies…" : matching.length + " of " + docs.length + " policies"}</p>
      {!loading && !err && !matching.length && <div className={styles.empty}>No policies match these filters.</div>}
      {departments.map((id) => {
        const group = matching.filter((doc) => doc.dept_id === id).sort((a, b) => a.title.localeCompare(b.title));
        if (!group.length) return null;
        return <section className={styles.browseGroup} key={id}>
          <h3>{nameFor(id)} <span className={styles.muted}>({group.length})</span></h3>
          {group.map((doc) => (
            <article key={doc._id} className={styles.browseItem}>
              <div className={styles.browseLine}>
                <div><strong>{doc.title}</strong><small>{doc.source?.file_name || doc.doc_type}</small></div>
                <div><small>Current version</small><strong>{doc.effective_version ? "V" + doc.effective_version : "None"}</strong></div>
                <div><small>Latest submission</small><strong>{doc.version && "V" + doc.version + " · "}{versionStatus(doc.status)}</strong></div>
                <button className={styles.btnGhost} aria-expanded={expanded === doc._id} onClick={() => void showVersions(doc._id)}>{expanded === doc._id ? "Hide versions" : "View versions"}</button>
              </div>
              {expanded === doc._id && <>
                <VersionHistory versions={versions[doc._id] || []} />
                {doc.effective_version && <button className={styles.btnGhost} onClick={() => void toggleStatus(doc, "archived")}>Archive</button>}
                <div className={styles.row} style={{ marginTop: 12 }}>
                  <input className={styles.input} aria-label={`${doc.title} new version number`} placeholder="Version number, e.g. 2.0" value={versionLabels[doc._id] || ""} onChange={(event) => setVersionLabels((current) => ({ ...current, [doc._id]: event.target.value }))} disabled={busy} />
                  <label className={styles.filePicker}><input type="file" accept=".pdf,.docx,.md,.txt,.html" onChange={(event) => void onUpload(event, doc)} disabled={busy || !(versionLabels[doc._id] || "").trim()} /><span>Upload new version</span></label>
                </div>
                <p className={styles.muted}>The current version stays available while the new version is being published.</p>
              </>}
            </article>
          ))}
        </section>;
      })}
    </div>
  );
}

function VersionHistory({ versions }: { versions: DocumentVersionView[] }) {
  const now = Date.now();
  const active = versions.find((version) => version.status === "active" &&
    (!version.effective_at || new Date(version.effective_at).getTime() <= now) &&
    (!version.expires_at || new Date(version.expires_at).getTime() > now));
  const latest = versions[0];
  return <div className={styles.card} style={{ marginTop: 12 }}>
    <h4>Current version: {active ? `V${active.version} · ${active.source_filename}` : "No active version"}</h4>
    <p>Latest submission: {latest ? `V${latest.version} · ${versionStatus(latest.status)}` : "No versions"}</p>
    {versions.map((version) => <div className={styles.artifactRow} key={version.id}>
      <div><b>V{version.version} · {versionStatus(version.status)}</b><small>{version.source_filename} · {version.created_at?.slice(0, 19).replace("T", " ")}</small></div>
      <span>{version.id === active?.id ? "Available for answers" : version.status === "active" ? "Outside validity period" : version.status === "pending" ? "Awaiting publication" : version.status === "failed" ? "Publication failed" : "Previous version"}</span>
    </div>)}
  </div>;
}

function versionStatus(status: string) {
  return ({ active: "Published", pending: "Awaiting publication", failed: "Publication failed", archived: "Archived" } as Record<string, string>)[status] ?? status;
}
