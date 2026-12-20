import { FormEvent, ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { Link, Navigate, Route, Routes, useNavigate, useParams } from "react-router-dom";
import { api, resetCSRF } from "./api";
import { collapseSpace, normalizePhone, validateFullName, validateOTP, validateTitle } from "./validate";

type User = {
  id: string;
  fullName: string;
  email: string;
  phone: string;
  emailVerified: boolean;
  phoneVerified: boolean;
  totpEnabled: boolean;
};

type Member = { businessId: string; userId: string; name: string; title: string; role: string; status: string; specimenEnabled: boolean };
type Business = { id: string; name: string; defaultExpiryDays: number; require2faAll: boolean; retentionMonths: number; brandColor: string };
type Template = {
  id: string;
  name: string;
  kind: string;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  viewableByTitles: string[];
  signingTitles: string[];
  autoSign: boolean;
  expiryDays: number;
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  excludeFinalSignaturePage: boolean;
  fields: Field[];
};
type Field = {
  id: string;
  type: string;
  label: string;
  party: string;
  maxLength: number;
  options?: string[];
  safeForAutoSign: boolean;
  autoFillSigningDate?: boolean;
};
type Pack = {
  id: string;
  name: string;
  status: string;
  shortCode: string;
  autoSign: boolean;
  autoSignWarning?: string;
  templateIds: string[];
  fields: Record<string, { value: string; locked: boolean }>;
};

const FIELD_TYPES = [
  ["multiline", "Multi-line Text"],
  ["short", "Short Text"],
  ["fullname", "Full Name"],
  ["location", "Location / City"],
  ["date", "Date"],
  ["idpassport", "ID / Passport Number"],
  ["phone", "Phone"],
  ["email", "Email"],
  ["number", "Number"],
  ["dropdown", "Dropdown / Select"],
  ["radio", "Single-choice Radio"],
  ["checkbox", "Tick / Checkbox"],
  ["initials", "Initials"],
  ["signature", "Signature"],
];

function Shell({ user, children }: { user: User | null; children: ReactNode }) {
  const nav = useNavigate();
  async function logout() {
    await api("/api/v1/auth/logout", { method: "POST", body: "{}" });
    resetCSRF();
    nav("/login");
  }
  return (
    <>
      <header className="topbar">
        <Link className="brand" to={user ? "/app" : "/"}>
          signing<span>.co.za</span>
        </Link>
        <nav aria-label="Primary">
          {user ? (
            <>
              <Link to="/app">Dashboard</Link>
              <Link to="/app/sessions">Sessions</Link>
              <Link to="/app/security">Security</Link>
              <button className="linkish" type="button" onClick={logout}>
                Log out
              </button>
            </>
          ) : (
            <>
              <Link to="/login">Log in</Link>
              <Link to="/signup">Sign up</Link>
            </>
          )}
        </nav>
      </header>
      <main id="content" className="wrap" tabIndex={-1}>
        {children}
      </main>
    </>
  );
}

function Home() {
  return (
    <section className="card">
      <h1>Sign agreements with a clear audit trail</h1>
      <p className="muted">Businesses prepare documents, send a short signing link, and receive a sealed PDF. Data stays in South Africa.</p>
      <div className="row">
        <Link className="btn" to="/signup">
          Create an account
        </Link>
        <Link className="btn secondary" to="/login">
          Log in
        </Link>
      </div>
    </section>
  );
}

function Signup() {
  const nav = useNavigate();
  const [step, setStep] = useState<"gate" | "form" | "verify">("gate");
  const [code, setCode] = useState("");
  const [fullName, setFullName] = useState("");
  const [email, setEmail] = useState("");
  const [country, setCountry] = useState("+27");
  const [local, setLocal] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [emailCode, setEmailCode] = useState("");
  const [waCode, setWaCode] = useState("");
  const [error, setError] = useState("");
  const phone = useMemo(() => normalizePhone(country, local), [country, local]);

  async function gate(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      await api("/api/v1/auth/signup/gate", { method: "POST", body: JSON.stringify({ code }) });
      setStep("form");
    } catch (err) {
      setError((err as Error).message);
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
    try {
      await api("/api/v1/auth/signup", {
        method: "POST",
        body: JSON.stringify({ fullName, email, countryCode: country, localNumber: local, password }),
      });
      setStep("verify");
    } catch (err) {
      setError((err as Error).message);
    }
  }

  async function verify(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      if (emailCode) {
        const otpErr = validateOTP(emailCode);
        if (otpErr) throw new Error(otpErr);
        await api("/api/v1/auth/otp/email/verify", { method: "POST", body: JSON.stringify({ code: emailCode }) });
      }
      if (waCode) {
        const otpErr = validateOTP(waCode);
        if (otpErr) throw new Error(otpErr);
        await api("/api/v1/auth/otp/whatsapp/verify", { method: "POST", body: JSON.stringify({ code: waCode }) });
      }
      const me = await api<{ user: User; needsVerification: boolean }>("/api/v1/auth/me");
      if (!me.needsVerification) nav("/app");
    } catch (err) {
      setError((err as Error).message);
    }
  }

  return (
    <section className="card">
      <h1>Create your account</h1>
      {step === "gate" && (
        <form onSubmit={gate}>
          <div className="field">
            <label htmlFor="invite">Invitation code</label>
            <input id="invite" name="invite" value={code} onChange={(e) => setCode(e.target.value)} required autoComplete="one-time-code" />
          </div>
          <button className="btn" type="submit">
            Continue
          </button>
        </form>
      )}
      {step === "form" && (
        <form onSubmit={submit}>
          <div className="field">
            <label htmlFor="fullName">Full name</label>
            <input id="fullName" name="name" autoComplete="name" value={fullName} onChange={(e) => setFullName(e.target.value)} required />
          </div>
          <div className="field">
            <label htmlFor="email">Email</label>
            <input id="email" name="email" type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </div>
          <fieldset className="field">
            <legend>Phone number</legend>
            <div className="phone">
              <div>
                <label htmlFor="cc">Country code</label>
                <select id="cc" name="countryCode" value={country} onChange={(e) => setCountry(e.target.value)}>
                  <option value="+27">+27 South Africa</option>
                  <option value="+264">+264 Namibia</option>
                  <option value="+267">+267 Botswana</option>
                  <option value="+44">+44 United Kingdom</option>
                </select>
              </div>
              <div>
                <label htmlFor="local">Local number</label>
                <input id="local" name="tel" type="tel" autoComplete="tel-national" value={local} onChange={(e) => setLocal(e.target.value)} required />
              </div>
            </div>
            <p className="muted">Saved as {phone || "+27…"}</p>
          </fieldset>
          <div className="field">
            <label htmlFor="new-password">Password (optional)</label>
            <input
              id="new-password"
              name="new-password"
              type={showPw ? "text" : "password"}
              autoComplete="new-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <button className="btn ghost" type="button" onClick={() => setShowPw((v) => !v)}>
              {showPw ? "Hide password" : "Show password"}
            </button>
          </div>
          <button className="btn" type="submit">
            Create account
          </button>
        </form>
      )}
      {step === "verify" && (
        <form onSubmit={verify}>
          <p>Verify both your email and WhatsApp before opening the dashboard. Progress is saved if you leave.</p>
          <div className="field">
            <label htmlFor="email-otp">Email code</label>
            <p id="email-hint" className="muted">
              Enter the 6-digit code sent from noreply@signing.co.za.
            </p>
            <input id="email-otp" name="emailOtp" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={emailCode} onChange={(e) => setEmailCode(e.target.value)} aria-describedby="email-hint" />
          </div>
          <div className="field">
            <label htmlFor="wa-otp">WhatsApp code</label>
            <input id="wa-otp" name="waOtp" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={waCode} onChange={(e) => setWaCode(e.target.value)} />
          </div>
          <button className="btn" type="submit">
            Verify codes
          </button>
        </form>
      )}
      {error && <p className="error">{error}</p>}
    </section>
  );
}

function Login() {
  const nav = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [totp, setTotp] = useState("");
  const [need2fa, setNeed2fa] = useState(false);
  const [magicSent, setMagicSent] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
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
    }
  }

  async function finish2fa(e: FormEvent) {
    e.preventDefault();
    try {
      await api("/api/v1/auth/2fa/login", { method: "POST", body: JSON.stringify({ code: totp }) });
      nav("/app");
    } catch (err) {
      setError((err as Error).message);
    }
  }

  async function magic() {
    await api("/api/v1/auth/magic", { method: "POST", body: JSON.stringify({ email }) });
    setMagicSent(true);
  }

  return (
    <section className="card">
      <h1>Log in</h1>
      {!need2fa ? (
        <form onSubmit={submit}>
          <div className="field">
            <label htmlFor="login-email">Email</label>
            <input id="login-email" type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </div>
          <div className="field">
            <label htmlFor="login-password">Password</label>
            <input id="login-password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <div className="row">
            <button className="btn" type="submit">
              Log in
            </button>
            <button className="btn ghost" type="button" onClick={magic}>
              Email me a magic link
            </button>
          </div>
        </form>
      ) : (
        <form onSubmit={finish2fa}>
          <div className="field">
            <label htmlFor="totp">Authenticator code</label>
            <input id="totp" inputMode="numeric" autoComplete="one-time-code" value={totp} onChange={(e) => setTotp(e.target.value)} />
          </div>
          <button className="btn" type="submit">
            Confirm
          </button>
        </form>
      )}
      {magicSent && <p className="ok">If that email is registered, a 5-minute sign-in link is on its way.</p>}
      {error && <p className="error">{error}</p>}
    </section>
  );
}

function MagicConsume() {
  const { token } = useParams();
  const nav = useNavigate();
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ needsVerification: boolean; pending2fa: boolean }>("/api/v1/auth/magic/consume", {
      method: "POST",
      body: JSON.stringify({ token }),
    })
      .then((res) => nav(res.needsVerification ? "/verify" : "/app"))
      .catch((err) => setError(err.message));
  }, [token, nav]);
  return <p>{error || "Signing you in…"}</p>;
}

function VerifyGate() {
  const nav = useNavigate();
  const [emailCode, setEmailCode] = useState("");
  const [waCode, setWaCode] = useState("");
  const [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      if (emailCode) await api("/api/v1/auth/otp/email/verify", { method: "POST", body: JSON.stringify({ code: emailCode }) });
      if (waCode) await api("/api/v1/auth/otp/whatsapp/verify", { method: "POST", body: JSON.stringify({ code: waCode }) });
      const me = await api<{ needsVerification: boolean }>("/api/v1/auth/me");
      if (!me.needsVerification) nav("/app");
    } catch (err) {
      setError((err as Error).message);
    }
  }
  return (
    <section className="card">
      <h1>Finish verification</h1>
      <form onSubmit={submit}>
        <div className="field">
          <label htmlFor="v-email">Email code</label>
          <input id="v-email" inputMode="numeric" autoComplete="one-time-code" value={emailCode} onChange={(e) => setEmailCode(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="v-wa">WhatsApp code</label>
          <input id="v-wa" inputMode="numeric" autoComplete="one-time-code" value={waCode} onChange={(e) => setWaCode(e.target.value)} />
        </div>
        <button className="btn" type="submit">
          Continue
        </button>
      </form>
      {error && <p className="error">{error}</p>}
    </section>
  );
}

function Dashboard() {
  const [businesses, setBusinesses] = useState<Business[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ businesses: Business[] }>("/api/v1/businesses")
      .then((r) => setBusinesses(r.businesses || []))
      .catch((e) => setError(e.message));
  }, []);
  return (
    <>
      <h1>Your businesses</h1>
      {error && <p className="error">{error}</p>}
      <div className="row">
        <Link className="btn" to="/app/businesses/new">
          Create Business
        </Link>
      </div>
      {businesses.map((b) => (
        <article className="card" key={b.id}>
          <h2>{b.name}</h2>
          <Link to={`/app/b/${b.id}`}>Open workspace</Link>
        </article>
      ))}
    </>
  );
}

function StructureGuide() {
  return (
    <aside className="card">
      <h2>Business Structure Guide</h2>
      <ol>
        <li>
          <strong>Simple setup:</strong> one Business with 2–3 broad Titles such as Director, HR and Sales.
        </li>
        <li>
          <strong>Fine-grained control:</strong> one Business with specific Titles such as JHB Sales, combined with Viewable by Title(s) on each template.
        </li>
        <li>
          <strong>Total separation:</strong> create separate Businesses for isolated divisions. One login switches between them.
        </li>
      </ol>
    </aside>
  );
}

function CreateBusiness() {
  const nav = useNavigate();
  const [name, setName] = useState("");
  const [title, setTitle] = useState("Administrator");
  const [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    const titleErr = validateTitle(title);
    if (titleErr) {
      setError(titleErr);
      return;
    }
    try {
      const res = await api<{ business: Business }>("/api/v1/businesses", {
        method: "POST",
        body: JSON.stringify({ name, title: collapseSpace(title) }),
      });
      nav(`/app/b/${res.business.id}`);
    } catch (err) {
      setError((err as Error).message);
    }
  }
  return (
    <div className="grid-2">
      <section className="card">
        <h1>Create Business</h1>
        <form onSubmit={submit}>
          <div className="field">
            <label htmlFor="biz-name">Company name</label>
            <input id="biz-name" value={name} onChange={(e) => setName(e.target.value)} required />
          </div>
          <div className="field">
            <label htmlFor="biz-title">Your Title</label>
            <input id="biz-title" value={title} onChange={(e) => setTitle(e.target.value)} required />
          </div>
          <button className="btn" type="submit">
            Create Business
          </button>
        </form>
        {error && <p className="error">{error}</p>}
      </section>
      <StructureGuide />
    </div>
  );
}

function Workspace() {
  const { id } = useParams();
  const [tab, setTab] = useState("docs");
  const [business, setBusiness] = useState<Business | null>(null);
  const [member, setMember] = useState<Member | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ business: Business; member: Member }>(`/api/v1/businesses/${id}`)
      .then((r) => {
        setBusiness(r.business);
        setMember(r.member);
      })
      .catch((e) => setError(e.message));
  }, [id]);
  if (error) return <p className="error">{error}</p>;
  if (!business || !member || !id) return <p>Loading…</p>;
  return (
    <>
      <h1>{business.name}</h1>
      <p className="muted">
        {member.name} · {member.title} · {member.role}
      </p>
      <div className="row" style={{ marginBottom: 16 }}>
        {["docs", "templates", "team", "specimen", "matcher", "settings", "keys", "trash"].map((t) => (
          <button key={t} className={tab === t ? "btn" : "btn ghost"} type="button" onClick={() => setTab(t)}>
            {t}
          </button>
        ))}
      </div>
      {tab === "docs" && <PackagesPanel businessId={id} />}
      {tab === "templates" && <TemplatesPanel businessId={id} />}
      {tab === "team" && <TeamPanel businessId={id} />}
      {tab === "specimen" && <SpecimenPanel businessId={id} />}
      {tab === "matcher" && <MatcherPanel businessId={id} />}
      {tab === "settings" && <SettingsPanel business={business} />}
      {tab === "keys" && <KeysPanel businessId={id} />}
      {tab === "trash" && <TrashPanel businessId={id} />}
    </>
  );
}

function PackagesPanel({ businessId }: { businessId: string }) {
  const [packages, setPackages] = useState<Pack[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [picked, setPicked] = useState<string[]>([]);
  const [name, setName] = useState("");
  const [warning, setWarning] = useState("");
  const [error, setError] = useState("");
  async function reload() {
    const [p, t] = await Promise.all([
      api<{ packages: Pack[] }>(`/api/v1/businesses/${businessId}/packages`),
      api<{ templates: Template[] }>(`/api/v1/businesses/${businessId}/templates`),
    ]);
    setPackages(p.packages || []);
    setTemplates(t.templates || []);
  }
  useEffect(() => {
    reload().catch((e) => setError(e.message));
  }, [businessId]);
  async function draft(e: FormEvent) {
    e.preventDefault();
    try {
      const res = await api<{ package: Pack; autoSign: { warning?: string } }>(`/api/v1/businesses/${businessId}/packages`, {
        method: "POST",
        body: JSON.stringify({ name, templateIds: picked, fields: {} }),
      });
      setWarning(res.autoSign.warning || "");
      await reload();
    } catch (err) {
      setError((err as Error).message);
    }
  }
  async function send(id: string) {
    const res = await api<{ link: string }>(`/api/v1/businesses/${businessId}/packages/${id}/send`, { method: "POST", body: "{}" });
    alert(res.link);
    await reload();
  }
  return (
    <section className="card">
      <h2>Packages</h2>
      <form onSubmit={draft}>
        <div className="field">
          <label htmlFor="pkg-name">Package name</label>
          <input id="pkg-name" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <fieldset>
          <legend>Templates visible to your Title</legend>
          {templates.map((t) => (
            <label key={t.id}>
              <input
                type="checkbox"
                checked={picked.includes(t.id)}
                onChange={(e) => setPicked(e.target.checked ? [...picked, t.id] : picked.filter((x) => x !== t.id))}
              />{" "}
              {t.name}
            </label>
          ))}
        </fieldset>
        <button className="btn" type="submit">
          Draft package
        </button>
      </form>
      {warning && <p className="alert">{warning}</p>}
      {error && <p className="error">{error}</p>}
      <table className="table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Status</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {packages.map((p) => (
            <tr key={p.id}>
              <td>{p.name}</td>
              <td>{p.status}</td>
              <td>
                {p.status === "draft" && (
                  <button className="btn" type="button" onClick={() => send(p.id)}>
                    Create signing link
                  </button>
                )}
                {p.shortCode && <code>https://signing.co.za/s/{p.shortCode}</code>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

function TemplatesPanel({ businessId }: { businessId: string }) {
  const [templates, setTemplates] = useState<Template[]>([]);
  const [current, setCurrent] = useState<Template>({
    id: "",
    name: "New template",
    kind: "html",
    headerHtml: "",
    bodyHtml: "Agreement between the parties.",
    footerHtml: "Page X of Y",
    viewableByTitles: ["Administrator"],
    signingTitles: ["Administrator"],
    autoSign: true,
    expiryDays: 30,
    requireInitialsEveryPage: true,
    initialsCorner: "bottom-right",
    excludeFinalSignaturePage: true,
    fields: [
      { id: "sig", type: "signature", label: "Signature", party: "client", maxLength: 0, safeForAutoSign: false },
      { id: "ini", type: "initials", label: "Initials", party: "client", maxLength: 0, safeForAutoSign: false },
    ],
  });
  const [panel, setPanel] = useState(true);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ templates: Template[] }>(`/api/v1/businesses/${businessId}/templates`)
      .then((r) => setTemplates(r.templates || []))
      .catch((e) => setError(e.message));
  }, [businessId]);
  async function save() {
    try {
      const path = current.id
        ? `/api/v1/businesses/${businessId}/templates/${current.id}`
        : `/api/v1/businesses/${businessId}/templates`;
      const res = await api<{ template: Template }>(path, {
        method: current.id ? "PUT" : "POST",
        body: JSON.stringify(current),
      });
      setCurrent(res.template);
    } catch (err) {
      setError((err as Error).message);
    }
  }
  function addField(type: string) {
    setCurrent({
      ...current,
      fields: [
        ...current.fields,
        { id: `${type}-${current.fields.length + 1}`, type, label: type, party: "client", maxLength: 80, safeForAutoSign: type !== "multiline" },
      ],
    });
  }
  return (
    <>
      <div className="row">
        {templates.map((t) => (
          <button key={t.id} className="btn ghost" type="button" onClick={() => setCurrent(t)}>
            {t.name}
          </button>
        ))}
        <button className="btn ghost" type="button" onClick={() => setPanel((v) => !v)}>
          {panel ? "Hide settings" : "Show settings"}
        </button>
      </div>
      <div className="workspace">
        <article className="paper">
          <div className="field">
            <label htmlFor="tpl-header">Header HTML</label>
            <textarea id="tpl-header" value={current.headerHtml} onChange={(e) => setCurrent({ ...current, headerHtml: e.target.value })} />
          </div>
          <div className="field">
            <label htmlFor="tpl-body">Body HTML</label>
            <textarea id="tpl-body" value={current.bodyHtml} onChange={(e) => setCurrent({ ...current, bodyHtml: e.target.value })} />
          </div>
          <div className="field">
            <label htmlFor="tpl-footer">Footer HTML</label>
            <textarea id="tpl-footer" value={current.footerHtml} onChange={(e) => setCurrent({ ...current, footerHtml: e.target.value })} />
          </div>
          <p className="muted">A4 preview uses the same paginated PDF the client will sign.</p>
        </article>
        {panel && (
          <aside className="sidepanel">
            <h2>Template settings</h2>
            <div className="field">
              <label htmlFor="tpl-name">Name</label>
              <input id="tpl-name" value={current.name} onChange={(e) => setCurrent({ ...current, name: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor="view-titles">Viewable by Title(s)</label>
              <input
                id="view-titles"
                value={current.viewableByTitles.join(", ")}
                onChange={(e) => setCurrent({ ...current, viewableByTitles: e.target.value.split(",").map((s) => s.trim()).filter(Boolean) })}
              />
            </div>
            <div className="field">
              <label htmlFor="sign-titles">Signing Title(s)</label>
              <input
                id="sign-titles"
                value={current.signingTitles.join(", ")}
                onChange={(e) => setCurrent({ ...current, signingTitles: e.target.value.split(",").map((s) => s.trim()).filter(Boolean) })}
              />
            </div>
            <label>
              <input type="checkbox" checked={current.autoSign} onChange={(e) => setCurrent({ ...current, autoSign: e.target.checked })} /> Company Auto-Sign
            </label>
            <label>
              <input
                type="checkbox"
                checked={current.requireInitialsEveryPage}
                onChange={(e) => setCurrent({ ...current, requireInitialsEveryPage: e.target.checked })}
              />{" "}
              Require Initials on every page
            </label>
            <div className="field">
              <label htmlFor="corner">Initials corner</label>
              <select id="corner" value={current.initialsCorner} onChange={(e) => setCurrent({ ...current, initialsCorner: e.target.value })}>
                <option>bottom-right</option>
                <option>bottom-left</option>
                <option>top-right</option>
                <option>top-left</option>
              </select>
            </div>
            <label>
              <input
                type="checkbox"
                checked={current.excludeFinalSignaturePage}
                onChange={(e) => setCurrent({ ...current, excludeFinalSignaturePage: e.target.checked })}
              />{" "}
              Exclude final signature page
            </label>
            <div className="field">
              <label htmlFor="exp">Expiry days (can only shorten)</label>
              <input id="exp" type="number" min={1} max={90} value={current.expiryDays} onChange={(e) => setCurrent({ ...current, expiryDays: Number(e.target.value) })} />
            </div>
            <h3>Input blocks</h3>
            <div className="row">
              {FIELD_TYPES.map(([id, label]) => (
                <button key={id} className="btn ghost" type="button" onClick={() => addField(id)}>
                  {label}
                </button>
              ))}
            </div>
            {current.fields.map((f, i) => (
              <div key={f.id} className="card">
                <strong>{f.label}</strong>
                <label>
                  Max length
                  <input
                    type="number"
                    value={f.maxLength}
                    onChange={(e) => {
                      const fields = [...current.fields];
                      fields[i] = { ...f, maxLength: Number(e.target.value) };
                      setCurrent({ ...current, fields });
                    }}
                  />
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={f.safeForAutoSign}
                    onChange={(e) => {
                      const fields = [...current.fields];
                      fields[i] = { ...f, safeForAutoSign: e.target.checked };
                      setCurrent({ ...current, fields });
                    }}
                  />{" "}
                  Safe for Auto-Sign
                </label>
              </div>
            ))}
            <div className="card">
              <h3>AI Watchdogs</h3>
              <p className="muted">Reserved slot for later watch rules. Signing itself never uses AI.</p>
            </div>
            <button className="btn" type="button" onClick={save}>
              Save template
            </button>
            {error && <p className="error">{error}</p>}
          </aside>
        )}
      </div>
    </>
  );
}

function TeamPanel({ businessId }: { businessId: string }) {
  const [members, setMembers] = useState<Member[]>([]);
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [title, setTitle] = useState("");
  const [role, setRole] = useState("Clerk");
  const [error, setError] = useState("");
  async function reload() {
    const r = await api<{ members: Member[] }>(`/api/v1/businesses/${businessId}/members`);
    setMembers(r.members || []);
  }
  useEffect(() => {
    reload().catch((e) => setError(e.message));
  }, [businessId]);
  async function invite(e: FormEvent) {
    e.preventDefault();
    try {
      await api(`/api/v1/businesses/${businessId}/invites`, {
        method: "POST",
        body: JSON.stringify({ email, name, title, role }),
      });
      await reload();
    } catch (err) {
      setError((err as Error).message);
    }
  }
  return (
    <section className="card">
      <h2>Team</h2>
      <form onSubmit={invite}>
        <div className="grid-2">
          <div className="field">
            <label htmlFor="inv-name">Name</label>
            <input id="inv-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="inv-email">Email</label>
            <input id="inv-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </div>
          <div className="field">
            <label htmlFor="inv-title">Title</label>
            <input id="inv-title" value={title} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="inv-role">Role</label>
            <select id="inv-role" value={role} onChange={(e) => setRole(e.target.value)}>
              <option>Admin</option>
              <option>Manager</option>
              <option>Filer</option>
              <option>Clerk</option>
            </select>
          </div>
        </div>
        <button className="btn" type="submit">
          Invite member
        </button>
      </form>
      {error && <p className="error">{error}</p>}
      <table className="table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Title</th>
            <th>Role</th>
            <th>Status</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {members.map((m) => (
            <tr key={m.userId}>
              <td>{m.name}</td>
              <td>{m.title}</td>
              <td>{m.role}</td>
              <td>{m.status}</td>
              <td className="row">
                <button className="btn ghost" type="button" onClick={() => api(`/api/v1/businesses/${businessId}/members/${m.userId}/pause`, { method: "POST", body: "{}" }).then(reload).catch((e) => setError(e.message))}>
                  Pause
                </button>
                <button className="btn ghost" type="button" onClick={() => api(`/api/v1/businesses/${businessId}/members/${m.userId}/specimen/${m.specimenEnabled ? "disable" : "enable"}`, { method: "POST", body: "{}" }).then(reload).catch((e) => setError(e.message))}>
                  {m.specimenEnabled ? "Disable Specimen" : "Enable Specimen"}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

function SpecimenPanel({ businessId }: { businessId: string }) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [history, setHistory] = useState<{ version: number; action: string; createdAt: string; actorName: string }[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ versions: typeof history }>(`/api/v1/businesses/${businessId}/specimen/history`)
      .then((r) => setHistory(r.versions || []))
      .catch((e) => setError(e.message));
  }, [businessId]);
  function startDraw(e: React.PointerEvent<HTMLCanvasElement>) {
    const c = canvasRef.current;
    if (!c) return;
    const ctx = c.getContext("2d");
    if (!ctx) return;
    ctx.strokeStyle = "#112034";
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(e.nativeEvent.offsetX, e.nativeEvent.offsetY);
    const move = (ev: PointerEvent) => {
      ctx.lineTo(ev.offsetX, ev.offsetY);
      ctx.stroke();
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }
  async function save(method: "draw" | "upload", png?: string) {
    const data = png || canvasRef.current?.toDataURL("image/png") || "";
    try {
      await api(`/api/v1/businesses/${businessId}/specimen`, {
        method: "POST",
        body: JSON.stringify({ method, signaturePng: data, initialsPng: data }),
      });
      const r = await api<{ versions: typeof history }>(`/api/v1/businesses/${businessId}/specimen/history`);
      setHistory(r.versions || []);
    } catch (err) {
      setError((err as Error).message);
    }
  }
  async function onUpload(file: File) {
    const img = new Image();
    img.src = URL.createObjectURL(file);
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width;
    c.height = img.height;
    const ctx = c.getContext("2d")!;
    ctx.drawImage(img, 0, 0);
    const pixels = ctx.getImageData(0, 0, c.width, c.height);
    for (let i = 0; i < pixels.data.length; i += 4) {
      if (pixels.data[i] > 240 && pixels.data[i + 1] > 240 && pixels.data[i + 2] > 240) pixels.data[i + 3] = 0;
    }
    ctx.putImageData(pixels, 0, 0);
    await save("upload", c.toDataURL("image/png"));
  }
  return (
    <section className="card">
      <h2>Specimen</h2>
      <p>Draw on screen or upload a signature image. Typed cursive fonts are not used for a Business Specimen.</p>
      <canvas ref={canvasRef} className="canvas" width={640} height={160} onPointerDown={startDraw} />
      <div className="row">
        <button className="btn" type="button" onClick={() => save("draw")}>
          Save drawn Specimen
        </button>
        <label className="btn ghost">
          Upload image
          <input type="file" accept="image/png,image/jpeg" hidden onChange={(e) => e.target.files && onUpload(e.target.files[0])} />
        </label>
      </div>
      {error && <p className="error">{error}</p>}
      <h3>Version history</h3>
      <ul>
        {history.map((v, i) => (
          <li key={i}>
            v{v.version} · {v.action} · {v.actorName} · {v.createdAt}{" "}
            <button className="btn ghost" type="button" onClick={() => api(`/api/v1/businesses/${businessId}/specimen/swap`, { method: "POST", body: JSON.stringify({ version: v.version }) })}>
              Swap back
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function MatcherPanel({ businessId }: { businessId: string }) {
  const [view, setView] = useState<{ people: Member[]; templates: Template[]; alerts: { title: string; kind: string }[] } | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api<typeof view>(`/api/v1/businesses/${businessId}/title-matcher`)
      .then(setView)
      .catch((e) => setError(e.message));
  }, [businessId]);
  if (error) return <p className="error">{error}</p>;
  if (!view) return <p>Loading matcher…</p>;
  return (
    <div className="grid-2">
      <section className="card">
        <h2>People & Titles</h2>
        <ul>
          {view.people.map((p) => (
            <li key={p.userId}>
              {p.name} — {p.title}
            </li>
          ))}
        </ul>
      </section>
      <section className="card">
        <h2>Templates & required Titles</h2>
        {view.alerts?.length > 0 && <p className="alert">Title mismatches need attention.</p>}
        <ul>
          {view.templates.map((t) => (
            <li key={t.id}>
              {t.name}: signing {t.signingTitles.join(", ") || "—"} · viewable {t.viewableByTitles.join(", ") || "—"}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

function SettingsPanel({ business }: { business: Business }) {
  const [require2fa, setRequire2fa] = useState(business.require2faAll);
  const [expiry, setExpiry] = useState(business.defaultExpiryDays);
  const [retention, setRetention] = useState(business.retentionMonths);
  const [msg, setMsg] = useState("");
  async function save(e: FormEvent) {
    e.preventDefault();
    await api(`/api/v1/businesses/${business.id}`, {
      method: "PATCH",
      body: JSON.stringify({ ...business, require2faAll: require2fa, defaultExpiryDays: expiry, retentionMonths: retention }),
    });
    setMsg("Saved");
  }
  return (
    <div className="grid-2">
      <section className="card">
        <h2>Business settings</h2>
        <form onSubmit={save}>
          <label>
            <input type="checkbox" checked={require2fa} onChange={(e) => setRequire2fa(e.target.checked)} /> Require 2FA for all members
          </label>
          <div className="field">
            <label htmlFor="biz-exp">Default signing-link expiry (days)</label>
            <input id="biz-exp" type="number" min={1} max={90} value={expiry} onChange={(e) => setExpiry(Number(e.target.value))} />
          </div>
          <div className="field">
            <label htmlFor="ret">Deleted-document retention (months)</label>
            <input id="ret" type="number" min={1} value={retention} onChange={(e) => setRetention(Number(e.target.value))} />
          </div>
          <button className="btn" type="submit">
            Save settings
          </button>
        </form>
        {msg && <p className="ok">{msg}</p>}
      </section>
      <StructureGuide />
    </div>
  );
}

function KeysPanel({ businessId }: { businessId: string }) {
  const [secret, setSecret] = useState("");
  async function create() {
    const r = await api<{ secret: string }>(`/api/v1/businesses/${businessId}/apikeys`, {
      method: "POST",
      body: JSON.stringify({ name: "Integration", role: "Clerk" }),
    });
    setSecret(r.secret);
  }
  return (
    <section className="card">
      <h2>REST API keys</h2>
      <p>Keys are shown once and stored only as hashes. Registration stays web-only.</p>
      <button className="btn" type="button" onClick={create}>
        Create API key
      </button>
      {secret && (
        <p>
          Copy this key now: <code>{secret}</code>
        </p>
      )}
    </section>
  );
}

function TrashPanel({ businessId }: { businessId: string }) {
  const [packages, setPackages] = useState<Pack[]>([]);
  async function reload() {
    const r = await api<{ packages: Pack[] }>(`/api/v1/businesses/${businessId}/trash`);
    setPackages(r.packages || []);
  }
  useEffect(() => {
    reload().catch(() => undefined);
  }, [businessId]);
  return (
    <section className="card">
      <h2>Trash</h2>
      <ul>
        {packages.map((p) => (
          <li key={p.id}>
            {p.name}{" "}
            <button className="btn ghost" type="button" onClick={() => api(`/api/v1/businesses/${businessId}/packages/${p.id}/restore`, { method: "POST", body: "{}" }).then(reload)}>
              Restore
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function SessionsPage() {
  const [sessions, setSessions] = useState<{ id: string; deviceLabel: string; lastActive: string }[]>([]);
  useEffect(() => {
    api<{ sessions: typeof sessions }>("/api/v1/auth/sessions").then((r) => setSessions(r.sessions || []));
  }, []);
  return (
    <section className="card">
      <h1>Sessions</h1>
      <ul>
        {sessions.map((s) => (
          <li key={s.id}>
            {s.deviceLabel} · {s.lastActive}{" "}
            <button className="btn ghost" type="button" onClick={() => api(`/api/v1/auth/sessions/${s.id}`, { method: "DELETE" })}>
              Log out this device
            </button>
          </li>
        ))}
      </ul>
      <button className="btn danger" type="button" onClick={() => api("/api/v1/auth/logout-all", { method: "POST", body: "{}" })}>
        Log out all devices
      </button>
    </section>
  );
}

function SecurityPage() {
  const [secret, setSecret] = useState("");
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState<string[]>([]);
  const [error, setError] = useState("");
  async function setup() {
    const r = await api<{ secret: string }>("/api/v1/auth/2fa/setup", { method: "POST", body: "{}" });
    setSecret(r.secret);
  }
  async function confirm(e: FormEvent) {
    e.preventDefault();
    try {
      const r = await api<{ recoveryCodes: string[] }>("/api/v1/auth/2fa/confirm", { method: "POST", body: JSON.stringify({ code }) });
      setRecovery(r.recoveryCodes);
    } catch (err) {
      setError((err as Error).message);
    }
  }
  return (
    <section className="card">
      <h1>Security</h1>
      <p>2FA is required to create a Business and to hold Admin, Manager, Filer or Specimen access.</p>
      <button className="btn" type="button" onClick={setup}>
        Set up authenticator
      </button>
      {secret && <p>Secret: {secret}</p>}
      <form onSubmit={confirm}>
        <div className="field">
          <label htmlFor="confirm-2fa">Confirm code</label>
          <input id="confirm-2fa" inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} />
        </div>
        <button className="btn" type="submit">
          Enable 2FA
        </button>
      </form>
      {recovery.length > 0 && (
        <p>
          Recovery codes (shown once): {recovery.join(", ")}
        </p>
      )}
      {error && <p className="error">{error}</p>}
    </section>
  );
}

function InviteAccept() {
  const { token } = useParams();
  const [title, setTitle] = useState("");
  const [country, setCountry] = useState("+27");
  const [local, setLocal] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const nav = useNavigate();
  async function sendWA(e: FormEvent) {
    e.preventDefault();
    try {
      await api("/api/v1/auth/otp/whatsapp", { method: "POST", body: JSON.stringify({ countryCode: country, localNumber: local }) });
    } catch (err) {
      setError((err as Error).message);
    }
  }
  async function accept(e: FormEvent) {
    e.preventDefault();
    try {
      if (code) await api("/api/v1/auth/otp/whatsapp/verify", { method: "POST", body: JSON.stringify({ code }) });
      await api(`/api/v1/invites/${token}/accept`, { method: "POST", body: JSON.stringify({ title }) });
      nav("/app");
    } catch (err) {
      setError((err as Error).message);
    }
  }
  return (
    <section className="card">
      <h1>Join this business</h1>
      <p>Opening this email link confirms the invited address. Verify WhatsApp and set your Title to activate membership.</p>
      <form onSubmit={sendWA}>
        <div className="phone">
          <input aria-label="Country code" value={country} onChange={(e) => setCountry(e.target.value)} />
          <input aria-label="Local number" type="tel" value={local} onChange={(e) => setLocal(e.target.value)} />
        </div>
        <button className="btn ghost" type="submit">
          Send WhatsApp code
        </button>
      </form>
      <form onSubmit={accept}>
        <div className="field">
          <label htmlFor="inv-otp">WhatsApp code</label>
          <input id="inv-otp" inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="join-title">Title</label>
          <input id="join-title" value={title} onChange={(e) => setTitle(e.target.value)} required />
        </div>
        <button className="btn" type="submit">
          Join business
        </button>
      </form>
      {error && <p className="error">{error}</p>}
    </section>
  );
}

function SignPage() {
  const { code } = useParams();
  const [data, setData] = useState<{ package: Pack; templates: Template[]; business: { name: string } } | null>(null);
  const [error, setError] = useState("");
  const [method, setMethod] = useState<"draw" | "upload" | "typed">("draw");
  const [done, setDone] = useState(false);
  useEffect(() => {
    api<typeof data>(`/api/v1/sign/${code}`)
      .then(setData)
      .catch((e) => setError(e.message));
  }, [code]);
  async function consent() {
    await api(`/api/v1/sign/${code}/consent`, { method: "POST", body: "{}" });
  }
  async function mark(fieldId: string, kind: string) {
    await api(`/api/v1/sign/${code}/marks`, { method: "POST", body: JSON.stringify({ fieldId, kind, method }) });
  }
  async function all(kind: string) {
    await api(`/api/v1/sign/${code}/marks/all`, { method: "POST", body: JSON.stringify({ kind, method }) });
  }
  async function complete() {
    await api(`/api/v1/sign/${code}/complete`, { method: "POST", body: "{}" });
    setDone(true);
    window.parent?.postMessage({ type: "signing.completed", code }, "*");
  }
  if (error) return <p className="error">{error}</p>;
  if (!data) return <p>Loading document…</p>;
  if (done) return <section className="card"><h1>Signed — thank you</h1></section>;
  return (
    <section className="card">
      <h1>{data.business.name}</h1>
      <p>Read each page, apply initials where asked, then sign.</p>
      <button className="btn ghost" type="button" onClick={consent}>
        I agree to sign electronically
      </button>
      <div className="field">
        <label htmlFor="method">How you will sign</label>
        <select id="method" value={method} onChange={(e) => setMethod(e.target.value as typeof method)}>
          <option value="draw">Draw on screen</option>
          <option value="upload">Upload a picture</option>
          <option value="typed">Typed cursive style</option>
        </select>
      </div>
      {data.templates.flatMap((t) =>
        t.fields.map((f) => (
          <div key={f.id} className="card">
            <strong>{f.label}</strong>
            {(f.type === "signature" || f.type === "initials") && (
              <button className="btn" type="button" onClick={() => mark(f.id, f.type)}>
                Apply {f.type}
              </button>
            )}
          </div>
        )),
      )}
      <div className="row">
        <button className="btn ghost" type="button" onClick={() => all("signature")}>
          Sign all remaining
        </button>
        <button className="btn ghost" type="button" onClick={() => all("initials")}>
          Apply initials to all remaining
        </button>
        <button className="btn" type="button" onClick={complete}>
          Submit
        </button>
      </div>
    </section>
  );
}

export default function App() {
  const [user, setUser] = useState<User | null>(null);
  const [ready, setReady] = useState(false);
  useEffect(() => {
    api<{ user: User; needsVerification: boolean; pending2fa: boolean }>("/api/v1/auth/me")
      .then((r) => setUser(r.user))
      .catch(() => setUser(null))
      .finally(() => setReady(true));
  }, []);
  if (!ready) return null;
  return (
    <Shell user={user}>
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/signup" element={<Signup />} />
        <Route path="/login" element={<Login />} />
        <Route path="/verify" element={<VerifyGate />} />
        <Route path="/auth/magic/:token" element={<MagicConsume />} />
        <Route path="/invite/:token" element={<InviteAccept />} />
        <Route path="/s/:code" element={<SignPage />} />
        <Route path="/app" element={user ? <Dashboard /> : <Navigate to="/login" />} />
        <Route path="/app/businesses/new" element={user ? <CreateBusiness /> : <Navigate to="/login" />} />
        <Route path="/app/b/:id" element={user ? <Workspace /> : <Navigate to="/login" />} />
        <Route path="/app/sessions" element={user ? <SessionsPage /> : <Navigate to="/login" />} />
        <Route path="/app/security" element={user ? <SecurityPage /> : <Navigate to="/login" />} />
      </Routes>
    </Shell>
  );
}
