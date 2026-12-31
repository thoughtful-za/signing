import { afterAuthPath } from "./afterAuth";
import { Suspense, lazy, useCallback, useEffect, useRef, useState } from "react";
import { Navigate, Route, Routes, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "./api";
import { AppShell } from "./components/AppShell";
import { readSignedInHint, writeSignedInHint } from "./signedInHint";
import { ReenableAccountPage } from "./components/ReenableAccountPage";
import { accountRequest } from "./components/accountApi";
import { LoginPage, SignupPage, VerifyGatePage } from "./pages/AuthPages";
import { CreateBusinessPage } from "./pages/CreateBusinessPage";
import { DashboardPage } from "./pages/DashboardPage";
import { HomePage } from "./pages/HomePage";
import { PricingPage } from "./pages/PricingPage";
import { InviteAcceptPage } from "./pages/InviteAcceptPage";
import { ProfilePage } from "./pages/ProfilePage";
import { SecurityPage } from "./pages/SecurityPage";
import { SecurityAlertPage } from "./pages/SecurityAlertPage";
import { SignPage } from "./pages/SignPage";
import { SignedDocumentDetailPage, SignedDocumentsPage } from "./pages/SignedDocumentsPage";
import { TemplatePreviewPage } from "./pages/TemplatePreviewPage";
import { PublicDocPage } from "./pages/PublicDocPage";
import { LibraryArticlePage, LibraryHomePage } from "./pages/LibraryPages";
import { SessionsPage } from "./pages/SessionsPage";
import { WorkspacePage } from "./pages/WorkspacePage";
import { PackageDetailPage } from "./pages/PackageDetailPage";
import { DuplicatePage } from "./pages/DuplicatePage";
const PartnerSampleDashboard = lazy(() => import("./partner/PartnerSamplePages").then((m) => ({ default: m.PartnerSampleDashboard })));
const PartnerSampleReview = lazy(() => import("./partner/PartnerSamplePages").then((m) => ({ default: m.PartnerSampleReview })));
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
        nav(res.needsVerification ? "/verify" : afterAuthPath("/app"), { replace: true });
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
  // True when the sign-in check could not reach the server. That is not a sign-out.
  const [checkFailed, setCheckFailed] = useState(false);
  const userRef = useRef<User | null>(null);
  // Last known sign-in state, read before the first paint so the home page top bar
  // does not flash "Sign in" for a signed-in person while /auth/me is loading.
  const [signedInHint, setSignedInHint] = useState<boolean>(() => readSignedInHint());

  const refreshUser = useCallback(async () => {
    try {
      const r = await api<{ user: User; needsVerification: boolean; pending2fa: boolean }>(
        "/api/v1/auth/me",
      );
      userRef.current = r.user;
      setUser(r.user);
      setPending2fa(Boolean(r.pending2fa));
      setCheckFailed(false);
      writeSignedInHint(!r.pending2fa);
      setSignedInHint(!r.pending2fa);
    } catch (err) {
      const signedOut = err instanceof ApiError && (err.status === 401 || err.status === 403);
      if (signedOut) {
        userRef.current = null;
        setUser(null);
        setPending2fa(false);
        setCheckFailed(false);
        // Only a clear "not signed in" answer removes the hint. A 503 or a
        // network error leaves it, and never signs anyone out.
        writeSignedInHint(false);
        setSignedInHint(false);
      } else if (userRef.current) {
        // A bad connection or a server error. Keep showing the signed-in page.
        setCheckFailed(false);
      } else {
        // First load could not reach the server. Do not show the sign-in page,
        // because the browser may still be signed in.
        setCheckFailed(true);
      }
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
    return <HomePage user={user && !pending2fa ? user : null} signedInHint={signedInHint} />;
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

  if (location.pathname === "/library" || location.pathname.startsWith("/library/")) {
    return <Navigate to="/lib" replace />;
  }
  if (location.pathname === "/lib" || location.pathname.startsWith("/lib/")) {
    return (
      <Routes>
        <Route path="/lib" element={<LibraryHomePage user={user} />} />
        <Route path="/lib/:category" element={<LibraryHomePage user={user} />} />
        <Route path="/lib/:category/:handle" element={<LibraryArticlePage user={user} businesses={businesses} />} />
      </Routes>
    );
  }
  if (location.pathname.startsWith("/doc/")) {
    return (
      <Routes>
        <Route path="/doc/:segment" element={<PublicDocPage user={user} businesses={businesses} />} />
        <Route path="/doc/:business/:template" element={<PublicDocPage user={user} businesses={businesses} />} />
      </Routes>
    );
  }

  // Legal partner review sample: public sample pages, desktop only, not indexed.
  if (location.pathname === "/partner/sample" || location.pathname.startsWith("/partner/sample/")) {
    return (
      <Suspense fallback={null}>
        <Routes>
          <Route path="/partner/sample" element={<PartnerSampleDashboard />} />
          <Route path="/partner/sample/review/:job" element={<PartnerSampleReview />} />
        </Routes>
      </Suspense>
    );
  }

  // Shared template preview: public, no sign-in, so it does not wait for the sign-in check.
  if (location.pathname.startsWith("/p/")) {
    return (
      <Routes>
        <Route path="/p/:token" element={<TemplatePreviewPage />} />
      </Routes>
    );
  }

  if (!ready) return null;
  if (checkFailed && !user && location.pathname.startsWith("/app")) {
    return (
      <section className="sa-card">
        <h1 className="sa-card-title">Could not reach Signing.co.za</h1>
        <p className="sa-card-sub">Check your internet connection, then try again. You have not been signed out.</p>
        <button
          type="button"
          className="btn"
          onClick={() => {
            setCheckFailed(false);
            setReady(false);
            void refreshUser();
          }}
        >
          Try again
        </button>
      </section>
    );
  }
  if (pending2fa && location.pathname.startsWith("/app")) {
    return <Navigate to="/login?step=2fa" replace />;
  }

  // Signed-in pages all share one container width, so header, body and footer line up.
  // Only the invitation and magic-link forms, which are not signed-in pages, stay narrow.
  const isNarrow =
    location.pathname.startsWith("/invite/") ||
    location.pathname.startsWith("/auth/magic/");
  const isAccountPage =
    location.pathname === "/app/security" || location.pathname === "/app/sessions";

  return (
    <AppShell
      user={user}
      businesses={businesses}
      narrow={isNarrow}
      account={isAccountPage}
      onLoggedOut={() => {
        setUser(null);
        setBusinesses([]);
        writeSignedInHint(false);
        setSignedInHint(false);
      }}
    >
      <Routes>
        <Route path="/" element={<HomePage user={user} />} />
        <Route path="/pricing" element={<PricingPage user={user} />} />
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
          path="/app/alerts/:id"
          element={user ? <SecurityAlertPage /> : <Navigate to="/login" />}
        />
        <Route
          path="/app/signed"
          element={user ? <SignedDocumentsPage /> : <Navigate to="/login?next=/app/signed" />}
        />
        <Route
          path="/app/signed/:biz/:pid"
          element={user ? <SignedDocumentDetailPage /> : <Navigate to="/login?next=/app/signed" />}
        />
        <Route
          path="/app/profile"
          element={
            user ? (
              <ProfilePage user={user} businesses={businesses} onUserUpdated={refreshUser} />
            ) : (
              <Navigate to="/login" />
            )
          }
        />
        <Route
          path="/app/b/:id/packages/:pid"
          element={user ? <PackageDetailPage /> : <Navigate to="/login" />}
        />
        <Route
          path="/app/b/:id/packages/:pid/duplicate"
          element={user ? <DuplicatePage /> : <Navigate to="/login" />}
        />
        <Route
          path="/app/sessions"
          element={
            user ? (
              <SessionsPage
                onLoggedOut={() => {
                  setUser(null);
                  setBusinesses([]);
                  writeSignedInHint(false);
                  setSignedInHint(false);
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
