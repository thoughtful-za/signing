import { FormEvent, useRef, useState } from "react";
import { api, ApiError } from "../api";
import { focusSoon } from "../formFocus";

// Matches backend validate.Password: counted in characters, not bytes.
export const PASSWORD_MIN_LENGTH = 10;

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

export function PasswordSection({ email }: { email: string }) {
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [show, setShow] = useState(false);
  const [busy, setBusy] = useState(false);
  const [fieldError, setFieldError] = useState<"password" | "confirm" | null>(null);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const pwRef = useRef<HTMLInputElement>(null);
  const confirmRef = useRef<HTMLInputElement>(null);

  function clearMessages() {
    if (error) setError("");
    if (fieldError) setFieldError(null);
    if (success) setSuccess("");
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    setSuccess("");
    const problem = passwordRuleError(password, confirm);
    if (problem) {
      setFieldError(problem.field);
      setError(problem.message);
      focusSoon(() => (problem.field === "password" ? pwRef.current : confirmRef.current), true);
      return;
    }
    setFieldError(null);
    setError("");
    setBusy(true);
    try {
      await api("/api/v1/auth/password", { method: "POST", body: JSON.stringify({ password }) });
      setPassword("");
      setConfirm("");
      setShow(false);
      setSuccess(
        "Your password is saved. Next time you sign in, you can type your email and this password, or use the email link.",
      );
    } catch (err) {
      const msg = err instanceof ApiError ? err.message : "";
      if (msg.toLowerCase().includes("at least")) {
        setError(`Your password needs at least ${PASSWORD_MIN_LENGTH} characters.`);
      } else if (msg.toLowerCase().includes("required")) {
        setError("Type a new password first.");
      } else {
        setError(msg || "Could not save your password. Check your connection and try again.");
      }
      setFieldError("password");
      focusSoon(() => pwRef.current, true);
    } finally {
      setBusy(false);
    }
  }

  const describedBy = "pw-rules" + (error ? " pw-error" : "");

  return (
    <section className="sa-card" aria-labelledby="pw-heading" id="password">
      <h2 className="sa-card-title" id="pw-heading">
        Password
      </h2>
      <p className="sa-card-sub">
        If you have not set a password, or your password does not work, set one here. Until you do,
        you can always sign in with the email link.
      </p>

      <form onSubmit={submit} noValidate method="post">
        {/* Helps password managers save the new password against the right account. */}
        <input type="text" name="username" autoComplete="username" value={email} readOnly hidden />

        <p className="sa-hint" id="pw-rules" style={{ marginBottom: 12 }}>
          Your password must be at least {PASSWORD_MIN_LENGTH} characters long. A few words joined
          together make a password that is easy for you to remember and hard for others to guess.
        </p>

        <div className="sa-field">
          <label className="sa-label" htmlFor="pw-new">
            New password
          </label>
          <input
            ref={pwRef}
            id="pw-new"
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
            id="pw-confirm"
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
          <input
            type="checkbox"
            checked={show}
            onChange={(e) => setShow(e.target.checked)}
            aria-controls="pw-new pw-confirm"
          />
          <span className="sa-checkbox-text">Show passwords</span>
        </label>

        {error && (
          <p id="pw-error" className="sa-notice sa-notice-error" role="alert">
            {error}
          </p>
        )}

        {success && (
          <p className="sa-notice sa-notice-ok" role="status">
            {success}
          </p>
        )}

        <button className="sa-btn sa-btn-primary" type="submit" disabled={busy} aria-busy={busy}>
          {busy ? "Saving password…" : "Save password"}
        </button>
      </form>
    </section>
  );
}
