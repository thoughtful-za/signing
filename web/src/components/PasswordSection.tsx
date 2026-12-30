import { FormEvent, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { api, ApiError } from "../api";
import { focusSoon } from "../formFocus";
import Hint, { useHintState } from "./Hint";

// Matches backend validate.Password: counted in characters, not bytes.
export const PASSWORD_MIN_LENGTH = 10;

type Proof = "2fa" | "password" | "email_link" | "email_link_required";

export function passwordRuleError(password: string, confirm: string): { field: "password" | "confirm"; message: string } | null {
  if (password === "") {
    return { field: "password", message: "Type a new password first." };
  }
  if ([...password].length < PASSWORD_MIN_LENGTH) {
    return {
      field: "password",
      message: `Your password needs at least ${PASSWORD_MIN_LENGTH} characters. It has ${[...password].length} now.`,
    };
  }
  if (confirm === "") {
    return { field: "confirm", message: "Type the same password again to confirm it." };
  }
  if (password !== confirm) {
    return { field: "confirm", message: "The two passwords are not the same. Check both boxes and try again." };
  }
  return null;
}

function cleanCode(raw: string): string {
  return raw.replace(/[^0-9a-zA-Z]/g, "").slice(0, 8);
}

export function PasswordSection({ email }: { email: string }) {
  const [proof, setProof] = useState<Proof | null>(null);
  const [hasPassword, setHasPassword] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [current, setCurrent] = useState("");
  const [code, setCode] = useState("");
  const [useRecovery, setUseRecovery] = useState(false);
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [show, setShow] = useState(false);
  const [busy, setBusy] = useState(false);
  const [fieldError, setFieldError] = useState<"current" | "code" | "password" | "confirm" | null>(null);
  const [error, setError] = useState("");
  const [success, setSuccess] = useHintState("");
  const currentRef = useRef<HTMLInputElement>(null);
  const codeRef = useRef<HTMLInputElement>(null);
  const pwRef = useRef<HTMLInputElement>(null);
  const confirmRef = useRef<HTMLInputElement>(null);

  async function loadProof() {
    try {
      const me = await api<{ hasPassword?: boolean; passwordProof?: Proof }>("/api/v1/auth/me");
      setHasPassword(me.hasPassword === true);
      setProof(me.passwordProof || (me.hasPassword ? "password" : "email_link_required"));
      setLoadError("");
    } catch {
      setLoadError("Could not load this section. Refresh the page to try again.");
    }
  }

  useEffect(() => {
    void loadProof();
  }, []);

  function clearMessages() {
    if (error) setError("");
    if (fieldError) setFieldError(null);
    if (success) setSuccess("");
  }

  function focusField(field: "current" | "code" | "password" | "confirm") {
    const ref = field === "current" ? currentRef : field === "code" ? codeRef : field === "password" ? pwRef : confirmRef;
    focusSoon(() => ref.current, true);
  }

  function fail(field: "current" | "code" | "password" | "confirm", message: string) {
    setFieldError(field);
    setError(message);
    focusField(field);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy || !proof) return;
    setSuccess("");
    if (proof === "password" && current === "") {
      fail("current", "Type your current password first.");
      return;
    }
    if (proof === "2fa" && code === "") {
      fail("code", useRecovery ? "Type one of your recovery codes first." : "Type the 6 numbers from your authenticator app first.");
      return;
    }
    const problem = passwordRuleError(password, confirm);
    if (problem) {
      fail(problem.field, problem.message);
      return;
    }
    setFieldError(null);
    setError("");
    setBusy(true);
    try {
      const body: Record<string, unknown> = { password };
      if (proof === "password") body.currentPassword = current;
      if (proof === "2fa") body.code = code;
      if (proof === "email_link" && hasPassword) body.forgot = true;
      const res = await api<{ otherSessionsEnded?: number }>("/api/v1/auth/password", {
        method: "POST",
        body: JSON.stringify(body),
      });
      setPassword("");
      setConfirm("");
      setCurrent("");
      setCode("");
      setShow(false);
      const ended = typeof res.otherSessionsEnded === "number" ? res.otherSessionsEnded : 0;
      setSuccess(
        "Your password is saved. " +
          (ended > 0
            ? "Your other phones and computers were signed out. You are still signed in here. "
            : "You are still signed in here. ") +
          "Next time you sign in, you can type your email and this password, or use the email link.",
      );
      setHasPassword(true);
      // The proof for the next change may differ (a password now exists).
      void loadProof();
    } catch (err) {
      const e2 = err instanceof ApiError ? err : null;
      const msg = e2 ? e2.message : "";
      const c = e2?.code || "";
      if (c === "current_password_wrong" || c === "current_password_required") {
        setCurrent("");
        fail("current", c === "current_password_wrong" ? "That is not your current password. Try again, or use the email link if you forgot it." : "Type your current password first.");
      } else if (c === "2fa_invalid" || c === "2fa_required") {
        setCode("");
        fail("code", c === "2fa_invalid" ? "That code is not correct. Check your authenticator app and type the newest code." : "Type the 6 numbers from your authenticator app, or a recovery code.");
      } else if (c === "email_link_required") {
        setError(msg || "Sign out, sign in again with the link we email you, and change your password within 15 minutes.");
        void loadProof();
      } else if (c === "too_many_tries") {
        setError("Too many incorrect tries. Wait 15 minutes and try again.");
      } else if (msg.toLowerCase().includes("at least")) {
        fail("password", `Your password needs at least ${PASSWORD_MIN_LENGTH} characters.`);
      } else {
        setError(msg || "Could not save your password. Check your connection and try again.");
      }
    } finally {
      setBusy(false);
    }
  }

  const describedBy = "pw-rules" + (error ? " pw-error" : "");
  const blocked = proof === "email_link_required";

  return (
    <section className="sa-card" aria-labelledby="pw-heading" id="password">
      <h2 className="sa-card-title" id="pw-heading">
        {hasPassword ? "Change your password" : "Password"}
      </h2>
      <p className="sa-card-sub">
        {proof === "2fa"
          ? "To change your password, first enter a code from your authenticator app. This shows it is really you."
          : proof === "password"
            ? "To change your password, first type your current password. This shows it is really you."
            : proof === "email_link"
              ? hasPassword
                ? "You signed in with the link we emailed you less than 15 minutes ago, so you can set a new password without the old one."
                : "You signed in with the link we emailed you less than 15 minutes ago, so you can set a password now."
              : blocked
                ? "To set a password, we first need to check it is you. Sign out, then sign in again with the link we email you. After that, come back here within 15 minutes."
                : "Loading…"}
      </p>

      {loadError && (
        <p className="sa-notice sa-notice-error" role="alert">
          {loadError}
        </p>
      )}

      {blocked && (
        <p className="sa-hint">
          Until then, you can always sign in with the email link. <Link to="/login">Go to sign in</Link>
        </p>
      )}

      {proof && !blocked && (
        <form onSubmit={submit} noValidate method="post">
          {/* Helps password managers save the new password against the right account. */}
          <input type="text" name="username" autoComplete="username" value={email} readOnly hidden />

          {proof === "password" && (
            <div className="sa-field">
              <label className="sa-label" htmlFor="pw-current">
                Current password
              </label>
              <input
                ref={currentRef}
                id="pw-current" data-sg-control="pw.current" data-sg-sensitive="true"
                name="current-password"
                className="sa-input"
                type={show ? "text" : "password"}
                autoComplete="current-password"
                enterKeyHint="next"
                value={current}
                aria-invalid={fieldError === "current" ? true : undefined}
                aria-describedby={fieldError === "current" ? "pw-error" : undefined}
                onChange={(e) => {
                  setCurrent(e.target.value);
                  clearMessages();
                }}
              />
              <Hint as="span" fixed="components-passwordsection-166eab9" className="sa-hint sa-hint-below">
                Forgot it? Sign out, sign in with the link we email you, and come back here within 15 minutes to set a new one.
              </Hint>
            </div>
          )}

          {proof === "2fa" && (
            <div className="sa-field">
              <label className="sa-label" htmlFor="pw-code">
                {useRecovery ? "Recovery code" : "Authenticator code"}
              </label>
              <input
                ref={codeRef}
                id="pw-code" data-sg-control="pw.code" data-sg-sensitive="true"
                name="code"
                className="sa-input sa-input-code"
                autoComplete="one-time-code"
                inputMode={useRecovery ? "text" : "numeric"}
                enterKeyHint="next"
                value={code}
                aria-invalid={fieldError === "code" ? true : undefined}
                aria-describedby={fieldError === "code" ? "pw-error" : "pw-code-hint"}
                onChange={(e) => {
                  setCode(cleanCode(e.target.value));
                  clearMessages();
                }}
              />
              <span className="sa-hint sa-hint-below" id="pw-code-hint">
                {useRecovery ? "One of the 8-character recovery codes you saved when you turned on 2FA." : "The 6 numbers from your authenticator app."}{" "}
                <button
                  type="button"
                  className="sa-link-button"
                  style={{ background: "none", border: 0, padding: 0, color: "#34d399", textDecoration: "underline", cursor: "pointer", font: "inherit" }}
                  onClick={() => {
                    setUseRecovery((v) => !v);
                    setCode("");
                    focusSoon(() => codeRef.current);
                  }}
                >
                  {useRecovery ? "Use 6-digit app code instead" : "Lost your phone? Use a recovery code"}
                </button>
              </span>
            </div>
          )}

          <p className="sa-hint" id="pw-rules" style={{ marginBottom: 12 }}>
            Your new password must be at least {PASSWORD_MIN_LENGTH} characters long. A few words joined
            together make a password that is easy for you to remember and hard for others to guess.
          </p>

          <div className="sa-field">
            <label className="sa-label" htmlFor="pw-new">
              New password
            </label>
            <input
              ref={pwRef}
              id="pw-new" data-sg-control="pw.new" data-sg-sensitive="true"
              name="new-password"
              className="sa-input"
              type={show ? "text" : "password"}
              autoComplete="new-password"
              enterKeyHint="next"
              value={password}
              aria-invalid={fieldError === "password" ? true : undefined}
              aria-describedby={describedBy}
              onChange={(e) => {
                setPassword(e.target.value);
                clearMessages();
              }}
            />
          </div>

          <div className="sa-field">
            <label className="sa-label" htmlFor="pw-confirm">
              Type the new password again
            </label>
            <input
              ref={confirmRef}
              id="pw-confirm" data-sg-control="pw.confirm" data-sg-sensitive="true"
              name="confirm-password"
              className="sa-input"
              type={show ? "text" : "password"}
              autoComplete="new-password"
              enterKeyHint="done"
              value={confirm}
              aria-invalid={fieldError === "confirm" ? true : undefined}
              aria-describedby={error && fieldError === "confirm" ? "pw-error" : undefined}
              onChange={(e) => {
                setConfirm(e.target.value);
                clearMessages();
              }}
            />
          </div>

          <label className="sa-checkbox-row" style={{ padding: "10px 14px" }}>
            <input type="checkbox" checked={show} onChange={(e) => setShow(e.target.checked)} aria-controls="pw-new pw-confirm" />
            <span className="sa-checkbox-text">Show passwords</span>
          </label>

          {error && (
            <p id="pw-error" className="sa-notice sa-notice-error" role="alert">
              {error}
            </p>
          )}

          {success && (
            <Hint as="p" className="sa-notice sa-notice-ok">
              {success}
            </Hint>
          )}

          <button className="sa-btn sa-btn-primary" type="submit" data-sg-control="pw.submit" data-sg-serious="true" disabled={busy} aria-busy={busy}>
            {busy ? "Saving password…" : "Save password"}
          </button>
        </form>
      )}

      {blocked && error && (
        <p id="pw-error" className="sa-notice sa-notice-error" role="alert">
          {error}
        </p>
      )}
      {success && blocked && (
        <Hint as="p" className="sa-notice sa-notice-ok">
          {success}
        </Hint>
      )}
    </section>
  );
}
