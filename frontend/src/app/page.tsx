"use client";

import { useCallback, useEffect, useState } from "react";
import { clearToken, me, type User } from "@/lib/api";
import { Mark } from "@/components/Campus";
import Login from "@/components/Login";
import Chat from "@/components/Chat";
import AdminDashboard from "@/components/AdminDashboard";

export default function Home() {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    me()
      .then(setUser)
      .catch(() => setUser(null))
      .finally(() => setLoading(false));
  }, []);

  const onLogin = useCallback((u: User) => setUser(u), []);

  const onLogout = useCallback(() => {
    clearToken();
    setUser(null);
  }, []);

  if (loading) {
    return (
      <div className="startup" role="status">
        <Mark/> Opening MonashMate…
      </div>
    );
  }

  if (!user) {
    return <Login onLogin={onLogin} />;
  }

  if (user.role === "admin") {
    return <AdminDashboard user={user} onLogout={onLogout} />;
  }

  return <Chat user={user} onLogout={onLogout} />;
}
