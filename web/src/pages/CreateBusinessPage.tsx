import { FormEvent, useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, ApiError, is2FARequiredError } from "../api";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import {
  GuideBanner,
  RoleIllustration,
  StatusBadge,
  TwoFAHelpLink,
} from "../components/AppUI";
import { focusField, focusSoon, isDesktopPointer } from "../formFocus";
import { Business, User } from "../types";
import { collapseSpace, validateTitle } from "../validate";
import Hint from "../components/Hint";

export function StructureGuideCard() {
  return (
    <aside className="sa-card sg-m3-pane-sticky">
      <div className="sa-between" style={{ marginBottom: 10 }}>
        <h2 className="sa-card-title" style={{ marginBottom: 0 }}>
          How to structure your business
        </h2>
        <div style={{ width: 52, height: 52 }} aria-hidden="true">
          <RoleIllustration role="concierge" size={52} />
        </div>
      </div>
      <Hint as="p" fixed="pages-createbusinesspage-eb39bbc" className="sa-card-sub">
        Pick the option that fits your team. You can always add more titles or businesses later.
      </Hint>
      <ol style={{ margin: 0, paddingLeft: 20, lineHeight: 1.7, color: "var(--signing-text-secondary)", fontSize: 14.5 }}>
        <li style={{ marginBottom: 10 }}>
          <strong style={{ color: "var(--signing-text-primary)" }}>Simple setup:</strong> one
          Business with 2 or 3 broad job titles, such as Director, HR, and Sales.
        </li>
        <li style={{ marginBottom: 10 }}>
          <strong style={{ color: "var(--signing-text-primary)" }}>Branch or team control:</strong>{" "}
          one Business with specific titles such as JHB Sales, matched to each template&apos;s
          viewable titles.
        </li>
        <li>
          <strong style={{ color: "var(--signing-text-primary)" }}>Separate companies:</strong>{" "}
          create a separate Business for each legal entity or isolated division. One login switches
          between them.
        </li>
      </ol>
    </aside>
  );
}

export function CreateBusinessPage({
  user,
  onCreated,
}: {
  user: User;
  onCreated: () => Promise<void> | void;
}) {
  const nav = useNavigate();
  const [name, setName] = useState("");
  const [title, setTitle] = useState("Administrator");
  const [error, setError] = useState("");
  const [limitHit, setLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");
  const [fieldError, setFieldError] = useState<"name" | "title" | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [serverRequires2FA, setServerRequires2FA] = useState(false);

  const nameRef = useRef<HTMLInputElement>(null);
  const titleRef = useRef<HTMLInputElement>(null);

  const blockedBy2FA = !user.totpEnabled || serverRequires2FA;

  useEffect(() => {
    if (blockedBy2FA) return;
    if (!isDesktopPointer()) return;
    const id = window.requestAnimationFrame(() => {
      if (nameRef.current && !nameRef.current.value) focusField(nameRef.current);
    });
    return () => window.cancelAnimationFrame(id);
  }, [blockedBy2FA]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (submitting) return;
    setError("");
    setLimitHit("");
    setFieldError(null);

    const trimmedName = collapseSpace(name);
    if (trimmedName.length < 2) {
      setError("Enter your business or organisation name (at least 2 characters).");
      setFieldError("name");
      focusSoon(() => nameRef.current, true);
      return;
    }

    const titleErr = validateTitle(title);
    if (titleErr) {
      setError(titleErr);
      setFieldError("title");
      focusSoon(() => titleRef.current, true);
      return;
    }

    setSubmitting(true);
    try {
      const res = await api<{ business: Business }>("/api/v1/businesses", {
        method: "POST",
        body: JSON.stringify({ name: trimmedName, title: collapseSpace(title) }),
      });
      await onCreated();
      nav(`/app/b/${res.business.id}`);
    } catch (err) {
      if (is2FARequiredError(err)) {
        setServerRequires2FA(true);
        return;
      }
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not create the business. Please try again.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
      focusSoon(() => nameRef.current);
    } finally {
      setSubmitting(false);
    }
  }

  if (blockedBy2FA) {
    return (
      <>
        <GuideBanner
          title="First, protect your account"
          description="Turn on 2-step sign-in (2FA) before creating a business. As the business creator, you will have Admin access to invite staff and send legal documents."
          role="guardian-verifying"
          badge={<StatusBadge tone="required">Step required before creating a business</StatusBadge>}
          actions={
            <>
              <Link
                className="sa-btn sa-btn-primary"
                to="/app/security?next=/app/businesses/new"
              >
                Set up 2FA now
              </Link>
              <Link className="sa-btn sa-btn-secondary" to="/app">
                Back to Dashboard
              </Link>
            </>
          }
        />

        <section className="sa-card">
          <h2 className="sa-card-title">What happens next (takes under 2 minutes)</h2>
          <p className="sa-card-sub">
            Two-factor authentication (2FA) uses a free app on your phone to show a 6-digit code
            when you sign in. Once it is on, we bring you straight back here to create your
            business.
          </p>
          <ol style={{ margin: "0 0 20px", paddingLeft: 20, lineHeight: 1.75, color: "var(--signing-text-secondary)" }}>
            <li>Open or install Google Authenticator or Microsoft Authenticator on your phone.</li>
            <li>Scan the QR code on the Security screen and type the 6 numbers.</li>
            <li>Save your recovery codes and return straight to Create Business.</li>
          </ol>
          <div className="sa-row">
            <Link
              className="sa-btn sa-btn-primary"
              to="/app/security?next=/app/businesses/new"
            >
              Set up 2FA now
            </Link>
            <TwoFAHelpLink />
          </div>
        </section>
      </>
    );
  }

  return (
    <>
      <GuideBanner
        title="Create a business"
        description="Set up a workspace for your business or organisation. You will start as the business Admin and can invite teammates once it is created."
        role="concierge"
        badge={<StatusBadge tone="enabled">2FA verified</StatusBadge>}
      />

      <div className="sg-m3-supporting-pane">
        <section className="sa-card">
          <h2 className="sa-card-title">Business details</h2>
          <Hint as="p" fixed="pages-createbusinesspage-7ea3fc8" className="sa-card-sub">
            Your business name appears on signing pages and signed documents sent to clients.
          </Hint>

          <form onSubmit={submit} noValidate>
            <div className="sa-field">
              <label className="sa-label" htmlFor="biz-name">
                Business or organisation name
              </label>
              <Hint as="span" fixed="pages-createbusinesspage-f10cc73" className="sa-hint">
                Example: Mokoena Logistics (Pty) Ltd or Bright Smile Dental
              </Hint>
              <input
                ref={nameRef}
                id="biz-name" data-sg-control="biz.name"
                className="sa-input"
                autoComplete="organization"
                enterKeyHint="next"
                placeholder="e.g. Mokoena Logistics (Pty) Ltd"
                value={name}
                aria-invalid={fieldError === "name" ? true : undefined}
                aria-describedby={fieldError === "name" ? "biz-form-error" : undefined}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </div>

            <div className="sa-field">
              <label className="sa-label" htmlFor="biz-title">
                Your job title in this business
              </label>
              <Hint as="span" fixed="pages-createbusinesspage-bc92fa0" className="sa-hint">
                Titles control which templates you can view or sign. Example: Director, HR Manager,
                or Administrator.
              </Hint>
              <input
                ref={titleRef}
                id="biz-title" data-sg-control="biz.title"
                className="sa-input"
                autoComplete="organization-title"
                enterKeyHint="done"
                placeholder="Administrator"
                value={title}
                aria-invalid={fieldError === "title" ? true : undefined}
                aria-describedby={fieldError === "title" ? "biz-form-error" : undefined}
                onChange={(e) => setTitle(e.target.value)}
                required
              />
            </div>

            {error && !limitHit && (
              <p id="biz-form-error" className="sa-notice sa-notice-error" role="alert">
                {error}
              </p>
            )}
            {error && limitHit && <LimitPrompt limit={limitHit} message={error} />}

            <div className="sa-row">
              <button
                className="sa-btn sa-btn-primary"
                type="submit" data-sg-control="biz.submit"
                disabled={submitting}
                aria-busy={submitting}
              >
                {submitting ? "Creating business…" : "Create business"}
              </button>
              <Link className="sa-btn sa-btn-ghost" to="/app">
                Cancel
              </Link>
            </div>
          </form>
        </section>

        <StructureGuideCard />
      </div>
    </>
  );
}
