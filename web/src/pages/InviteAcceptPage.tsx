import { FormEvent, useEffect, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api } from "../api";
import { GuideBanner } from "../components/AppUI";
import { cleanOTP, focusField, focusSoon, isDesktopPointer } from "../formFocus";

export function InviteAcceptPage({ onJoined }: { onJoined?: () => Promise<void> | void }) {
  const { token } = useParams();
  const [title, setTitle] = useState("");
  const [country, setCountry] = useState("+27");
  const [local, setLocal] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [sentNotice, setSentNotice] = useState("");
  const [sending, setSending] = useState(false);
  const [joining, setJoining] = useState(false);
  const otpRef = useRef<HTMLInputElement>(null);
  const localRef = useRef<HTMLInputElement>(null);
  const titleRef = useRef<HTMLInputElement>(null);
  const nav = useNavigate();

  // Desktop: start in the first empty field.
  useEffect(() => {
    if (!isDesktopPointer()) return;
    const id = window.requestAnimationFrame(() => {
      if (localRef.current && !localRef.current.value) focusField(localRef.current);
    });
    return () => window.cancelAnimationFrame(id);
  }, []);

  async function sendWA(e: FormEvent) {
    e.preventDefault();
    if (sending) return;
    setError("");
    setSentNotice("");
    if (!local.trim()) {
      setError("Enter your WhatsApp phone number first.");
      focusSoon(() => localRef.current);
      return;
    }
    setSending(true);
    try {
      await api("/api/v1/auth/otp/whatsapp", {
        method: "POST",
        body: JSON.stringify({ countryCode: country, localNumber: local }),
      });
      setSentNotice("We sent a 6-digit code to your WhatsApp. Enter it in Step 2 below.");
      focusSoon(() => otpRef.current);
    } catch (err) {
      setError((err as Error).message || "Could not send WhatsApp code. Check your number and try again.");
    } finally {
      setSending(false);
    }
  }

  async function accept(e: FormEvent) {
    e.preventDefault();
    if (joining) return;
    setError("");
    if (!title.trim()) {
      setError("Enter your job title so templates match your role.");
      focusSoon(() => titleRef.current);
      return;
    }
    setJoining(true);
    try {
      if (code) {
        await api("/api/v1/auth/otp/whatsapp/verify", {
          method: "POST",
          body: JSON.stringify({ code }),
        });
      }
      await api(`/api/v1/invites/${token}/accept`, {
        method: "POST",
        body: JSON.stringify({ title }),
      });
      await onJoined?.();
      nav("/app");
    } catch (err) {
      const msg = (err as Error).message || "Could not join this business. Check your details and try again.";
      setError(msg);
      const lower = msg.toLowerCase();
      if (lower.includes("code")) focusSoon(() => otpRef.current, true);
      else if (lower.includes("title")) focusSoon(() => titleRef.current, true);
    } finally {
      setJoining(false);
    }
  }

  return (
    <>
      <GuideBanner
        title="Join this business"
        description="Opening your invitation email confirmed your email address. Verify your WhatsApp number and confirm your job title to join the team."
        role="concierge"
      />

      {error && (
        <div id="inv-error" className="sa-notice sa-notice-error" role="alert">
          <span>{error}</span>
        </div>
      )}

      {sentNotice && (
        <div className="sa-notice sa-notice-ok" role="status">
          <span>{sentNotice}</span>
        </div>
      )}

      <div className="sa-grid-2">
        <section className="sa-card">
          <h2 className="sa-card-title">Step 1: Verify your WhatsApp</h2>
          <p className="sa-card-sub">
            We send a one-time 6-digit code to your WhatsApp so your team knows it is really you.
          </p>
          <form onSubmit={sendWA} noValidate>
            <div className="sa-field">
              <label className="sa-label" htmlFor="inv-local">
                WhatsApp number
              </label>
              <span className="sa-hint">
                South Africa defaults to +27. Enter the rest of your number (example: 82 123 4567).
              </span>
              <div className="phone">
                <input
                  className="sa-input"
                  aria-label="Country code"
                  autoComplete="tel-country-code"
                  value={country}
                  onChange={(e) => setCountry(e.target.value)}
                />
                <input
                  ref={localRef}
                  id="inv-local"
                  className="sa-input"
                  aria-label="Local number"
                  type="tel"
                  autoComplete="tel-national"
                  placeholder="82 123 4567"
                  value={local}
                  onChange={(e) => setLocal(e.target.value)}
                />
              </div>
            </div>
            <button
              className="sa-btn sa-btn-secondary"
              type="submit"
              disabled={sending}
              aria-busy={sending}
            >
              {sending ? "Sending…" : sentNotice ? "Resend WhatsApp code" : "Send WhatsApp code"}
            </button>
          </form>
        </section>

        <section className="sa-card">
          <h2 className="sa-card-title">Step 2: Enter code and job title</h2>
          <p className="sa-card-sub">
            Type the 6-digit code from WhatsApp and the job title you use at this company.
          </p>
          <form onSubmit={accept} noValidate>
            <div className="sa-field">
              <label className="sa-label" htmlFor="inv-otp">
                WhatsApp 6-digit code
              </label>
              <span className="sa-hint">
                Leave blank only if your WhatsApp is already verified on this account.
              </span>
              <input
                ref={otpRef}
                id="inv-otp"
                className="sa-input sa-input-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                enterKeyHint="next"
                placeholder="123456"
                value={code}
                aria-invalid={error && error.toLowerCase().includes("code") ? true : undefined}
                aria-describedby={error ? "inv-error" : undefined}
                onChange={(e) => setCode(cleanOTP(e.target.value))}
              />
            </div>

            <div className="sa-field">
              <label className="sa-label" htmlFor="join-title">
                Your job title
              </label>
              <span className="sa-hint">
                Example: Sales Representative, HR Manager, or Operations Clerk.
              </span>
              <input
                ref={titleRef}
                id="join-title"
                className="sa-input"
                autoComplete="organization-title"
                enterKeyHint="done"
                placeholder="e.g. HR Manager"
                value={title}
                aria-invalid={error && error.toLowerCase().includes("title") ? true : undefined}
                aria-describedby={error ? "inv-error" : undefined}
                onChange={(e) => setTitle(e.target.value)}
                required
              />
            </div>

            <button
              className="sa-btn sa-btn-primary"
              type="submit"
              disabled={joining}
              aria-busy={joining}
            >
              {joining ? "Joining…" : "Join business"}
            </button>
          </form>
        </section>
      </div>
    </>
  );
}
