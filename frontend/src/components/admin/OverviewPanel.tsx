"use client";

import { departmentLabel } from "@/lib/department-label";

import type { Dashboard } from "@/lib/api";
import styles from "./admin.module.css";

export default function OverviewPanel({ data }: { data: Dashboard; refresh: () => void }) {
  const departments = data.departments ?? [];
  return (
    <div className={styles.panelStack}>
      <section className={styles.grid} aria-label="Knowledge library summary">
        <div className={styles.card}><div className={styles.metric}><span className={styles.metricValue}>{departments.length}</span><span className={styles.metricLabel}>Departments</span></div></div>
        <div className={styles.card}><div className={styles.metric}><span className={styles.metricValue}>{departments.reduce((total, department) => total + (department.doc_count ?? 0), 0)}</span><span className={styles.metricLabel}>Policy documents</span></div></div>
      </section>
      <section aria-labelledby="departments-heading">
        <h2 id="departments-heading" className={styles.title}>Departments</h2>
        {departments.length === 0 && <p className={styles.empty}>No departments are available for this account.</p>}
        <div className={styles.grid2}>
          {departments.map((department) => (
            <article key={department._id} className={styles.card}>
              <h3>{departmentLabel(department._id, department.name)}</h3>
              <p>{department.doc_count ?? 0} policy documents</p>
            </article>
          ))}
        </div>
      </section>
    </div>
  );
}
