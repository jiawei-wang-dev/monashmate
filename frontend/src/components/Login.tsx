"use client";

import { useState } from "react";
import { login, setToken, type User } from "@/lib/api";
import { Mark, Campus } from "./Campus";
import Icon from "./Icon";
import styles from "./Login.module.css";

const DEMOS = [
  { type: "Student", user: "student", pass: "student123", desc: "Ask questions and check policy sources", icon: "chat" as const },
  { type: "Department administrator", user: "jwc_admin", pass: "admin123", desc: "Manage department policies and versions", icon: "building" as const },
  { type: "System administrator", user: "admin", pass: "admin123", desc: "Manage campus policies and reviews", icon: "shield" as const },
];

export default function Login({ onLogin }: { onLogin: (user: User) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (busy) return;
    setError(""); setBusy(true);
    try {
      const res = await login(username.trim(), password);
      setToken(res.token); onLogin(res.user);
    } catch (err) { setError(String(err instanceof Error ? err.message : err)); }
    finally { setBusy(false); }
  }

  return (
    <div className={styles.wrap}>
      <section className={styles.identity}>
        <header className={styles.wordmark}><Mark/>MonashMate</header>
        <div className={styles.campus}><Campus/>
          <h1>Campus policies, <em>explained.</em></h1>
          <p>Ask a question and read the source alongside the answer.</p>
        </div>
      </section>
      <section className={styles.loginSide}>
        <form className={styles.card} onSubmit={submit}>

          <div className={styles.formBody}>
          <div className={styles.cardHead}>

            <h2>Sign in</h2>
            <p>{process.env.NEXT_PUBLIC_MM_REPLAY==="true"?"Local samples only. Choose a preview account below.":"Sign in with your MonashMate account."}</p>
          </div>
          <label className={styles.field}><span>Username</span><div className={styles.inputWrap}><Icon name="agent" size={17}/><input value={username} onChange={e => setUsername(e.target.value)} autoComplete="username" required /></div></label>
          <label className={styles.field}><span>Password</span><div className={styles.inputWrap}><Icon name="shield" size={17}/><input type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" required /></div></label>
          {error && <div className={styles.error} role="alert">{error}</div>}
          <button className={styles.submit} type="submit" disabled={busy}>{busy ? <><span className={styles.spinner}/>Signing in…</> : <>Sign in <Icon name="arrow" size={17}/></>}</button>
          {process.env.NEXT_PUBLIC_MONASHMATE_DEMO === "true" && <>
          <div className={styles.divider}><span>Preview accounts</span></div>
          <div className={styles.demoList}>{DEMOS.map(d => <button key={d.user} type="button" className={styles.demo} onClick={() => { setUsername(d.user); setPassword(d.pass); setError(""); }}>
            <span className={styles.demoIcon}><Icon name={d.icon} size={17}/></span><span><b>{d.type}</b><small>{d.desc}</small></span><code>{d.user}</code>
          </button>)}</div>
          </>}

          </div>
        </form>
      </section>
    </div>
  );
}
