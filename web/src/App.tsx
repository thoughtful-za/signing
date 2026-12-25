import { useCallback, useEffect, useRef, useState } from "react";
import { Navigate, Route, Routes, useLocation, useNavigate, useParams } from "react-router-dom";
import { api } from "./api";
import { AppShell } from "./components/AppShell";
import { ReenableAccountPage } from "./components/ReenableAccountPage";
import { accountRequest } from "./components/accountApi";
import { LoginPage, SignupPage, VerifyGatePage } from "./pages/AuthPages";
import { CreateBusinessPage } from "./pages/CreateBusinessPage";
import { DashboardPage } from "./pages/DashboardPage";
import { HomePage } from "./pages/HomePage";
import { InviteAcceptPage } from "./pages/InviteAcceptPage";
import { SecurityPage } from "./pages/SecurityPage";
import { SignPage } from "./pages/SignPage";
import { SessionsPage } from "./pages/SessionsPage";
import { WorkspacePage } from "./pages/WorkspacePage";
import { Business, User } from "./types";

function MagicConsume({ onSignedIn }: { onSignedIn: () => Promise<void> }) {
  const { token } = useParams();
  const nav = useNavigate();
  const [error, setError] = useState("");
  const consumedTokenRef = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!token || consumedTokenRef.current === token) return;
    consumedTokenRef.current = token;
    accountRequest<{ needsVerification: boolean; pending2fa: boolean; reenableToken?: string }>("/v1/auth/magic/consume", {
      method: "POST",
      body: { token },
    })
      .then(async (r) => {
        if (r.status === 403 && r.data.code === "account_disabled" && r.data.reenableToken) {
          nav("/auth/re-enable/" + encodeURIComponent(r.data.reenableToken), { replace: true });
          return;
        }
        if (!r.ok) {
          setError(r.data.error || "That sign-in link is not valid.");
          return;
        }
        const res = r.data;
        await onSignedIn();
        if (res.pending2fa) {
          nav(res.needsVerification ? "/login?step=2fa&next=/verify" : "/login?step=2fa", { replace: true });
          return;
        }
        nav(res.needsVerification ? "/verify" : "/app", { replace: true });
      })
      .catch((err) => setError((err as Error).message));
  }, [token, nav, onSignedIn]);
  return (
    <section className="sa-card">
      <h1 className="sa-card-title">{error ? "Could not sign you in" : "Signing you in…"}</h1>
      <p className="sa-card-sub" style={{ marginBottom: 0 }}>
        {error || "Checking your sign-in link now."}
      </p>
    </section>
  );
}

export default function App() {
  const location = useLocation();
  const [user, setUser] = useState<User | null>(null);
  const [pending2fa, setPending2fa] = useState(false);
  const [ready, setReady] = useState(false);
  const [businesses, setBusinesses] = useState<Business[]>([]);
  const [businessesLoading, setBusinessesLoading] = useState(false);
  const [businessesError, setBusinessesError] = useState("");

  const refreshUser = useCallback(async () => {
    try {
      const r = await api<{ user: User; needsVerification: boolean; pending2fa: boolean }>(
        "/api/v1/auth/me",
      );
      setUser(r.user);
      setPending2fa(Boolean(r.pending2fa));
    } catch {
      setUser(null);
      setPending2fa(false);
    } finally {
      setReady(true);
    }
  }, []);

  const refreshBusinesses = useCallback(async () => {
    setBusinessesLoading(true);
    setBusinessesError("");
    try {
      const r = await api<{ businesses: Business[] }>("/api/v1/businesses");
      setBusinesses(r.businesses || []);
    } catch (err) {
      setBusinessesError((err as Error).message || "Could not load businesses.");
    } finally {
      setBusinessesLoading(false);
    }
  }, []);

  useEffect(() => {
    refreshUser();
  }, [location.pathname, refreshUser]);

  useEffect(() => {
    if (!user) {
      setBusinesses([]);
      return;
    }
    refreshBusinesses();
  }, [user?.id, refreshBusinesses]);

  if (location.pathname === "/") {
    return <HomePage user={user} />;
  }
  if (location.pathname === "/signup") {
    return <SignupPage />;
  }
  if (location.pathname === "/login") {
    return <LoginPage onSignedIn={refreshUser} />;
  }
  if (location.pathname === "/verify") {
    return <VerifyGatePage />;
  }
  if (location.pathname.startsWith("/auth/re-enable/")) {
    return (
      <Routes>
        <Route path="/auth/re-enable/:token" element={<ReenableAccountPage onSignedIn={refreshUser} />} />
      </Routes>
    );
  }
  if (location.pathname.startsWith("/s/")) {
    return (
      <Routes>
        <Route path="/s/:code" element={<SignPage />} />
      </Routes>
    );
  }

  if (!ready) return null;
  if (pending2fa && location.pathname.startsWith("/app")) {
    return <Navigate to="/login?step=2fa" replace />;
  }

  const isNarrow =
    location.pathname === "/app/security" ||
    location.pathname === "/app/sessions" ||
    location.pathname.startsWith("/invite/") ||
    location.pathname.startsWith("/auth/magic/");

  return (
    <AppShell
      user={user}
      businesses={businesses}
      narrow={isNarrow}
      onLoggedOut={() => {
        setUser(null);
        setBusinesses([]);
      }}
    >
      <Routes>
        <Route path="/" element={<HomePage user={user} />} />
        <Route path="/signup" element={<SignupPage />} />
        <Route path="/login" element={<LoginPage onSignedIn={refreshUser} />} />
        <Route path="/verify" element={<VerifyGatePage />} />
        <Route path="/auth/magic/:token" element={<MagicConsume onSignedIn={refreshUser} />} />
        <Route
          path="/invite/:token"
          element={
            <InviteAcceptPage
              onJoined={async () => {
                await refreshUser();
                await refreshBusinesses();
              }}
            />
          }
        />
        <Route path="/s/:code" element={<SignPage />} />
        <Route
          path="/app"
          element={
            user ? (
              <DashboardPage
                user={user}
                businesses={businesses}
                businessesLoading={businessesLoading}
                businessesError={businessesError}
                onReloadBusinesses={refreshBusinesses}
              />
            ) : (
              <Navigate to="/login" />
            )
          }
        />
        <Route
          path="/app/businesses/new"
          element={
            user ? (
              <CreateBusinessPage user={user} onCreated={refreshBusinesses} />
            ) : (
              <Navigate to="/login" />
            )
          }
        />
        <Route path="/app/b/:id" element={user ? <WorkspacePage /> : <Navigate to="/login" />} />
        <Route
          path="/app/sessions"
          element={
            user ? (
              <SessionsPage
                onLoggedOut={() => {
                  setUser(null);
                  setBusinesses([]);
                }}
              />
            ) : (
              <Navigate to="/login" />
            )
          }
        />
        <Route
          path="/app/security"
          element={
            user ? (
              <SecurityPage user={user} onUserUpdated={refreshUser} />
            ) : (
              <Navigate to="/login" />
            )
          }
        />
      </Routes>
    </AppShell>
  );
}
