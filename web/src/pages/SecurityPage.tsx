import { FormEvent, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api } from "../api";
import {
  ConfirmDialog,
  GuideBanner,
  LocalQRCode,
  StatusBadge,
  TwoFAHelpLink,
} from "../components/AppUI";
import { PasswordSection } from "../components/PasswordSection";
import { DisableAccountPanel } from "../components/DisableAccountPanel";
import { cleanOTP, focusSoon } from "../formFocus";
import { User } from "../types";
import Hint, { useHintState } from "../components/Hint";

function safeNextPath(raw: string | null): string | null {
  if (!raw) return null;
  if (raw.startsWith("//") || raw.includes("\\")) return null;
  if (raw === "/app" || raw.startsWith("/app/") || raw.startsWith("/app?")) return raw;
  if (raw.startsWith("/invite/")) return raw;
  return null;
}

export function SecurityPage({
  user,
  onUserUpdated,
}: {
  user: User;
  onUserUpdated: () => Promise<void> | void;
}) {
  const nav = useNavigate();
  const [searchParams] = useSearchParams();
  const nextPath = safeNextPath(searchParams.get("next"));

  const [secret, setSecret] = useState("");
  const [otpauth, setOtpauth] = useState("");
  const [starting, setStarting] = useState(false);

  const [code, setCode] = useState("");
  const [confirming, setConfirming] = useState(false);
  const [recovery, setRecovery] = useState<string[]>([]);
  const [savedChecked, setSavedChecked] = useState(false);
  const [copiedSecret, setCopiedSecret] = useState(false);
  const [copiedRecovery, setCopiedRecovery] = useState(false);
  const [error, setError] = useState("");

  // Disable 2FA flow (when already enabled)
  const [showDisable, setShowDisable] = useState(false);
  const [disableCode, setDisableCode] = useState("");
  const [confirmDisableOpen, setConfirmDisableOpen] = useState(false);
  const [disabling, setDisabling] = useState(false);
  const [disableMsg, setDisableMsg] = useHintState("");
  const [disableUseRecovery, setDisableUseRecovery] = useState(false);
  const [disableRecovery, setDisableRecovery] = useState("");
  const disableRecoveryRef = useRef<HTMLInputElement>(null);

  const codeRef = useRef<HTMLInputElement>(null);
  const disableCodeRef = useRef<HTMLInputElement>(null);

  const step = recovery.length > 0 ? 4 : secret ? 2 : 1;

  useEffect(() => {
    if (secret && recovery.length === 0) {
      focusSoon(() => codeRef.current);
    }
  }, [secret, recovery.length]);

  async function startSetup() {
    if (starting) return;
    setError("");
    setStarting(true);
    try {
      const r = await api<{ secret: string; otpauth?: string }>("/api/v1/auth/2fa/setup", {
        method: "POST",
        body: "{}",
      });
      setSecret(r.secret);
      const fallbackUrl = `otpauth://totp/Signing.co.za:${encodeURIComponent(user.email)}?secret=${encodeURIComponent(r.secret)}&issuer=Signing.co.za`;
      setOtpauth(r.otpauth || fallbackUrl);
      focusSoon(() => codeRef.current);
    } catch (err) {
      setError((err as Error).message || "Could not start 2FA setup. Please try again.");
    } finally {
      setStarting(false);
    }
  }

  async function confirmSetup(e: FormEvent) {
    e.preventDefault();
    if (confirming) return;
    const cleaned = cleanOTP(code);
    if (cleaned.length < 6) {
      setError("Enter all 6 digits shown in your authenticator app.");
      focusSoon(() => codeRef.current, true);
      return;
    }
    setError("");
    setConfirming(true);
    try {
      const r = await api<{ recoveryCodes: string[] }>("/api/v1/auth/2fa/confirm", {
        method: "POST",
        body: JSON.stringify({ code: cleaned }),
      });
      setRecovery(r.recoveryCodes || []);
      setCode("");
    } catch (err) {
      setError(
        ((err as Error).message || "That code did not match.") +
          " Wait for the next 6-digit code in your app and try again.",
      );
      focusSoon(() => codeRef.current, true);
    } finally {
      setConfirming(false);
    }
  }

  async function finishRecovery() {
    await onUserUpdated();
    setRecovery([]);
    setSecret("");
    setOtpauth("");
    if (nextPath) {
      nav(nextPath);
    }
  }

  async function copyText(text: string, onCopied: (v: boolean) => void) {
    try {
      await navigator.clipboard.writeText(text);
      onCopied(true);
      window.setTimeout(() => onCopied(false), 2500);
    } catch {
      setError("Could not copy automatically. Select the text and copy it manually.");
    }
  }

  function downloadRecoveryCodes() {
    const content = [
      "Signing.co.za 2FA Recovery Codes",
      `Account: ${user.email}`,
      "Each code works once if you lose access to your authenticator app.",
      "Keep this file somewhere safe and private.",
      "",
      ...recovery,
      "",
    ].join("\n");
    const blob = new Blob([content], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "signing-co-za-recovery-codes.txt";
    a.click();
    URL.revokeObjectURL(url);
  }

  function cleanRecovery(raw: string) {
    return raw.replace(/[^0-9a-zA-Z\s]/g, "");
  }

  async function runDisable2FA() {
    if (disabling) return;
    const submitted = disableUseRecovery
      ? disableRecovery.replace(/[^0-9a-zA-Z]/g, "").toLowerCase()
      : cleanOTP(disableCode);
    if (disableUseRecovery ? submitted.length === 0 : submitted.length < 6) {
      setConfirmDisableOpen(false);
      setError(
        disableUseRecovery
          ? "Enter one of your unused recovery codes to turn off 2FA."
          : "Enter the current 6-digit code from your authenticator app to turn off 2FA.",
      );
      focusSoon(() => (disableUseRecovery ? disableRecoveryRef.current : disableCodeRef.current), true);
      return;
    }
    setDisabling(true);
    setError("");
    try {
      await api("/api/v1/auth/2fa/disable", {
        method: "POST",
        body: JSON.stringify({ code: submitted }),
      });
      setConfirmDisableOpen(false);
      setShowDisable(false);
      setDisableCode("");
      setDisableRecovery("");
      setDisableUseRecovery(false);
      setDisableMsg(
        "2FA is now off. Your old recovery codes no longer work. Next, set up 2FA again on your new phone using the steps below.",
      );
      await onUserUpdated();
      window.scrollTo({ top: 0, behavior: "smooth" });
    } catch (err) {
      setConfirmDisableOpen(false);
      setError(
        disableUseRecovery
          ? "That recovery code did not work. Each code works only once, so use a code you have not used before, and check the letters and numbers."
          : (err as Error).message || "Could not turn off 2FA. Check the 6-digit code.",
      );
      focusSoon(() => (disableUseRecovery ? disableRecoveryRef.current : disableCodeRef.current), true);
    } finally {
      setDisabling(false);
    }
  }

  // Case 1: Recovery codes just generated (Step 4)
  if (recovery.length > 0) {
    return (
      <>
        <GuideBanner
          title="Save your recovery codes"
          description="Two-factor authentication is now on. Store these one-time backup codes in case you lose or replace your phone."
          role="concierge-celebrating"
          badge={<StatusBadge tone="enabled">2FA enabled</StatusBadge>}
        />

        <ol className="sa-steps" aria-label="2FA setup progress">
          <li className="sa-step-pill is-done">✓ 1. Get an app</li>
          <li className="sa-step-pill is-done">✓ 2. Scan QR code</li>
          <li className="sa-step-pill is-done">✓ 3. Type 6 numbers</li>
          <li className="sa-step-pill is-active">4. Save recovery codes</li>
        </ol>

        <section className="sa-card">
          <h2 className="sa-card-title">Your one-time recovery codes</h2>
          <p className="sa-card-sub">
            We only show these codes once. Copy or download them now and keep them somewhere safe,
            such as a password manager or printed in a locked drawer.
          </p>

          <div className="sa-recovery-grid" aria-label="Recovery codes">
            {recovery.map((c) => (
              <div className="sa-recovery-code" key={c}>
                {c}
              </div>
            ))}
          </div>

          <div className="sa-row" style={{ marginBottom: 18 }}>
            <button
              className="sa-btn sa-btn-secondary"
              type="button"
              onClick={() => copyText(recovery.join("\n"), setCopiedRecovery)}
            >
              {copiedRecovery ? "Copied all codes" : "Copy all codes"}
            </button>
            <button
              className="sa-btn sa-btn-secondary"
              type="button"
              onClick={downloadRecoveryCodes}
            >
              Download as .txt
            </button>
          </div>

          <label className="sa-checkbox-row">
            <input
              type="checkbox"
              checked={savedChecked}
              onChange={(e) => setSavedChecked(e.target.checked)}
            />
            <span className="sa-checkbox-text">
              I have saved these recovery codes in a safe place.
              <span className="sa-checkbox-sub">
                You will not be able to view this list again after leaving this step.
              </span>
            </span>
          </label>

          <button
            className="sa-btn sa-btn-primary"
            type="button"
            disabled={!savedChecked}
            onClick={finishRecovery}
          >
            {nextPath === "/app/businesses/new" ? "Continue to Create Business" : "Finish setup"}
          </button>
        </section>
      </>
    );
  }

  // Case 2: 2FA is already enabled on the account
  if (user.totpEnabled) {
    return (
      <>
        <GuideBanner
          title="Account security"
          description="Two-factor authentication (2FA) adds a 6-digit code from your phone when you sign in or make sensitive changes, so a password alone cannot open your account."
          role="guardian"
          badge={<StatusBadge tone="enabled">2FA is on</StatusBadge>}
          actions={
            nextPath ? (
              <Link className="sa-btn sa-btn-primary" to={nextPath}>
                {nextPath === "/app/businesses/new" ? "Continue to Create Business" : "Continue"}
              </Link>
            ) : (
              <Link className="sa-btn sa-btn-primary" to="/app/businesses/new">
                Create a business
              </Link>
            )
          }
        />

        {error && (
          <div className="sa-notice sa-notice-error" role="alert">
            <span>{error}</span>
          </div>
        )}

        <section className="sa-card">
          <div className="sa-between" style={{ marginBottom: 10 }}>
            <h2 className="sa-card-title" style={{ marginBottom: 0 }}>
              Two-factor authentication is active
            </h2>
            <StatusBadge tone="signed">Protected</StatusBadge>
          </div>
          <p className="sa-card-sub">
            Your account is protected with an authenticator app. You can create businesses and hold
            Admin, Manager, Filer, or Specimen access.
          </p>
          <div className="sa-row">
            <Link className="sa-btn sa-btn-secondary" to="/app/sessions">
              Review active sessions
            </Link>
            <TwoFAHelpLink />
          </div>
        </section>

        <section className="sa-card">
          <h2 className="sa-card-title">Turn off 2FA</h2>
          <p className="sa-card-sub">
            Only turn off 2FA if you are moving to a new phone. If you lost your old phone, you can
            use one of your saved recovery codes instead of the 6-digit app code. After 2FA is off,
            you can set it up again on your new phone right here. Until then, you cannot create new
            businesses.
          </p>

          {!showDisable ? (
            <button
              className="sa-btn sa-btn-ghost sa-btn-sm"
              type="button"
              data-sg-control="sec.2fa_disable_open" data-sg-serious="true" onClick={() => {
                setShowDisable(true);
                focusSoon(() => disableCodeRef.current);
              }}
            >
              Turn off 2FA…
            </button>
          ) : (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                setError("");
                setConfirmDisableOpen(true);
              }}
              noValidate
            >
              {!disableUseRecovery ? (
                <div className="sa-field">
                  <label className="sa-label" htmlFor="disable-2fa-code">
                    Current 6-digit code from your authenticator app
                  </label>
                  <span className="sa-hint">
                    Open your authenticator app and enter the 6 numbers for Signing.co.za.
                  </span>
                  <input
                    ref={disableCodeRef}
                    id="disable-2fa-code" data-sg-control="sec.2fa_disable_code" data-sg-sensitive="true"
                    className="sa-input sa-input-code"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    placeholder="000000"
                    value={disableCode}
                    onChange={(e) => setDisableCode(cleanOTP(e.target.value))}
                    required
                  />
                </div>
              ) : (
                <div className="sa-field">
                  <label className="sa-label" htmlFor="disable-2fa-recovery">
                    Unused recovery code
                  </label>
                  <span className="sa-hint">
                    Each recovery code works only once. If you used a recovery code to sign in,
                    that one is already used, so enter a different code from your saved list.
                    Spaces are ignored.
                  </span>
                  <input
                    ref={disableRecoveryRef}
                    id="disable-2fa-recovery"
                    className="sa-input sa-input-code"
                    type="text"
                    autoComplete="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    placeholder="a1b2c3d4"
                    value={disableRecovery}
                    onChange={(e) => setDisableRecovery(cleanRecovery(e.target.value))}
                    required
                  />
                </div>
              )}

              {error && (
                <p className="sa-notice sa-notice-error" role="alert">
                  {error}
                </p>
              )}

              <div className="sa-row">
                <button className="sa-btn sa-btn-danger" type="submit" data-sg-control="sec.2fa_disable_submit" data-sg-serious="true" disabled={disabling}>
                  Turn off 2FA
                </button>
                <button
                  className="sa-btn sa-btn-secondary"
                  type="button"
                  onClick={() => {
                    setError("");
                    setDisableUseRecovery((v) => !v);
                    focusSoon(() =>
                      disableUseRecovery ? disableCodeRef.current : disableRecoveryRef.current,
                    );
                  }}
                >
                  {disableUseRecovery
                    ? "Use 6-digit app code instead"
                    : "Lost your phone? Use a recovery code"}
                </button>
                <button
                  className="sa-btn sa-btn-ghost"
                  type="button"
                  onClick={() => {
                    setShowDisable(false);
                    setDisableCode("");
                    setDisableRecovery("");
                    setDisableUseRecovery(false);
                    setError("");
                  }}
                >
                  Cancel
                </button>
              </div>
            </form>
          )}
        </section>

        <PasswordSection email={user.email} />

        <DisableAccountPanel onDisabled={() => nav("/login?disabled=1")} />

        <ConfirmDialog
          open={confirmDisableOpen}
          title="Turn off two-factor authentication?"
          description="Your account will be less protected, and you will not be able to create businesses until 2FA is turned back on. Your current recovery codes will stop working, and you will get new ones when you set up 2FA again."
          confirmLabel="Yes, turn off 2FA"
          busy={disabling}
          onConfirm={runDisable2FA}
          onCancel={() => setConfirmDisableOpen(false)}
        />
      </>
    );
  }

  // Case 3: Guided 2FA setup (not yet enabled)
  return (
    <>
      <GuideBanner
        title="Protect your account with 2FA"
        description="Two-factor authentication (2FA) adds a 6-digit code from your phone when you sign in, so a stolen password alone cannot open your account. You need it before creating a business."
        role="guardian-verifying"
        badge={<StatusBadge tone="pending">Setup takes under 2 minutes</StatusBadge>}
        actions={
          <>
            {!secret && (
              <button
                className="sa-btn sa-btn-primary"
                type="button"
                disabled={starting}
                aria-busy={starting}
                data-sg-control="sec.2fa_start" data-sg-serious="true" onClick={startSetup}
              >
                {starting ? "Preparing your QR code…" : "Start 2FA setup"}
              </button>
            )}
            <TwoFAHelpLink />
          </>
        }
      />

      {disableMsg && (
        <Hint as="div" className="sa-notice sa-notice-info">
          <span>{disableMsg}</span>
        </Hint>
      )}

      {error && (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{error}</span>
        </div>
      )}

      <ol className="sa-steps" aria-label="2FA setup progress">
        <li className={`sa-step-pill ${step > 1 ? "is-done" : "is-active"}`}>
          {step > 1 ? "✓ " : ""}1. Get an app
        </li>
        <li className={`sa-step-pill ${step === 2 ? "is-active" : ""}`}>2. Scan QR code</li>
        <li className={`sa-step-pill ${step === 2 ? "is-active" : ""}`}>3. Type 6 numbers</li>
        <li className="sa-step-pill">4. Save recovery codes</li>
      </ol>

      {!secret ? (
        <div className="sg-m3-supporting-pane">
          <section className="sa-card">
            <h2 className="sa-card-title">Step 1: Get a free authenticator app</h2>
            <p className="sa-card-sub">
              Install any free authenticator app on your phone. If you already have one, you can
              start right away.
            </p>
            <div className="sa-grid-2" style={{ marginBottom: 20 }}>
              <div className="sa-card sa-card-elevated" style={{ marginBottom: 0, padding: 16 }}>
                <div className="sa-app-head">
                  <img
                    className="sa-app-icon"
                    src="/toolkit/brand/apps/google-authenticator-76.png"
                    srcSet="/toolkit/brand/apps/google-authenticator-38.png 38w, /toolkit/brand/apps/google-authenticator-76.png 76w, /toolkit/brand/apps/google-authenticator-114.png 114w"
                    sizes="38px"
                    alt=""
                    width={38}
                    height={38}
                    decoding="async"
                  />
                  <h3 className="sa-card-title" style={{ fontSize: 15.5, marginBottom: 0 }}>
                    Google Authenticator
                  </h3>
                </div>
                <Hint as="p" fixed="pages-securitypage-9b4ae63" className="sa-hint" style={{ marginBottom: 12 }}>
                  Free app from Google for 6-digit sign-in codes.
                </Hint>
                <div className="sa-row">
                  <a
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    href="https://apps.apple.com/za/app/google-authenticator/id388497605"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    iPhone <span aria-hidden="true">↗</span>
                    <span className="sr-only"> Google Authenticator on Apple App Store (opens in a new tab)</span>
                  </a>
                  <a
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    href="https://play.google.com/store/apps/details?id=com.google.android.apps.authenticator2&hl=en_ZA"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    Android <span aria-hidden="true">↗</span>
                    <span className="sr-only"> Google Authenticator on Google Play (opens in a new tab)</span>
                  </a>
                </div>
              </div>

              <div className="sa-card sa-card-elevated" style={{ marginBottom: 0, padding: 16 }}>
                <div className="sa-app-head">
                  <img
                    className="sa-app-icon"
                    src="/toolkit/brand/apps/microsoft-authenticator-76.png"
                    srcSet="/toolkit/brand/apps/microsoft-authenticator-38.png 38w, /toolkit/brand/apps/microsoft-authenticator-76.png 76w, /toolkit/brand/apps/microsoft-authenticator-114.png 114w"
                    sizes="38px"
                    alt=""
                    width={38}
                    height={38}
                    decoding="async"
                  />
                  <h3 className="sa-card-title" style={{ fontSize: 15.5, marginBottom: 0 }}>
                    Microsoft Authenticator
                  </h3>
                </div>
                <Hint as="p" fixed="pages-securitypage-9a2e2a4" className="sa-hint" style={{ marginBottom: 12 }}>
                  Free app from Microsoft for 6-digit sign-in codes.
                </Hint>
                <div className="sa-row">
                  <a
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    href="https://apps.apple.com/za/app/microsoft-authenticator/id983156458"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    iPhone <span aria-hidden="true">↗</span>
                    <span className="sr-only"> Microsoft Authenticator on Apple App Store (opens in a new tab)</span>
                  </a>
                  <a
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    href="https://play.google.com/store/apps/details?id=com.azure.authenticator&hl=en_ZA"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    Android <span aria-hidden="true">↗</span>
                    <span className="sr-only"> Microsoft Authenticator on Google Play (opens in a new tab)</span>
                  </a>
                </div>
              </div>
            </div>
            <div className="sa-row">
              <button
                className="sa-btn sa-btn-primary"
                type="button"
                disabled={starting}
                aria-busy={starting}
                onClick={startSetup}
              >
                {starting ? "Preparing your QR code…" : "I have an app, show my QR code"}
              </button>
              <TwoFAHelpLink />
            </div>
          </section>

          <aside className="sa-card">
            <h2 className="sa-card-title">How it works</h2>
            <ol style={{ margin: 0, paddingLeft: 20, lineHeight: 1.7, color: "var(--signing-text-secondary)" }}>
              <li>Open your authenticator app and tap + to add an account.</li>
              <li>Point your phone camera at the QR code we show next.</li>
              <li>Type the 6 numbers your app shows to confirm it works.</li>
              <li>Save your backup recovery codes in case you change phones.</li>
            </ol>
          </aside>
        </div>
      ) : (
        <div className="sa-grid-2">
          <section className="sa-card">
            <h2 className="sa-card-title">Step 2: Scan this QR code</h2>
            <p className="sa-card-sub">
              Open your authenticator app, tap <strong>+</strong> (or <strong>Add account</strong>
              ), choose <strong>Scan a QR code</strong>, and point your camera here. This QR code is
              generated right in your browser.
            </p>

            <div style={{ display: "flex", justifyContent: "center", margin: "18px 0" }}>
              <LocalQRCode
                value={otpauth}
                label="QR code to scan with your authenticator app"
              />
            </div>

            <details style={{ marginTop: 14 }}>
              <summary style={{ cursor: "pointer", fontWeight: 700, color: "var(--signing-text-primary)", fontSize: 14 }}>
                Can&apos;t scan the QR code? Enter the key manually
              </summary>
              <p className="sa-hint sa-hint-below">
                Choose &ldquo;Enter a setup key&rdquo; in your app and paste or type this key:
              </p>
              <div className="sa-secret-box">
                <code className="sa-mono">{secret}</code>
                <button
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  type="button"
                  onClick={() => copyText(secret, setCopiedSecret)}
                >
                  {copiedSecret ? "Copied" : "Copy key"}
                </button>
              </div>
            </details>
          </section>

          <section className="sa-card">
            <h2 className="sa-card-title">Step 3: Type the 6 numbers</h2>
            <p className="sa-card-sub">
              After scanning, your app will show a 6-digit code for <strong>Signing.co.za</strong>.
              Type it below to turn 2FA on.
            </p>

            <form onSubmit={confirmSetup} noValidate>
              <div className="sa-field">
                <label className="sa-label" htmlFor="confirm-2fa">
                  6-digit authenticator code
                </label>
                <Hint as="span" fixed="pages-securitypage-77e2c4e" className="sa-hint">
                  Numbers only. Spaces are ignored if you paste the code.
                </Hint>
                <input
                  ref={codeRef}
                  id="confirm-2fa" data-sg-control="sec.2fa_code" data-sg-sensitive="true"
                  className="sa-input sa-input-code"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  enterKeyHint="done"
                  placeholder="123456"
                  maxLength={10}
                  value={code}
                  aria-invalid={error ? true : undefined}
                  aria-describedby={error ? "confirm-2fa-error" : undefined}
                  onChange={(e) => setCode(cleanOTP(e.target.value))}
                  required
                />
              </div>

              {error && (
                <p id="confirm-2fa-error" className="sa-notice sa-notice-error" role="alert">
                  {error}
                </p>
              )}

              <div className="sa-row">
                <button
                  className="sa-btn sa-btn-primary"
                  type="submit" data-sg-control="sec.2fa_confirm" data-sg-serious="true"
                  disabled={confirming}
                  aria-busy={confirming}
                >
                  {confirming ? "Checking code…" : "Verify and enable 2FA"}
                </button>
                <button
                  className="sa-btn sa-btn-ghost"
                  type="button"
                  disabled={confirming}
                  onClick={() => {
                    setSecret("");
                    setOtpauth("");
                    setCode("");
                    setError("");
                  }}
                >
                  Back
                </button>
              </div>
            </form>

            <div style={{ marginTop: 18 }}>
              <TwoFAHelpLink />
            </div>
          </section>
        </div>
      )}
      {!secret && <PasswordSection email={user.email} />}
      {!secret && <DisableAccountPanel onDisabled={() => nav("/login?disabled=1")} />}
    </>
  );
}
