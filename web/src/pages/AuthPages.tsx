import { FormEvent, useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api } from "../api";
import { normalizePhone, validateFullName, validateOTP } from "../validate";
import { BrandHeader } from "../components/BrandHeader";
import { BrandFooter } from "../components/BrandFooter";
import "./AuthPages.css";

type VerifyRowProps = {
  initialEmail: string;
  initialCountry: string;
  initialLocal: string;
  initialPhoneE164: string;
  initialEmailVerified?: boolean;
  initialPhoneVerified?: boolean;
  initialEmailSent?: boolean;
  initialWhatsappSent?: boolean;
  initialEmailError?: string;
  initialWhatsappError?: string;
  signupContext?: {
    fullName: string;
    password: string;
  };
  onAllVerified: () => void;
};

function parsePhoneForEdit(e164: string): { country: string; local: string } {
  if (!e164) return { country: "+27", local: "" };
  const known = ["+264", "+267", "+27", "+44"];
  for (const cc of known) {
    if (e164.startsWith(cc)) {
      return { country: cc, local: e164.slice(cc.length) };
    }
  }
  return { country: "+27", local: e164.replace(/^\+/, "") };
}

function InlineVerificationRows(props: VerifyRowProps) {
  // Email channel state
  const [email, setEmail] = useState(props.initialEmail);
  const [editingEmail, setEditingEmail] = useState(false);
  const [draftEmail, setDraftEmail] = useState(props.initialEmail);
  const [emailCode, setEmailCode] = useState("");
  const [emailVerified, setEmailVerified] = useState(Boolean(props.initialEmailVerified));
  const [emailBusy, setEmailBusy] = useState(false);
  const [emailCooldown, setEmailCooldown] = useState(0);
  const [emailErr, setEmailErr] = useState(props.initialEmailError || "");
  const [emailInfo, setEmailInfo] = useState(
    props.initialEmailError
      ? ""
      : props.initialEmailVerified
        ? "Email verified."
        : props.initialEmailSent === false
          ? "Could not send email code yet — click Resend to try again."
          : "6-digit code sent from noreply@signing.co.za."
  );

  // WhatsApp channel state
  const parsed = parsePhoneForEdit(props.initialPhoneE164);
  const [country, setCountry] = useState(props.initialCountry || parsed.country);
  const [local, setLocal] = useState(props.initialLocal || parsed.local);
  const [phoneDisplay, setPhoneDisplay] = useState(
    props.initialPhoneE164 || normalizePhone(props.initialCountry || "+27", props.initialLocal || "")
  );
  const [editingPhone, setEditingPhone] = useState(false);
  const [waCode, setWaCode] = useState("");
  const [waVerified, setWaVerified] = useState(Boolean(props.initialPhoneVerified));
  const [waBusy, setWaBusy] = useState(false);
  const [waCooldown, setWaCooldown] = useState(0);
  const [waErr, setWaErr] = useState(props.initialWhatsappError || "");
  const [waInfo, setWaInfo] = useState(
    props.initialWhatsappError
      ? ""
      : props.initialPhoneVerified
        ? "WhatsApp verified."
        : props.initialWhatsappSent === false
          ? "WhatsApp code was not delivered yet — check your number or click Resend."
          : "6-digit code sent via WhatsApp."
  );

  const editPhonePreview = useMemo(() => normalizePhone(country, local), [country, local]);

  useEffect(() => {
    if (emailCooldown <= 0) return;
    const id = window.setTimeout(() => setEmailCooldown((c) => Math.max(0, c - 1)), 1000);
    return () => window.clearTimeout(id);
  }, [emailCooldown]);

  useEffect(() => {
    if (waCooldown <= 0) return;
    const id = window.setTimeout(() => setWaCooldown((c) => Math.max(0, c - 1)), 1000);
    return () => window.clearTimeout(id);
  }, [waCooldown]);

  async function verifyEmail() {
    setEmailErr("");
    const cleaned = emailCode.trim();
    const otpErr = validateOTP(cleaned);
    if (otpErr) {
      setEmailErr("Email code: " + otpErr);
      return;
    }
    setEmailBusy(true);
    try {
      await api("/api/v1/auth/otp/email/verify", {
        method: "POST",
        body: JSON.stringify({ code: cleaned }),
      });
      setEmailVerified(true);
      setEmailInfo("Email verified.");
    } catch (err) {
      const msg = (err as Error).message || "Email code is incorrect.";
      setEmailErr("Email code: " + msg);
    } finally {
      setEmailBusy(false);
    }
  }

  async function resendEmail() {
    setEmailErr("");
    setEmailBusy(true);
    try {
      await api("/api/v1/auth/otp/email", { method: "POST", body: "{}" });
      setEmailInfo("Fresh 6-digit code sent to " + email + ".");
      setEmailCooldown(30);
    } catch (err) {
      setEmailErr((err as Error).message || "Could not resend email code.");
    } finally {
      setEmailBusy(false);
    }
  }

  async function saveEmailEdit() {
    const nextEmail = draftEmail.trim();
    if (!nextEmail || !nextEmail.includes("@")) {
      setEmailErr("Enter a valid email address.");
      return;
    }
    setEmailErr("");
    setEmailBusy(true);
    try {
      if (nextEmail.toLowerCase() !== email.toLowerCase() && props.signupContext) {
        const res = await api<{ emailSent?: boolean; emailError?: string }>("/api/v1/auth/signup", {
          method: "POST",
          body: JSON.stringify({
            fullName: props.signupContext.fullName,
            email: nextEmail,
            countryCode: country,
            localNumber: local,
            password: props.signupContext.password,
          }),
        });
        setEmail(nextEmail);
        setEmailVerified(false);
        setEmailCode("");
        setEditingEmail(false);
        if (res.emailSent === false) {
          setEmailErr(res.emailError || "Could not send code to " + nextEmail + ".");
        } else {
          setEmailInfo("Updated email and sent a fresh 6-digit code to " + nextEmail + ".");
          setEmailCooldown(30);
        }
      } else {
        setEmail(nextEmail);
        setEditingEmail(false);
        await api("/api/v1/auth/otp/email", { method: "POST", body: "{}" });
        setEmailInfo("Fresh 6-digit code sent to " + nextEmail + ".");
        setEmailCooldown(30);
      }
    } catch (err) {
      setEmailErr((err as Error).message || "Could not update email address.");
    } finally {
      setEmailBusy(false);
    }
  }

  async function verifyWhatsApp() {
    setWaErr("");
    const cleaned = waCode.trim();
    const otpErr = validateOTP(cleaned);
    if (otpErr) {
      setWaErr("WhatsApp code: " + otpErr);
      return;
    }
    setWaBusy(true);
    try {
      await api("/api/v1/auth/otp/whatsapp/verify", {
        method: "POST",
        body: JSON.stringify({ code: cleaned }),
      });
      setWaVerified(true);
      setWaInfo("WhatsApp verified.");
    } catch (err) {
      const msg = (err as Error).message || "WhatsApp code is incorrect.";
      setWaErr("WhatsApp code: " + msg);
    } finally {
      setWaBusy(false);
    }
  }

  async function resendWhatsApp() {
    setWaErr("");
    setWaBusy(true);
    try {
      await api("/api/v1/auth/otp/whatsapp", { method: "POST", body: "{}" });
      setWaInfo("Fresh 6-digit WhatsApp code sent to " + phoneDisplay + ".");
      setWaCooldown(30);
    } catch (err) {
      setWaErr((err as Error).message || "Could not send WhatsApp code.");
    } finally {
      setWaBusy(false);
    }
  }

  async function savePhoneEdit() {
    const nextE164 = normalizePhone(country, local);
    if (!local.trim() || nextE164.length < 9) {
      setWaErr("Enter a valid phone number.");
      return;
    }
    setWaErr("");
    setWaBusy(true);
    try {
      await api("/api/v1/auth/otp/whatsapp", {
        method: "POST",
        body: JSON.stringify({ countryCode: country, localNumber: local }),
      });
      setPhoneDisplay(nextE164);
      setWaVerified(false);
      setWaCode("");
      setEditingPhone(false);
      setWaInfo("Updated number and sent a fresh WhatsApp code to " + nextE164 + ".");
      setWaCooldown(30);
    } catch (err) {
      setWaErr((err as Error).message || "Could not send WhatsApp code to " + nextE164 + ".");
    } finally {
      setWaBusy(false);
    }
  }

  const bothDone = emailVerified && waVerified;

  return (
    <div className="sh-verify-stack">
      {/* ROW 1: EMAIL */}
      <div className={"sh-vrow " + (emailVerified ? "is-verified" : emailErr ? "has-error" : "")}>
        <div className="sh-vrow-top">
          <div className="sh-vrow-channel">
            <span className="sh-vrow-title">Email</span>
            <span className="sh-vrow-target">{email || "—"}</span>
            {!editingEmail && props.signupContext && (
              <button
                type="button"
                className="sh-btn sh-btn-ghost sh-btn-sm"
                onClick={() => {
                  setDraftEmail(email);
                  setEditingEmail(true);
                  setEmailErr("");
                }}
              >
                Edit
              </button>
            )}
          </div>
          <span className={"sh-vrow-status " + (emailVerified ? "is-verified" : "")}>
            {emailVerified ? "✓ Verified" : "Awaiting code"}
          </span>
        </div>

        {editingEmail && (
          <div className="sh-edit-box">
            <label className="sh-label" htmlFor="edit-email-input">
              Correct your email address
            </label>
            <input
              id="edit-email-input"
              className="sh-input"
              type="email"
              value={draftEmail}
              onChange={(e) => setDraftEmail(e.target.value)}
            />
            <div className="sh-form-actions">
              <button type="button" className="sh-btn sh-btn-seal sh-btn-sm" disabled={emailBusy} onClick={saveEmailEdit}>
                {emailBusy ? "Saving…" : "Save & send code"}
              </button>
              <button type="button" className="sh-btn sh-btn-outline sh-btn-sm" onClick={() => setEditingEmail(false)}>
                Cancel
              </button>
            </div>
          </div>
        )}

        {!emailVerified && (
          <div className="sh-vrow-inline">
            <input
              id="email-otp"
              aria-label="6-digit Email code"
              className="sh-input sh-otp-input"
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder="000000"
              maxLength={6}
              value={emailCode}
              onChange={(e) => {
                setEmailCode(e.target.value.replace(/\D/g, "").slice(0, 6));
                if (emailErr) setEmailErr("");
              }}
            />
            <button
              type="button"
              className="sh-btn sh-btn-seal sh-btn-sm"
              disabled={emailBusy || emailCode.length < 6}
              onClick={verifyEmail}
            >
              {emailBusy ? "Checking…" : "Verify"}
            </button>
            <button
              type="button"
              className="sh-btn sh-btn-outline sh-btn-sm"
              disabled={emailBusy || emailCooldown > 0}
              onClick={resendEmail}
            >
              {emailCooldown > 0 ? "Resend (" + emailCooldown + "s)" : "Resend"}
            </button>
          </div>
        )}

        {emailErr && (
          <div className="sh-vrow-msg is-err" role="alert">
            {emailErr}
          </div>
        )}
        {!emailErr && emailInfo && (
          <div className={"sh-vrow-msg " + (emailVerified ? "is-ok" : "is-info")}>
            {emailInfo}
          </div>
        )}
      </div>

      {/* ROW 2: WHATSAPP */}
      <div className={"sh-vrow " + (waVerified ? "is-verified" : waErr ? "has-error" : "")}>
        <div className="sh-vrow-top">
          <div className="sh-vrow-channel">
            <span className="sh-vrow-title">WhatsApp</span>
            <span className="sh-vrow-target">{phoneDisplay || "—"}</span>
            {!editingPhone && (
              <button
                type="button"
                className="sh-btn sh-btn-ghost sh-btn-sm"
                onClick={() => {
                  setEditingPhone(true);
                  setWaErr("");
                }}
              >
                Edit
              </button>
            )}
          </div>
          <span className={"sh-vrow-status " + (waVerified ? "is-verified" : "")}>
            {waVerified ? "✓ Verified" : "Awaiting code"}
          </span>
        </div>

        {editingPhone && (
          <div className="sh-edit-box">
            <div className="sh-phone-grid">
              <div className="sh-field">
                <label className="sh-label" htmlFor="edit-wa-cc">Country code</label>
                <select id="edit-wa-cc" className="sh-select" value={country} onChange={(e) => setCountry(e.target.value)}>
                  <option value="+27">+27 South Africa</option>
                  <option value="+264">+264 Namibia</option>
                  <option value="+267">+267 Botswana</option>
                  <option value="+44">+44 United Kingdom</option>
                </select>
              </div>
              <div className="sh-field">
                <label className="sh-label" htmlFor="edit-wa-local">Local number</label>
                <input
                  id="edit-wa-local"
                  className="sh-input"
                  type="tel"
                  autoComplete="tel-national"
                  value={local}
                  onChange={(e) => setLocal(e.target.value)}
                />
              </div>
            </div>
            <span className="sh-preview-pill">Will send WhatsApp to {editPhonePreview || "+27…"}</span>
            <div className="sh-form-actions">
              <button type="button" className="sh-btn sh-btn-seal sh-btn-sm" disabled={waBusy} onClick={savePhoneEdit}>
                {waBusy ? "Sending…" : "Save & send code"}
              </button>
              <button type="button" className="sh-btn sh-btn-outline sh-btn-sm" onClick={() => setEditingPhone(false)}>
                Cancel
              </button>
            </div>
          </div>
        )}

        {!waVerified && (
          <div className="sh-vrow-inline">
            <input
              id="wa-otp"
              aria-label="6-digit WhatsApp code"
              className="sh-input sh-otp-input"
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder="000000"
              maxLength={6}
              value={waCode}
              onChange={(e) => {
                setWaCode(e.target.value.replace(/\D/g, "").slice(0, 6));
                if (waErr) setWaErr("");
              }}
            />
            <button
              type="button"
              className="sh-btn sh-btn-seal sh-btn-sm"
              disabled={waBusy || waCode.length < 6}
              onClick={verifyWhatsApp}
            >
              {waBusy ? "Checking…" : "Verify"}
            </button>
            <button
              type="button"
              className="sh-btn sh-btn-outline sh-btn-sm"
              disabled={waBusy || waCooldown > 0}
              onClick={resendWhatsApp}
            >
              {waCooldown > 0 ? "Resend (" + waCooldown + "s)" : "Resend"}
            </button>
          </div>
        )}

        {waErr && (
          <div className="sh-vrow-msg is-err" role="alert">
            {waErr}
          </div>
        )}
        {!waErr && waInfo && (
          <div className={"sh-vrow-msg " + (waVerified ? "is-ok" : "is-info")}>
            {waInfo}
          </div>
        )}
      </div>

      {bothDone && (
        <div className="sh-alert sh-alert-ok" style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
          <span>Both Email and WhatsApp are verified. Your workspace is ready.</span>
          <button type="button" className="sh-btn sh-btn-seal sh-btn-sm" onClick={props.onAllVerified}>
            Open Workspace →
          </button>
        </div>
      )}
    </div>
  );
}

export function SignupPage() {
  const nav = useNavigate();
  const [step, setStep] = useState<"gate" | "form" | "verify">("gate");
  const [code, setCode] = useState("");
  const [fullName, setFullName] = useState("");
  const [email, setEmail] = useState("");
  const [country, setCountry] = useState("+27");
  const [local, setLocal] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [deliveryState, setDeliveryState] = useState<{
    emailSent?: boolean;
    whatsappSent?: boolean;
    emailError?: string;
    whatsappError?: string;
  }>({});

  const phone = useMemo(() => normalizePhone(country, local), [country, local]);

  async function gate(e: FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      await api("/api/v1/auth/signup/gate", { method: "POST", body: JSON.stringify({ code }) });
      setStep("form");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    const nameErr = validateFullName(fullName);
    if (nameErr) {
      setError(nameErr);
      return;
    }
    setError("");
    setBusy(true);
    try {
      const res = await api<{
        emailSent?: boolean;
        whatsappSent?: boolean;
        emailError?: string;
        whatsappError?: string;
      }>("/api/v1/auth/signup", {
        method: "POST",
        body: JSON.stringify({ fullName, email, countryCode: country, localNumber: local, password }),
      });
      setDeliveryState({
        emailSent: res.emailSent,
        whatsappSent: res.whatsappSent,
        emailError: res.emailError,
        whatsappError: res.whatsappError,
      });
      setStep("verify");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="sh-surface">
      <BrandHeader />
      <main id="content" className="sh-auth-main" tabIndex={-1}>
        <section className="sh-auth-card">
          <p className="sh-auth-kicker">Account onboarding</p>
          <h1 className="sh-auth-title">Create your signing.co.za account</h1>
          <p className="sh-auth-sub">
            Verify your email and WhatsApp number once so every agreement you send carries a clear identity trail.
          </p>

          <div className="sh-steps" aria-label="Signup steps">
            <span className={"sh-step-pill " + (step === "gate" ? "is-active" : "is-done")}>
              {step === "gate" ? "1. Invitation" : "✓ 1. Invitation"}
            </span>
            <span className={"sh-step-pill " + (step === "form" ? "is-active" : step === "verify" ? "is-done" : "")}>
              {step === "verify" ? "✓ 2. Your details" : "2. Your details"}
            </span>
            <span className={"sh-step-pill " + (step === "verify" ? "is-active" : "")}>
              3. Verify email &amp; WhatsApp
            </span>
          </div>

          {step === "gate" && (
            <form className="sh-form" onSubmit={gate}>
              <div className="sh-field">
                <label className="sh-label" htmlFor="invite">Invitation code</label>
                <p className="sh-hint">Enter your early-access invitation code to continue.</p>
                <input
                  id="invite"
                  name="invite"
                  className="sh-input sh-mono"
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  required
                  autoComplete="one-time-code"
                />
              </div>
              {error && <div className="sh-alert sh-alert-error" role="alert">{error}</div>}
              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy}>
                  {busy ? "Checking…" : "Continue"}
                </button>
              </div>
            </form>
          )}

          {step === "form" && (
            <form className="sh-form" onSubmit={submit}>
              <div className="sh-field">
                <label className="sh-label" htmlFor="fullName">Full name</label>
                <input
                  id="fullName"
                  name="name"
                  className="sh-input"
                  autoComplete="name"
                  value={fullName}
                  onChange={(e) => setFullName(e.target.value)}
                  required
                />
              </div>

              <div className="sh-field">
                <label className="sh-label" htmlFor="email">Email address</label>
                <input
                  id="email"
                  name="email"
                  type="email"
                  className="sh-input"
                  autoComplete="username"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                />
              </div>

              <div className="sh-field">
                <span className="sh-label">WhatsApp phone number</span>
                <div className="sh-phone-grid">
                  <div>
                    <label className="sh-hint" htmlFor="cc">Country code</label>
                    <select id="cc" name="countryCode" className="sh-select" value={country} onChange={(e) => setCountry(e.target.value)}>
                      <option value="+27">+27 South Africa</option>
                      <option value="+264">+264 Namibia</option>
                      <option value="+267">+267 Botswana</option>
                      <option value="+44">+44 United Kingdom</option>
                    </select>
                  </div>
                  <div>
                    <label className="sh-hint" htmlFor="local">Local number</label>
                    <input
                      id="local"
                      name="tel"
                      type="tel"
                      className="sh-input"
                      autoComplete="tel-national"
                      placeholder="071 234 5678"
                      value={local}
                      onChange={(e) => setLocal(e.target.value)}
                      required
                    />
                  </div>
                </div>
                <span className="sh-preview-pill">Will send WhatsApp code to {phone || "+27…"}</span>
              </div>

              <div className="sh-field">
                <label className="sh-label" htmlFor="new-password">Password (optional)</label>
                <div className="sh-pw-row">
                  <input
                    id="new-password"
                    name="new-password"
                    className="sh-input"
                    type={showPw ? "text" : "password"}
                    autoComplete="new-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                  <button className="sh-btn sh-btn-outline" type="button" onClick={() => setShowPw((v) => !v)}>
                    {showPw ? "Hide" : "Show"}
                  </button>
                </div>
                <p className="sh-hint">You can sign in with a password or an email magic link.</p>
              </div>

              {error && <div className="sh-alert sh-alert-error" role="alert">{error}</div>}

              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy}>
                  {busy ? "Creating account…" : "Create account & send codes"}
                </button>
              </div>
            </form>
          )}

          {step === "verify" && (
            <InlineVerificationRows
              initialEmail={email}
              initialCountry={country}
              initialLocal={local}
              initialPhoneE164={phone}
              initialEmailSent={deliveryState.emailSent}
              initialWhatsappSent={deliveryState.whatsappSent}
              initialEmailError={deliveryState.emailError}
              initialWhatsappError={deliveryState.whatsappError}
              signupContext={{ fullName, password }}
              onAllVerified={() => nav("/app")}
            />
          )}

          <div className="sh-auth-switch">
            Already have an account? <Link to="/login">Sign in</Link>
          </div>
        </section>

        <aside className="sh-auth-aside">
          <div className="sh-aside-dog-wrap">
            <img
              className="sh-aside-dog"
              src={
                step === "verify"
                  ? "/toolkit/brand/dogs/dog-watchdog-inspecting-512.png"
                  : "/toolkit/brand/dogs/dog-concierge-512.png"
              }
              alt={step === "verify" ? "Watchdog checking verification details" : "Signing Concierge welcoming you"}
              width={156}
              height={156}
            />
          </div>
          <p className="sh-aside-name">{step === "verify" ? "Watchdog" : "Signing Concierge"}</p>
          <p className="sh-aside-quote">
            {step === "verify"
              ? "“Check your email and WhatsApp number right next to each code — fix a typo or resend any time.”"
              : "“Welcome to signing.co.za. Setup takes about a minute, and your data stays in South Africa.”"}
          </p>
          <ul className="sh-aside-list">
            <li>Each code verifies independently with its own green tick.</li>
            <li>Spot a typo in your phone number? Edit it inline without starting over.</li>
            <li>Hosted in Cape Town (af-south-1) with ECT Act-ready audit trails.</li>
          </ul>
        </aside>
      </main>
      <BrandFooter />
    </div>
  );
}

export function LoginPage() {
  const nav = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [totp, setTotp] = useState("");
  const [need2fa, setNeed2fa] = useState(false);
  const [magicSent, setMagicSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const res = await api<{ pending2fa: boolean; needsVerification: boolean }>("/api/v1/auth/login", {
        method: "POST",
        body: JSON.stringify({ email, password }),
      });
      if (res.pending2fa) {
        setNeed2fa(true);
        return;
      }
      nav(res.needsVerification ? "/verify" : "/app");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function finish2fa(e: FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      await api("/api/v1/auth/2fa/login", { method: "POST", body: JSON.stringify({ code: totp }) });
      nav("/app");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function magic() {
    if (!email.trim()) {
      setError("Enter your email address first so we know where to send the sign-in link.");
      return;
    }
    setError("");
    setBusy(true);
    try {
      await api("/api/v1/auth/magic", { method: "POST", body: JSON.stringify({ email }) });
      setMagicSent(true);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="sh-surface">
      <BrandHeader />
      <main id="content" className="sh-auth-main" tabIndex={-1}>
        <section className="sh-auth-card">
          <p className="sh-auth-kicker">Workspace access</p>
          <h1 className="sh-auth-title">{need2fa ? "Two-factor verification" : "Sign in to signing.co.za"}</h1>
          <p className="sh-auth-sub">
            {need2fa
              ? "Enter the 6-digit code from your authenticator app to finish signing in."
              : "Use your password or request a 5-minute magic sign-in link by email."}
          </p>

          {!need2fa ? (
            <form className="sh-form" onSubmit={submit}>
              <div className="sh-field">
                <label className="sh-label" htmlFor="login-email">Email address</label>
                <input
                  id="login-email"
                  type="email"
                  className="sh-input"
                  autoComplete="username"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                />
              </div>

              <div className="sh-field">
                <label className="sh-label" htmlFor="login-password">Password</label>
                <div className="sh-pw-row">
                  <input
                    id="login-password"
                    type={showPw ? "text" : "password"}
                    className="sh-input"
                    autoComplete="current-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                  <button className="sh-btn sh-btn-outline" type="button" onClick={() => setShowPw((v) => !v)}>
                    {showPw ? "Hide" : "Show"}
                  </button>
                </div>
              </div>

              {magicSent && (
                <div className="sh-alert sh-alert-ok" role="status">
                  If <strong>{email}</strong> is registered, a 5-minute sign-in link is on its way from noreply@signing.co.za.
                </div>
              )}
              {error && <div className="sh-alert sh-alert-error" role="alert">{error}</div>}

              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy}>
                  {busy ? "Signing in…" : "Sign in"}
                </button>
                <button className="sh-btn sh-btn-outline" type="button" disabled={busy} onClick={magic}>
                  Email me a magic link
                </button>
              </div>
            </form>
          ) : (
            <form className="sh-form" onSubmit={finish2fa}>
              <div className="sh-field">
                <label className="sh-label" htmlFor="totp">Authenticator code</label>
                <input
                  id="totp"
                  className="sh-input sh-otp-input"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  maxLength={6}
                  placeholder="000000"
                  value={totp}
                  onChange={(e) => setTotp(e.target.value.replace(/\D/g, "").slice(0, 6))}
                  required
                />
              </div>
              {error && <div className="sh-alert sh-alert-error" role="alert">{error}</div>}
              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy}>
                  {busy ? "Verifying…" : "Confirm code"}
                </button>
                <button className="sh-btn sh-btn-outline" type="button" onClick={() => setNeed2fa(false)}>
                  Back
                </button>
              </div>
            </form>
          )}

          <div className="sh-auth-switch">
            New to signing.co.za? <Link to="/signup">Create an account</Link>
          </div>
        </section>

        <aside className="sh-auth-aside">
          <div className="sh-aside-dog-wrap">
            <img
              className="sh-aside-dog"
              src="/toolkit/brand/dogs/dog-concierge-512.png"
              alt="Signing Concierge"
              width={156}
              height={156}
            />
          </div>
          <p className="sh-aside-name">Signing Concierge</p>
          <p className="sh-aside-quote">
            “Good to see you back. Your templates, active signing links, and sealed PDFs are waiting inside.”
          </p>
        </aside>
      </main>
      <BrandFooter />
    </div>
  );
}

export function VerifyGatePage() {
  const nav = useNavigate();
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState("");
  const [me, setMe] = useState<{
    email: string;
    phone: string;
    emailVerified: boolean;
    phoneVerified: boolean;
  } | null>(null);

  useEffect(() => {
    api<{ user: { email: string; phone: string; emailVerified: boolean; phoneVerified: boolean }; needsVerification: boolean }>("/api/v1/auth/me")
      .then((res) => {
        if (!res.needsVerification) {
          nav("/app");
          return;
        }
        setMe(res.user);
      })
      .catch((err) => setLoadErr((err as Error).message || "Please sign in to verify your account."))
      .finally(() => setLoading(false));
  }, [nav]);

  return (
    <div className="sh-surface">
      <BrandHeader />
      <main id="content" className="sh-auth-main" tabIndex={-1}>
        <section className="sh-auth-card">
          <p className="sh-auth-kicker">Account verification</p>
          <h1 className="sh-auth-title">Finish verifying your email &amp; WhatsApp</h1>
          <p className="sh-auth-sub">
            Verify each channel below. If your phone number has a typo, edit it right on the WhatsApp row and resend.
          </p>

          {loading && <p className="sh-hint">Loading your verification details…</p>}
          {loadErr && (
            <div className="sh-alert sh-alert-error" role="alert">
              {loadErr} <Link to="/login" style={{ textDecoration: "underline" }}>Go to Sign in</Link>
            </div>
          )}

          {me && (
            <InlineVerificationRows
              initialEmail={me.email}
              initialCountry=""
              initialLocal=""
              initialPhoneE164={me.phone}
              initialEmailVerified={me.emailVerified}
              initialPhoneVerified={me.phoneVerified}
              onAllVerified={() => nav("/app")}
            />
          )}
        </section>

        <aside className="sh-auth-aside">
          <div className="sh-aside-dog-wrap">
            <img
              className="sh-aside-dog"
              src="/toolkit/brand/dogs/dog-watchdog-inspecting-512.png"
              alt="Watchdog checking your verification status"
              width={156}
              height={156}
            />
          </div>
          <p className="sh-aside-name">Watchdog</p>
          <p className="sh-aside-quote">
            “Your verified progress is saved automatically. Tick off whichever channel is still pending.”
          </p>
        </aside>
      </main>
      <BrandFooter />
    </div>
  );
}
