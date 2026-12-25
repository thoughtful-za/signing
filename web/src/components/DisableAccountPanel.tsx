import { FormEvent, useEffect, useRef, useState } from "react";
import { accountRequest, cleanAccountCode } from "./accountApi";
import "./DisableAccount.css";

type BusinessRef = { id: string; name: string };
type Proof = "2fa" | "password" | "email_link" | "email_link_required";
type Status = { email: string; totpEnabled: boolean; canDisable: boolean; blockingBusinesses: BusinessRef[]; hasPassword?: boolean; proof?: Proof };

/**
 * "Disable my account" card for the Security page.
 *
 * Mount: in SecurityPage, after the last card, add
 *   <DisableAccountPanel onDisabled={() => navigate("/login?disabled=1")} />
 */
export function DisableAccountPanel({ onDisabled }: { onDisabled?: () => void }) {
  const [status, setStatus] = useState<Status | null>(null);
  const [loadError, setLoadError] = useState("");
  const [open, setOpen] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [code, setCode] = useState("");
  const [currentPassword, setCurrentPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [errorField, setErrorField] = useState<"confirm" | "code" | "password" | null>(null);
  const [blocking, setBlocking] = useState<BusinessRef[]>([]);
  const [done, setDone] = useState(false);
  const checkRef = useRef<HTMLInputElement>(null);
  const codeRef = useRef<HTMLInputElement>(null);
  const pwRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let alive = true;
    accountRequest<Status>("/v1/auth/account/disable").then((res) => {
      if (!alive) return;
      if (res.ok) setStatus(res.data);
      else setLoadError(res.status === 401 ? "Sign in to see this." : res.data.error || "Could not load this section.");
    });
    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    if (open) checkRef.current?.focus();
  }, [open]);

  const proof: Proof = status?.proof || (status?.totpEnabled ? "2fa" : status?.hasPassword ? "password" : "email_link_required");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    setErrorField(null);
    if (!confirmed) {
      setError("Tick the box to confirm you want to disable your account.");
      setErrorField("confirm");
      checkRef.current?.focus();
      return;
    }
    if (proof === "2fa" && !code) {
      setError("Enter the 6 numbers from your authenticator app, or a spare code.");
      setErrorField("code");
      codeRef.current?.focus();
      return;
    }
    if (proof === "password" && !currentPassword) {
      setError("Enter your current password.");
      setErrorField("password");
      pwRef.current?.focus();
      return;
    }
    setBusy(true);
    const body: Record<string, unknown> = { confirm: true };
    if (proof === "2fa") body.code = code;
    if (proof === "password") body.currentPassword = currentPassword;
    if (proof === "email_link" && status?.hasPassword) body.forgot = true;
    const res = await accountRequest<{ disabled?: boolean }>("/v1/auth/account/disable", {
      method: "POST",
      body,
    });
    setBusy(false);
    if (res.ok) {
      setDone(true);
      if (onDisabled) onDisabled();
      else window.location.assign("/login?disabled=1");
      return;
    }
    if (res.data.code === "last_admin") {
      setBlocking((res.data as unknown as { businesses?: BusinessRef[] }).businesses || []);
      setOpen(false);
      return;
    }
    setError(res.data.error || "Could not disable your account. Try again.");
    if (res.data.code === "2fa_invalid" || res.data.code === "2fa_required") {
      setErrorField("code");
      setCode("");
      codeRef.current?.focus();
    }
    if (res.data.code === "current_password_wrong" || res.data.code === "current_password_required") {
      setErrorField("password");
      setCurrentPassword("");
      pwRef.current?.focus();
    }
    if (res.data.code === "email_link_required") {
      setError("To confirm it is you, sign out, sign in again with the link we email you, and come back here within 15 minutes.");
    }
  }

  const blocked = blocking.length > 0 ? blocking : status && !status.canDisable ? status.blockingBusinesses : [];

  return (
    <section className="da-card" aria-labelledby="da-disable-title">
      <h2 className="da-title" id="da-disable-title">Disable my account</h2>
      <p className="da-sub">
        Disabling pauses your account. Nothing is deleted. You can turn it back on later with a link we email to you.
      </p>

      {loadError && <p className="da-notice da-notice-error" role="alert">{loadError}</p>}

      {done && (
        <p className="da-notice da-notice-ok" role="status">
          Your account is disabled and you are signed out. Check your email when you want to turn it back on.
        </p>
      )}

      {!done && status && (
        <>
          <ol className="da-steps">
            <li><strong>You are signed out</strong> on every phone and computer.</li>
            <li><strong>Your API keys stop working.</strong> They stay stopped even after you come back, so make new ones if you need them.</li>
            <li><strong>You cannot sign in</strong> until you turn the account back on.</li>
            <li><strong>Your documents stay.</strong> Documents, audit trails and signing links you already sent keep working for your clients.</li>
            <li><strong>Coming back:</strong> try to sign in, or open the sign-in page and choose "Turn my account back on". We email {status.email} a link. If you use 2FA, you also enter your authenticator code.</li>
          </ol>

          {blocked.length > 0 && (
            <div className="da-notice da-notice-warn" role="alert">
              You are the only active Admin of {blocked.length === 1 ? "this business" : "these businesses"}, and other people are in {blocked.length === 1 ? "it" : "them"}:
              <ul>
                {blocked.map((b) => (
                  <li key={b.id}>{b.name}</li>
                ))}
              </ul>
              Make someone else an Admin there first. Then come back here to disable your account.
            </div>
          )}

          {blocked.length === 0 && !open && (
            <button type="button" className="da-btn da-btn-secondary" data-sg-control="acct.disable_open" data-sg-serious="true" onClick={() => setOpen(true)}>
              Disable my account
            </button>
          )}

          {blocked.length === 0 && open && (
            <form onSubmit={submit} aria-labelledby="da-disable-title" noValidate>
              <label className="da-check">
                <input
                  ref={checkRef}
                  type="checkbox"
                  name="confirm"
                  checked={confirmed}
                  onChange={(e) => setConfirmed(e.target.checked)}
                  aria-invalid={errorField === "confirm" ? true : undefined}
                  aria-describedby={errorField === "confirm" ? "da-disable-error" : undefined}
                />
                <span>Yes, disable my account. I understand I will be signed out and my API keys will stop.</span>
              </label>

              {proof === "email_link_required" && (
                <p className="da-notice da-notice-warn" role="status">
                  To confirm it is you, sign out, sign in again with the link we email you, and come back here within 15 minutes.
                </p>
              )}

              {proof === "email_link" && (
                <p className="da-hint" style={{ marginBottom: 12 }}>
                  You signed in with the link we emailed you less than 15 minutes ago, so you do not need to type anything else here.
                </p>
              )}

              {proof === "password" && (
                <div className="da-field">
                  <label className="da-label" htmlFor="da-disable-password">Current password</label>
                  <input
                    ref={pwRef}
                    id="da-disable-password"
                    name="current-password"
                    type="password"
                    className="da-input"
                    value={currentPassword}
                    onChange={(e) => setCurrentPassword(e.target.value)}
                    autoComplete="current-password"
                    aria-invalid={errorField === "password" ? true : undefined}
                    aria-describedby={errorField === "password" ? "da-disable-error" : "da-disable-password-hint"}
                  />
                  <span className="da-hint" id="da-disable-password-hint">
                    This shows it is really you. Forgot it? Sign out, sign in with the link we email you, and come back here within 15 minutes.
                  </span>
                </div>
              )}

              {proof === "2fa" && (
                <div className="da-field">
                  <label className="da-label" htmlFor="da-disable-code">Authenticator code</label>
                  <input
                    ref={codeRef}
                    id="da-disable-code"
                    name="code"
                    className="da-input da-code"
                    value={code}
                    onChange={(e) => setCode(cleanAccountCode(e.target.value))}
                    autoComplete="one-time-code"
                    inputMode="text"
                    aria-invalid={errorField === "code" ? true : undefined}
                    aria-describedby={errorField === "code" ? "da-disable-error" : "da-disable-code-hint"}
                  />
                  <span className="da-hint" id="da-disable-code-hint">The 6 numbers from your authenticator app, or one spare code.</span>
                </div>
              )}

              {error && <p className="da-notice da-notice-error" role="alert" id="da-disable-error">{error}</p>}

              <div className="da-row" style={{ marginTop: 14 }}>
                <button type="submit" className="da-btn da-btn-danger" data-sg-control="acct.disable_submit" data-sg-serious="true" disabled={busy || proof === "email_link_required"} aria-busy={busy}>
                  {busy ? "Disabling…" : "Disable my account"}
                </button>
                <button
                  type="button"
                  className="da-btn da-btn-secondary"
                  disabled={busy}
                  onClick={() => {
                    setOpen(false);
                    setError("");
                    setConfirmed(false);
                    setCode("");
                  }}
                >
                  Keep my account on
                </button>
              </div>
            </form>
          )}
        </>
      )}
    </section>
  );
}
