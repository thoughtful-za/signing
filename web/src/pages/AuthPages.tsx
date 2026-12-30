import { afterAuthPath, afterAuthQuery, rememberAfterAuth } from "../afterAuth";
import { FormEvent, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { normalizePhone, validateFullName, validateOTP } from "../validate";
import { BrandHeader } from "../components/BrandHeader";
import { cleanOTP, focusField, focusSoon, isDesktopPointer } from "../formFocus";
import { BrandFooter } from "../components/BrandFooter";
import { TwoFAHelpLink } from "../components/AppUI";
import "./AuthPages.css";
import { PageBackdrop } from "../components/PageBackdrop";
import { AccountDisabledBanner, DisabledAccountNotice, ReenableRequestLink } from "../components/ReenableAccountPage";
import { accountRequest } from "../components/accountApi";
import Hint, { useHintState } from "../components/Hint";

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
  /** Codes were just sent by the signup submit, so focus the first code box on mount. */
  focusCodeOnMount?: boolean;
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
  const [emailInfo, setEmailInfo] = useHintState(
    props.initialEmailError
      ? ""
      : props.initialEmailVerified
        ? "Email verified."
        : props.initialEmailSent === false
          ? "Could not send email code yet. Click Resend to try again."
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
  const [waInfo, setWaInfo] = useHintState(
    props.initialWhatsappError
      ? ""
      : props.initialPhoneVerified
        ? "WhatsApp verified."
        : props.initialWhatsappSent === false
          ? "WhatsApp code was not delivered yet. Check your number or click Resend."
          : "6-digit code sent via WhatsApp."
  );

  const editPhonePreview = useMemo(() => normalizePhone(country, local), [country, local]);

  const emailInputRef = useRef<HTMLInputElement>(null);
  const waInputRef = useRef<HTMLInputElement>(null);
  // Value of a code that was rejected, so a later focus can select it for replacement.
  const emailRejected = useRef<string | null>(null);
  const waRejected = useRef<string | null>(null);
  const emailCodeRef = useRef("");
  const waCodeRef = useRef("");
  emailCodeRef.current = emailCode;
  waCodeRef.current = waCode;

  function focusEmailCode() {
    const select = emailRejected.current !== null && emailRejected.current === emailCodeRef.current;
    focusSoon(() => emailInputRef.current, select);
  }
  function focusWaCode() {
    const select = waRejected.current !== null && waRejected.current === waCodeRef.current;
    focusSoon(() => waInputRef.current, select);
  }

  // First code box when the rows appear: always right after signup sent the codes,
  // otherwise (opening /verify) only on desktop so phones do not pop the keyboard.
  useEffect(() => {
    if (!props.focusCodeOnMount && !isDesktopPointer()) return;
    const id = window.requestAnimationFrame(() => {
      if (!emailVerified && emailInputRef.current) focusField(emailInputRef.current);
      else if (!waVerified && waInputRef.current) focusField(waInputRef.current);
    });
    return () => window.cancelAnimationFrame(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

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
      emailRejected.current = null;
      if (!waVerified) focusWaCode();
    } catch (err) {
      const msg = (err as Error).message || "Email code is incorrect.";
      setEmailErr("Email code: " + msg);
      emailRejected.current = cleaned;
      focusSoon(() => emailInputRef.current, true);
    } finally {
      setEmailBusy(false);
    }
  }

  async function resendEmail() {
    setEmailErr("");
    // Focus inside the tap itself so mobile Safari opens the keyboard.
    focusField(emailInputRef.current, emailRejected.current !== null && emailRejected.current === emailCode);
    const before = emailCode;
    setEmailBusy(true);
    try {
      await api("/api/v1/auth/otp/email", { method: "POST", body: "{}" });
      setEmailInfo("Fresh 6-digit code sent to " + email + ".");
      setEmailCooldown(30);
      // Do not select a code the user started typing while the send was running.
      const unchanged = emailCodeRef.current === before;
      focusSoon(() => emailInputRef.current, unchanged && emailRejected.current !== null && emailRejected.current === before);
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
          emailRejected.current = null;
          focusSoon(() => emailInputRef.current);
        }
      } else {
        setEmail(nextEmail);
        setEditingEmail(false);
        await api("/api/v1/auth/otp/email", { method: "POST", body: "{}" });
        setEmailInfo("Fresh 6-digit code sent to " + nextEmail + ".");
        setEmailCooldown(30);
        focusSoon(() => emailInputRef.current);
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
      waRejected.current = null;
      if (!emailVerified) focusEmailCode();
    } catch (err) {
      const msg = (err as Error).message || "WhatsApp code is incorrect.";
      setWaErr("WhatsApp code: " + msg);
      waRejected.current = cleaned;
      focusSoon(() => waInputRef.current, true);
    } finally {
      setWaBusy(false);
    }
  }

  async function resendWhatsApp() {
    setWaErr("");
    focusField(waInputRef.current, waRejected.current !== null && waRejected.current === waCode);
    const before = waCode;
    setWaBusy(true);
    try {
      await api("/api/v1/auth/otp/whatsapp", { method: "POST", body: "{}" });
      setWaInfo("Fresh 6-digit WhatsApp code sent to " + phoneDisplay + ".");
      setWaCooldown(30);
      const unchanged = waCodeRef.current === before;
      focusSoon(() => waInputRef.current, unchanged && waRejected.current !== null && waRejected.current === before);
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
      waRejected.current = null;
      focusSoon(() => waInputRef.current);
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
            <span className="sh-vrow-target">{email || "Not set"}</span>
            {!editingEmail && props.signupContext && (
              <button
                type="button"
                className="sh-btn sh-btn-ghost sh-btn-sm"
                aria-label="Edit email"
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
              autoComplete="email"
              spellCheck={false}
              enterKeyHint="send"
              value={draftEmail}
              onChange={(e) => setDraftEmail(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  if (!emailBusy) void saveEmailEdit();
                }
              }}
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
          <form
            className="sh-vrow-inline"
            onSubmit={(e) => {
              e.preventDefault();
              if (!emailBusy && emailCode.length >= 6) void verifyEmail();
            }}
          >
            <input
              ref={emailInputRef}
              id="email-otp"
              data-sg-control="signup.email_code" data-sg-sensitive="true" aria-label="6-digit Email code"
              className="sh-input sh-otp-input"
              inputMode="numeric"
              autoComplete="one-time-code"
              enterKeyHint="done"
              placeholder="000000"
              value={emailCode}
              aria-invalid={emailErr ? true : undefined}
              aria-describedby={emailErr ? "email-otp-error" : undefined}
              onChange={(e) => {
                setEmailCode(cleanOTP(e.target.value));
                if (emailErr) setEmailErr("");
              }}
            />
            <button
              type="submit"
              className="sh-btn sh-btn-seal sh-btn-sm"
              disabled={emailBusy || emailCode.length < 6}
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
          </form>
        )}

        {emailErr && (
          <div className="sh-vrow-msg is-err" role="alert" id="email-otp-error">
            {emailErr}
          </div>
        )}
        {!emailErr && emailInfo && (
          <Hint as="div" className={"sh-vrow-msg " + (emailVerified ? "is-ok" : "is-info")}>
            {emailInfo}
          </Hint>
        )}
      </div>

      {/* ROW 2: WHATSAPP */}
      <div className={"sh-vrow " + (waVerified ? "is-verified" : waErr ? "has-error" : "")}>
        <div className="sh-vrow-top">
          <div className="sh-vrow-channel">
            <span className="sh-vrow-title">WhatsApp</span>
            <span className="sh-vrow-target">{phoneDisplay || "Not set"}</span>
            {!editingPhone && (
              <button
                type="button"
                className="sh-btn sh-btn-ghost sh-btn-sm"
                aria-label="Edit phone number"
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
                  enterKeyHint="send"
                  value={local}
                  onChange={(e) => setLocal(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      if (!waBusy) void savePhoneEdit();
                    }
                  }}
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
          <form
            className="sh-vrow-inline"
            onSubmit={(e) => {
              e.preventDefault();
              if (!waBusy && waCode.length >= 6) void verifyWhatsApp();
            }}
          >
            <input
              ref={waInputRef}
              id="wa-otp"
              data-sg-control="signup.wa_code" data-sg-sensitive="true" aria-label="6-digit WhatsApp code"
              className="sh-input sh-otp-input"
              inputMode="numeric"
              autoComplete="one-time-code"
              enterKeyHint="done"
              placeholder="000000"
              value={waCode}
              aria-invalid={waErr ? true : undefined}
              aria-describedby={waErr ? "wa-otp-error" : undefined}
              onChange={(e) => {
                setWaCode(cleanOTP(e.target.value));
                if (waErr) setWaErr("");
              }}
            />
            <button
              type="submit"
              className="sh-btn sh-btn-seal sh-btn-sm"
              disabled={waBusy || waCode.length < 6}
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
          </form>
        )}

        {waErr && (
          <div className="sh-vrow-msg is-err" role="alert" id="wa-otp-error">
            {waErr}
          </div>
        )}
        {!waErr && waInfo && (
          <Hint as="div" className={"sh-vrow-msg " + (waVerified ? "is-ok" : "is-info")}>
            {waInfo}
          </Hint>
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
  const [signupParams] = useSearchParams();
  rememberAfterAuth(signupParams.get("next"));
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
  const [errorField, setErrorField] = useState<string | null>(null);
  const gateRef = useRef<HTMLFormElement>(null);
  const detailsRef = useRef<HTMLFormElement>(null);

  // Desktop: put the cursor in the first field when a step opens.
  useEffect(() => {
    if (!isDesktopPointer()) return;
    const id = window.requestAnimationFrame(() => {
      const form = step === "gate" ? gateRef.current : step === "form" ? detailsRef.current : null;
      const first = form?.querySelector<HTMLInputElement>("input");
      if (first && !first.value) focusField(first);
    });
    return () => window.cancelAnimationFrame(id);
  }, [step]);

  // After a failed submit, focus the field the error belongs to.
  useEffect(() => {
    if (!error || !errorField) return;
    const el = document.getElementById(errorField);
    if (el) {
      (el as HTMLElement).focus();
      if (el instanceof HTMLInputElement && el.type !== "password" && el.value) el.select();
    }
  }, [error, errorField]);

  function failSignup(message: string) {
    const m = message.toLowerCase();
    let field: string | null = null;
    if (step === "gate") field = "invite";
    else if (m.includes("name")) field = "fullName";
    else if (m.includes("email")) field = "email";
    else if (m.includes("phone") || m.includes("country")) field = "local";
    else if (m.includes("password")) field = "new-password";
    setErrorField(field);
    setError(message);
  }

  async function gate(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    setError("");
    setErrorField(null);
    setBusy(true);
    try {
      await api("/api/v1/auth/signup/gate", { method: "POST", body: JSON.stringify({ code }) });
      setStep("form");
    } catch (err) {
      failSignup((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    const nameErr = validateFullName(fullName);
    if (nameErr) {
      failSignup(nameErr);
      return;
    }
    setError("");
    setErrorField(null);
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
      failSignup((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="sh-surface">
      <PageBackdrop />
      <BrandHeader />
      <main id="content" className="sh-auth-main" tabIndex={-1}>
        <section className="sh-auth-card">
          <p className="sh-auth-kicker">Account onboarding</p>
          <h1 className="sh-auth-title">Create your Signing.co.za account</h1>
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
            <form className="sh-form" onSubmit={gate} ref={gateRef}>
              <div className="sh-field">
                <label className="sh-label" htmlFor="invite">Invitation code</label>
                <Hint as="p" fixed="pages-authpages-f44e7e8" className="sh-hint">Enter your early-access invitation code to continue.</Hint>
                <input
                  id="invite" data-sg-control="signup.invite"
                  name="invite"
                  className="sh-input sh-mono"
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  required
                  autoComplete="one-time-code"
                  aria-invalid={error ? true : undefined}
                  aria-describedby={error ? "signup-gate-error" : undefined}
                />
              </div>
              {error && <div className="sh-alert sh-alert-error" role="alert" id="signup-gate-error">{error}</div>}
              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy} data-sg-control="signup.invite_submit">
                  {busy ? "Checking…" : "Continue"}
                </button>
              </div>
            </form>
          )}

          {step === "form" && (
            <form className="sh-form" onSubmit={submit} ref={detailsRef}>
              <div className="sh-field">
                <label className="sh-label" htmlFor="fullName">Full name</label>
                <input
                  id="fullName" data-sg-control="signup.name"
                  name="name"
                  className="sh-input"
                  autoComplete="name"
                  enterKeyHint="next"
                  aria-invalid={error && errorField === "fullName" ? true : undefined}
                  aria-describedby={error && errorField === "fullName" ? "signup-error" : undefined}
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
                  data-sg-control="signup.email"
                  type="email"
                  className="sh-input"
                  autoComplete="username"
                  spellCheck={false}
                  enterKeyHint="next"
                  aria-invalid={error && errorField === "email" ? true : undefined}
                  aria-describedby={error && errorField === "email" ? "signup-error" : undefined}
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
                    <select id="cc" name="countryCode" data-sg-control="signup.country" className="sh-select" value={country} onChange={(e) => setCountry(e.target.value)}>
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
                      data-sg-control="signup.phone"
                      type="tel"
                      className="sh-input"
                      autoComplete="tel-national"
                      enterKeyHint="next"
                      aria-invalid={error && errorField === "local" ? true : undefined}
                      aria-describedby={error && errorField === "local" ? "signup-error" : undefined}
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
                    id="new-password" data-sg-control="signup.password" data-sg-sensitive="true"
                    name="new-password"
                    className="sh-input"
                    type={showPw ? "text" : "password"}
                    autoComplete="new-password"
                    enterKeyHint="done"
                    aria-invalid={error && errorField === "new-password" ? true : undefined}
                    aria-describedby={error && errorField === "new-password" ? "signup-error" : undefined}
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                  <button className="sh-btn sh-btn-outline" type="button" onClick={() => setShowPw((v) => !v)}>
                    {showPw ? "Hide" : "Show"}
                  </button>
                </div>
                <Hint as="p" fixed="pages-authpages-cdc08d7" className="sh-hint">You can sign in with a password or an email magic link.</Hint>
              </div>

              {error && <div className="sh-alert sh-alert-error" role="alert" id="signup-error">{error}</div>}

              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy} data-sg-control="signup.submit" data-sg-serious="true">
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
              focusCodeOnMount
              onAllVerified={() => nav(afterAuthPath("/app"))}
            />
          )}

          <div className="sh-auth-switch">
            Already have an account? <Link to={afterAuthQuery("/login")}>Sign in</Link>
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
              alt={step === "verify" ? "Security checking verification details" : "Helper welcoming you"}
              width={156}
              height={156}
            />
          </div>
          <p className="sh-aside-name">{step === "verify" ? "Security" : "Helper"}</p>
          <p className="sh-aside-quote">
            {step === "verify"
              ? "“Check your email and WhatsApp number right next to each code. Fix a typo or resend any time.”"
              : "“Welcome to Signing.co.za. Setup takes about a minute, and your data stays in South Africa.”"}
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

export function LoginPage({ onSignedIn }: { onSignedIn?: () => Promise<void> } = {}) {
  const nav = useNavigate();
  const [searchParams] = useSearchParams();
  const initial2fa = searchParams.get("step") === "2fa";
  rememberAfterAuth(searchParams.get("next"));
  const after2fa = searchParams.get("next") === "/verify" ? "/verify" : "/app";
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [totp, setTotp] = useState("");
  const [useRecovery, setUseRecovery] = useState(false);
  const [recoveryCode, setRecoveryCode] = useState("");
  const [need2fa, setNeed2fa] = useState(initial2fa);
  const [after2faDest, setAfter2faDest] = useState(after2fa);
  const [magicSent, setMagicSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [errorField, setErrorField] = useState<string | null>(null);
  const [disabledNotice, setDisabledNotice] = useState<{ needs2fa: boolean } | null>(null);
  const justDisabled = searchParams.get("disabled") === "1";

  useEffect(() => {
    if (searchParams.get("step") === "2fa") {
      setNeed2fa(true);
      setAfter2faDest(searchParams.get("next") === "/verify" ? "/verify" : "/app");
    }
  }, [searchParams]);

  // If this browser is already signed in but still waiting for the authenticator
  // code (for example after reloading this page), show the code step straight away.
  useEffect(() => {
    let cancelled = false;
    api<{ pending2fa: boolean; needsVerification: boolean }>("/api/v1/auth/me")
      .then((me) => {
        if (cancelled || !me.pending2fa) return;
        setAfter2faDest(me.needsVerification ? "/verify" : afterAuthPath("/app"));
        setNeed2fa(true);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  // Desktop: start in the email field.
  useEffect(() => {
    if (need2fa || !isDesktopPointer()) return;
    const id = window.requestAnimationFrame(() => {
      const el = document.getElementById("login-email") as HTMLInputElement | null;
      if (el && !el.value) focusField(el);
    });
    return () => window.cancelAnimationFrame(id);
  }, [need2fa]);

  // When the authenticator or recovery code step opens, focus its code box.
  useEffect(() => {
    if (!need2fa) return;
    const targetId = useRecovery ? "recovery-code" : "totp";
    const id = window.requestAnimationFrame(() => focusField(document.getElementById(targetId)));
    return () => window.cancelAnimationFrame(id);
  }, [need2fa, useRecovery]);

  // After a failed submit, focus the field the error belongs to.
  useEffect(() => {
    if (!error || !errorField) return;
    const el = document.getElementById(errorField);
    if (!el) return;
    el.focus();
    if (el instanceof HTMLInputElement && el.inputMode === "numeric" && el.value) el.select();
  }, [error, errorField]);

  function failLogin(message: string, field: string | null) {
    setErrorField(field);
    setError(message);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    setError("");
    setErrorField(null);
    setDisabledNotice(null);
    setBusy(true);
    try {
      const r = await accountRequest<{ pending2fa: boolean; needsVerification: boolean; needs2fa?: boolean }>("/v1/auth/login", {
        method: "POST",
        body: { email, password },
      });
      if (r.status === 403 && r.data.code === "account_disabled") {
        setDisabledNotice({ needs2fa: r.data.needs2fa === true });
        return;
      }
      if (!r.ok) {
        throw new Error(r.data.error || "Could not sign you in.");
      }
      const res = r.data;
      if (res.pending2fa) {
        setAfter2faDest(res.needsVerification ? "/verify" : afterAuthPath("/app"));
        setNeed2fa(true);
        return;
      }
      if (onSignedIn) await onSignedIn();
      nav(res.needsVerification ? "/verify" : afterAuthPath("/app"), { replace: true });
    } catch (err) {
      const msg = (err as Error).message;
      failLogin(msg, msg.toLowerCase().includes("password is required") ? "login-password" : "login-email");
    } finally {
      setBusy(false);
    }
  }

  async function finish2fa(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    setError("");
    setErrorField(null);
    const submittedCode = useRecovery
      ? recoveryCode.replace(/[^0-9a-zA-Z]/g, "").trim().toLowerCase()
      : totp;
    const targetField = useRecovery ? "recovery-code" : "totp";
    if (!submittedCode) {
      failLogin(
        useRecovery
          ? "Enter one of your 8-character recovery codes."
          : "Enter the 6-digit code from your authenticator app.",
        targetField,
      );
      return;
    }
    setBusy(true);
    try {
      await api("/api/v1/auth/2fa/login", { method: "POST", body: JSON.stringify({ code: submittedCode }) });
      if (onSignedIn) await onSignedIn();
      nav(after2faDest, { replace: true });
    } catch (err) {
      failLogin((err as Error).message, targetField);
    } finally {
      setBusy(false);
    }
  }

  async function magic() {
    if (busy) return;
    if (!email.trim()) {
      failLogin("Enter your email address first so we know where to send the sign-in link.", "login-email");
      return;
    }
    setError("");
    setErrorField(null);
    setBusy(true);
    try {
      await api("/api/v1/auth/magic", { method: "POST", body: JSON.stringify({ email }) });
      setMagicSent(true);
    } catch (err) {
      failLogin((err as Error).message, "login-email");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="sh-surface">
      <PageBackdrop />
      <BrandHeader />
      <main id="content" className="sh-auth-main" tabIndex={-1}>
        <section className="sh-auth-card">
          <p className="sh-auth-kicker">Workspace access</p>
          <h1 className="sh-auth-title">{need2fa ? "Two-factor verification" : "Sign in to Signing.co.za"}</h1>
          {!need2fa && justDisabled && !disabledNotice && <AccountDisabledBanner />}
          {!need2fa && disabledNotice && <DisabledAccountNotice email={email} needs2fa={disabledNotice.needs2fa} />}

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
                  id="login-email" data-sg-control="login.email"
                  name="email"
                  type="email"
                  className="sh-input"
                  autoComplete="username"
                  spellCheck={false}
                  enterKeyHint="next"
                  aria-invalid={error && errorField === "login-email" ? true : undefined}
                  aria-describedby={error && errorField === "login-email" ? "login-error" : undefined}
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                />
              </div>

              <div className="sh-field">
                <label className="sh-label" htmlFor="login-password">Password</label>
                <div className="sh-pw-row">
                  <input
                    id="login-password" data-sg-control="login.password" data-sg-sensitive="true"
                    name="password"
                    type={showPw ? "text" : "password"}
                    className="sh-input"
                    autoComplete="current-password"
                    enterKeyHint="go"
                    aria-invalid={error && errorField === "login-password" ? true : undefined}
                    aria-describedby={error && errorField === "login-password" ? "login-error" : undefined}
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                  <button className="sh-btn sh-btn-outline" type="button" onClick={() => setShowPw((v) => !v)}>
                    {showPw ? "Hide" : "Show"}
                  </button>
                </div>
              </div>

              {magicSent && (
                <Hint as="div" className="sh-alert sh-alert-ok">
                  If <strong>{email}</strong> is registered, a 5-minute sign-in link is on its way from noreply@signing.co.za.
                </Hint>
              )}
              {error && <div className="sh-alert sh-alert-error" role="alert" id="login-error">{error}</div>}

              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy} data-sg-control="login.submit" data-sg-serious="true">
                  {busy ? "Signing in…" : "Sign in"}
                </button>
                <button className="sh-btn sh-btn-outline" type="button" disabled={busy} data-sg-control="login.magic" data-sg-serious="true" onClick={magic}>
                  Email me a magic link
                </button>
              </div>
              <ReenableRequestLink email={email} />
            </form>
          ) : (
            <form className="sh-form" onSubmit={finish2fa}>
              {!useRecovery ? (
                <div className="sh-field">
                  <label className="sh-label" htmlFor="totp">Authenticator code</label>
                  <input
                    id="totp" data-sg-control="login.totp" data-sg-sensitive="true"
                    className="sh-input sh-otp-input"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    enterKeyHint="done"
                    placeholder="000000"
                    value={totp}
                    aria-invalid={error ? true : undefined}
                    aria-describedby={error ? "totp-error" : undefined}
                    onChange={(e) => setTotp(cleanOTP(e.target.value))}
                    required
                  />
                </div>
              ) : (
                <div className="sh-field">
                  <label className="sh-label" htmlFor="recovery-code">Recovery code</label>
                  <p className="sh-hint">
                    Enter one of the 8-character backup codes you saved when you turned on 2FA.
                    Spaces are ignored.
                  </p>
                  <input
                    id="recovery-code"
                    type="text"
                    className="sh-input sh-otp-input"
                    autoComplete="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    enterKeyHint="done"
                    placeholder="a1b2c3d4"
                    value={recoveryCode}
                    aria-invalid={error ? true : undefined}
                    aria-describedby={error ? "totp-error" : undefined}
                    onChange={(e) => setRecoveryCode(e.target.value.replace(/[^0-9a-zA-Z\s]/g, ""))}
                    required
                  />
                </div>
              )}
              {error && <div className="sh-alert sh-alert-error" role="alert" id="totp-error">{error}</div>}
              <div className="sh-form-actions">
                <button className="sh-btn sh-btn-seal" type="submit" disabled={busy}>
                  {busy ? "Verifying…" : useRecovery ? "Use recovery code" : "Confirm code"}
                </button>
                <button
                  className="sh-btn sh-btn-outline"
                  type="button"
                  onClick={() => {
                    setError("");
                    setErrorField(null);
                    setUseRecovery((v) => !v);
                  }}
                >
                  {useRecovery ? "Use 6-digit app code instead" : "Lost your phone? Use a recovery code"}
                </button>
                <button
                  className="sh-btn sh-btn-outline"
                  type="button"
                  onClick={() => {
                    setError("");
                    setErrorField(null);
                    setUseRecovery(false);
                    setNeed2fa(false);
                  }}
                >
                  Back
                </button>
              </div>
              <div style={{ marginTop: 14 }}>
                <TwoFAHelpLink />
              </div>
            </form>
          )}

          <div className="sh-auth-switch">
            New to Signing.co.za? <Link to={afterAuthQuery("/signup")}>Create an account</Link>
          </div>
        </section>

        <aside className="sh-auth-aside">
          <div className="sh-aside-dog-wrap">
            <img
              className="sh-aside-dog"
              src="/toolkit/brand/dogs/dog-concierge-512.png"
              alt="Helper"
              width={156}
              height={156}
            />
          </div>
          <p className="sh-aside-name">Helper</p>
          <p className="sh-aside-quote">
            “Good to see you back. Your templates, active signing links, and signed PDFs are waiting inside.”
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
          nav(afterAuthPath("/app"));
          return;
        }
        setMe(res.user);
      })
      .catch((err) => setLoadErr((err as Error).message || "Please sign in to verify your account."))
      .finally(() => setLoading(false));
  }, [nav]);

  return (
    <div className="sh-surface">
      <PageBackdrop />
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
              onAllVerified={() => nav(afterAuthPath("/app"))}
            />
          )}
        </section>

        <aside className="sh-auth-aside">
          <div className="sh-aside-dog-wrap">
            <img
              className="sh-aside-dog"
              src="/toolkit/brand/dogs/dog-watchdog-inspecting-512.png"
              alt="Security checking your verification status"
              width={156}
              height={156}
            />
          </div>
          <p className="sh-aside-name">Security</p>
          <p className="sh-aside-quote">
            “Your verified progress is saved automatically. Tick off whichever channel is still pending.”
          </p>
        </aside>
      </main>
      <BrandFooter />
    </div>
  );
}
