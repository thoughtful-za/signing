import { FormEvent, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { BrandHeader } from "./BrandHeader";
import { BrandFooter } from "./BrandFooter";
import { accountRequest, cleanAccountCode } from "./accountApi";
import "./DisableAccount.css";
import { PageBackdrop } from "./PageBackdrop";
import Hint from "./Hint";

/**
 * Screen for turning a disabled account back on.
 *
 * Mount in App.tsx routes:
 *   <Route path="/auth/re-enable/:token" element={<ReenableAccountPage />} />
 * The emailed link is https://signing.co.za/auth/re-enable/<token>.
 * /auth/* already reaches the app shell through CloudFront and the SPA fallback.
 */
export function ReenableAccountPage({ onSignedIn }: { onSignedIn?: () => Promise<void> } = {}) {
  const { token = "" } = useParams();
  const nav = useNavigate();
  const [checking, setChecking] = useState(true);
  const [valid, setValid] = useState(false);
  const [needs2fa, setNeeds2fa] = useState(false);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState<{ needsVerification: boolean } | null>(null);
  const codeRef = useRef<HTMLInputElement>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    let alive = true;
    accountRequest<{ valid: boolean; needs2fa: boolean }>(`/v1/auth/account/re-enable/${encodeURIComponent(token)}`).then((res) => {
      if (!alive) return;
      setChecking(false);
      setValid(res.ok && res.data.valid === true);
      setNeeds2fa(res.data.needs2fa === true);
    });
    return () => {
      alive = false;
    };
  }, [token]);

  useEffect(() => {
    if (!checking && needs2fa && valid) codeRef.current?.focus();
  }, [checking, needs2fa, valid]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    if (needs2fa && !code) {
      setError("Enter the 6 numbers from your authenticator app, or a spare code.");
      codeRef.current?.focus();
      return;
    }
    setBusy(true);
    const res = await accountRequest<{ needsVerification?: boolean }>("/v1/auth/account/re-enable", {
      method: "POST",
      body: { token, code },
    });
    setBusy(false);
    if (res.ok) {
      setDone({ needsVerification: res.data.needsVerification === true });
      return;
    }
    if (res.data.code === "reenable_invalid") {
      setValid(false);
      return;
    }
    setError(res.data.error || "Could not turn your account back on. Try again.");
    setCode("");
    codeRef.current?.focus();
  }

  return (
    <div className="da-page">
      <PageBackdrop />
      <BrandHeader />
      <main className="da-page-main">
        <section className="da-card" aria-labelledby="da-reenable-title">
          <h1 className="da-title" id="da-reenable-title" ref={headingRef} tabIndex={-1}>Turn your account back on</h1>

          {checking && <p className="da-sub" role="status">Checking your link…</p>}

          {!checking && done && (
            <>
              <Hint as="p" className="da-notice da-notice-ok">Your account is on again and you are signed in.</Hint>
              <p className="da-sub" style={{ marginTop: 12 }}>
                Your documents are where you left them. API keys that were stopped stay stopped, so make new ones if you need them.
              </p>
              <button
                type="button"
                className="da-btn da-btn-primary"
                onClick={async () => {
                  if (onSignedIn) await onSignedIn();
                  nav(done.needsVerification ? "/verify" : "/app", { replace: true });
                }}
              >
                {done.needsVerification ? "Finish verifying your email and WhatsApp" : "Go to my dashboard"}
              </button>
            </>
          )}

          {!checking && !done && !valid && (
            <>
              <p className="da-notice da-notice-warn" role="alert">
                This link is not valid or has expired. Links work once and last 1 hour.
              </p>
              <p className="da-sub" style={{ marginTop: 12 }}>
                To get a new link, go to the sign-in page, type your email and password, and sign in. If your account is disabled, we email you a new link.
              </p>
              <Link className="da-btn da-btn-primary" to="/login">Go to sign in</Link>
            </>
          )}

          {!checking && !done && valid && (
            <form onSubmit={submit} aria-labelledby="da-reenable-title" noValidate>
              <p className="da-sub">
                Your account is disabled. Nothing was deleted. Turn it back on and you can sign in again.
              </p>
              <ol className="da-steps">
                <li>You opened the link from your email. That shows the account is yours.</li>
                {needs2fa ? (
                  <li>Enter the code from your authenticator app.</li>
                ) : (
                  <li>Press the button below.</li>
                )}
                <li>You are signed in and can carry on where you left off.</li>
              </ol>

              {needs2fa && (
                <div className="da-field">
                  <label className="da-label" htmlFor="da-reenable-code">Authenticator code</label>
                  <input
                    ref={codeRef}
                    id="da-reenable-code"
                    name="code"
                    className="da-input da-code"
                    value={code}
                    onChange={(e) => setCode(cleanAccountCode(e.target.value))}
                    autoComplete="one-time-code"
                    aria-invalid={error ? true : undefined}
                    aria-describedby={error ? "da-reenable-error" : "da-reenable-hint"}
                  />
                  <span className="da-hint" id="da-reenable-hint">The 6 numbers from your authenticator app, or one spare code.</span>
                </div>
              )}

              {error && <p className="da-notice da-notice-error" role="alert" id="da-reenable-error">{error}</p>}

              <div className="da-row">
                <button type="submit" className="da-btn da-btn-primary" disabled={busy} aria-busy={busy}>
                  {busy ? "Turning it back on…" : "Turn my account back on"}
                </button>
                <Link className="da-btn da-btn-secondary" to="/login">Not now</Link>
              </div>
            </form>
          )}
        </section>
      </main>
      <BrandFooter />
    </div>
  );
}

/**
 * Shown on the sign-in page.
 *
 * Mount in LoginPage:
 * 1. When POST /v1/auth/login fails, the shared api() helper only gives the message.
 *    Use accountRequest there, and when status is 403 and code is "account_disabled",
 *    show <DisabledAccountNotice email={email} needs2fa={data.needs2fa} />.
 * 2. When the page opens with ?disabled=1, show <AccountDisabledBanner />.
 * 3. Under the sign-in buttons add <ReenableRequestLink email={email} /> so people
 *    can ask for the email without typing a password.
 *
 * Magic link page: when POST /v1/auth/magic/consume returns code "account_disabled",
 * go to /auth/re-enable/<reenableToken>.
 */
export function AccountDisabledBanner() {
  return (
    <p className="da-notice da-notice-ok" role="status">
      Your account is disabled and you are signed out. Nothing was deleted. To come back, sign in with your password or ask for a link below.
    </p>
  );
}

export function DisabledAccountNotice({ email, needs2fa }: { email: string; needs2fa?: boolean }) {
  return (
    <div className="da-notice da-notice-warn" role="alert">
      <strong>This account is disabled.</strong> We sent an email to {email} with a link to turn it back on. Open that link within 1 hour.
      {needs2fa ? " You will also need your authenticator code." : ""} Check your spam folder if you do not see it.
    </div>
  );
}

export function ReenableRequestLink({ email }: { email: string }) {
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");

  async function send() {
    setMsg("");
    if (!email.trim()) {
      setMsg("Type your email address above first.");
      document.getElementById("login-email")?.focus();
      return;
    }
    setBusy(true);
    const res = await accountRequest("/v1/auth/account/re-enable/request", { method: "POST", body: { email } });
    setBusy(false);
    if (!res.ok) {
      setMsg(res.data.error || "Could not send that link. Try again later.");
      return;
    }
    setSent(true);
  }

  return (
    <p className="da-hint" style={{ marginTop: 12 }}>
      Disabled your account?{" "}
      {!sent ? (
        <button type="button" className="da-link" onClick={send} disabled={busy}>
          {busy ? "Sending…" : "Email me a link to turn it back on"}
        </button>
      ) : (
        <Hint as="span">If that email belongs to a disabled account, we sent a link to turn it back on.</Hint>
      )}
      {msg && <span role="alert"> {msg}</span>}
    </p>
  );
}
