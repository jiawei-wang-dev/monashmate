"use client";

import { departmentLabel } from "@/lib/department-label";

import { useCallback, useEffect, useState } from "react";
import { dashboard, type Dashboard, type User } from "@/lib/api";
import { Mark } from "./Campus";
import Icon, { type IconName } from "./Icon";
import styles from "./admin/admin.module.css";
import OverviewPanel from "./admin/OverviewPanel";
import DeptPanel from "./admin/DeptPanel";
import ReviewPanel from "./admin/ReviewPanel";
import LoopPanel from "./admin/LoopPanel";
import AgentPanel from "./admin/AgentPanel";
import InsightsPanel from "./admin/InsightsPanel";

type Tab = "overview" | "dept" | "review" | "loop" | "insights" | "agent";
const TABS: { key: Tab; label: string; sub: string; icon: IconName }[] = [
  { key: "overview", label: "Overview", sub: "Campus activity", icon: "grid" },
  { key: "dept", label: "Knowledge library", sub: "Policies and versions", icon: "building" },
  { key: "review", label: "Review queue", sub: "Cases that need a decision", icon: "review" },
  { key: "loop", label: "Quality improvement", sub: "Feedback and strategy candidates", icon: "loop" },
  { key: "insights", label: "Memory and experiments", sub: "System insights", icon: "brain" },
  { key: "agent", label: "Department agents", sub: "Department configuration", icon: "agent" },
];

export default function AdminDashboard({ user, onLogout }: { user: User; onLogout: () => void }) {
  const [tab, setTab] = useState<Tab>("overview");
  const [data, setData] = useState<Dashboard | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [sideOpen, setSideOpen] = useState(false);
  const isSuper = user.campus_role === "system_admin";

  const refresh = useCallback(async () => {
    try { setData(await dashboard()); setError(""); }
    catch (e) { setError(String(e instanceof Error ? e.message : e)); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { refresh(); }, [refresh]);
  useEffect(() => {
    if (!sideOpen) return;
    const close = (e: KeyboardEvent) => { if (e.key === "Escape") setSideOpen(false); };
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [sideOpen]);
  const current = TABS.find(t => t.key === tab)!;

  return <div className={styles.wrap}>
    <aside id="workspace-menu" className={`${styles.sidebar} ${sideOpen ? styles.sidebarMobileOpen : ""}`}>
      <div className={styles.brand}><Mark/><span><b>MonashMate</b><small>Campus administration</small></span></div>
      <div className={styles.scopeCard}><span className={styles.scopeIcon}><Icon name={isSuper ? "shield" : "building"} size={17}/></span><span><b>{isSuper ? "System workspace" : "Department workspace"}</b><small>{isSuper ? "Campus-wide access" : `${(user.department_ids ?? []).map(id => departmentLabel(id)).join(", ")} · Department access`}</small></span></div>
      <nav className={styles.nav}>{TABS.filter(t => isSuper || !["review", "loop", "insights"].includes(t.key)).map(t => <button key={t.key} aria-current={tab === t.key ? "page" : undefined} className={`${styles.navItem} ${tab === t.key ? styles.navActive : ""}`} onClick={() => {setTab(t.key);setSideOpen(false)}}>
        <span className={styles.navIcon}><Icon name={t.icon} size={18}/></span><span><b>{t.label}</b><small>{t.sub}</small></span>
        {t.key === "review" && (data?.pending_review_count || 0) > 0 && <em>{data!.pending_review_count}</em>}
      </button>)}</nav>
      <div className={styles.sidebarFoot}><div className={styles.live}><span/> {process.env.NEXT_PUBLIC_MM_REPLAY === "true" ? "Local samples" : error ? "Connection failed" : data ? "Workspace connected" : "Connecting…"}</div><button onClick={onLogout}><Icon name="logout" size={16}/>Sign out</button></div>
    </aside>
    {sideOpen && <button className={styles.backdrop} onClick={() => setSideOpen(false)} aria-label="Close menu"/>}
    <section className={styles.workspace}>
      <header className={styles.header}>
        <button aria-label="Workspace menu" aria-controls="workspace-menu" aria-expanded={sideOpen} className={styles.mobileMenu} onClick={() => setSideOpen(true)}><Icon name="menu"/></button>
        <div><div className={styles.breadcrumb}>Workspace / {isSuper ? "Campus" : (user.department_ids ?? []).map(id => departmentLabel(id)).join(", ")}</div><h1>{current.label}</h1><p>{current.sub}</p></div>
        <div className={styles.headerRight}><button aria-label="Refresh" className={styles.refreshBtn} onClick={refresh}><Icon name="refresh" size={16}/>Refresh</button><div className={styles.avatar}>{user.name.slice(0,1)}</div><div className={styles.userInfo}><b>{user.name}</b><small>{isSuper ? "System administrator" : "Department administrator"}</small></div></div>
      </header>
      <main className={styles.body}>
        {error && <div className={styles.errorBanner}><Icon name="shield" size={17}/>{error}</div>}
        {loading ? <div className={styles.loading}><span/><b>Loading workspace…</b><small>Fetching campus data</small></div> : !data ? <button className={styles.btn} onClick={refresh}>Try again</button> : <>
          {tab === "overview" && <OverviewPanel data={data} refresh={refresh}/>}
          {tab === "dept" && <DeptPanel data={data} refresh={refresh} user={user}/>}
          {tab === "review" && <ReviewPanel refresh={refresh} user={user}/>}
          {tab === "loop" && <LoopPanel data={data} refresh={refresh} user={user}/>}
          {tab === "insights" && <InsightsPanel user={user}/>}
          {tab === "agent" && <AgentPanel data={data}/>}
        </>}
      </main>
    </section>
  </div>;
}
