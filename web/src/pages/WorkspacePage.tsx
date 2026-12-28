import { useEffect, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { GuideBanner, StatusBadge } from "../components/AppUI";
import { SecurityAlertsBanner } from "../components/SecurityAlertsBanner";
import { PageErrorBoundary } from "../components/PageErrorBoundary";
import { Business, Member } from "../types";
import { ClientsPanel } from "./ClientsPanel";
import { PackagesPanel, TemplatesPanel } from "./WorkspacePanelsA";
import { confirmLeaveTemplateEditor } from "./TemplatesPanel";
import {
  KeysPanel,
  MatcherPanel,
  SettingsPanel,
  SpecimenPanel,
  TeamPanel,
  TrashPanel,
} from "./WorkspacePanelsB";

const TABS = [
  { id: "docs", label: "Packages" },
  { id: "clients", label: "Clients" },
  { id: "templates", label: "Templates" },
  { id: "team", label: "Team" },
  { id: "specimen", label: "Specimen" },
  { id: "matcher", label: "Title Matcher" },
  { id: "settings", label: "Settings" },
  { id: "keys", label: "API Keys" },
  { id: "trash", label: "Trash" },
] as const;

type TabId = (typeof TABS)[number]["id"];

function isTabId(val: string | null): val is TabId {
  return TABS.some((t) => t.id === val);
}

export function WorkspacePage() {
  const { id } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const paramTab = searchParams.get("tab");
  const tab: TabId = isTabId(paramTab) ? paramTab : "docs";

  const [business, setBusiness] = useState<Business | null>(null);
  const [member, setMember] = useState<Member | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  function selectTab(next: TabId) {
    if (tab === "templates" && !confirmLeaveTemplateEditor()) return;
    setSearchParams(next === "docs" ? {} : { tab: next }, { replace: true });
  }

  useEffect(() => {
    if (!id) return;
    setLoading(true);
    setError("");
    api<{ business: Business; member: Member }>(`/api/v1/businesses/${id}`)
      .then((r) => {
        setBusiness(r.business);
        setMember(r.member);
      })
      .catch((e) => setError((e as Error).message || "Could not load this business workspace."))
      .finally(() => setLoading(false));
  }, [id]);

  if (error) {
    return (
      <div className="sa-notice sa-notice-error" role="alert">
        <div>
          <strong>Could not open workspace.</strong> {error}
          <div style={{ marginTop: 10 }}>
            <Link className="sa-btn sa-btn-secondary sa-btn-sm" to="/app">
              Back to Dashboard
            </Link>
          </div>
        </div>
      </div>
    );
  }

  if (loading || !business || !member || !id) {
    return (
      <section className="sa-card">
        <p className="sa-card-sub" style={{ marginBottom: 0 }} aria-live="polite">
          Loading workspace…
        </p>
      </section>
    );
  }

  return (
    <>
      <GuideBanner
        title={business.name}
        description={`You are signed in as ${member.name} (${member.title}). Use the tabs below to build templates, send signing packages, or manage your team.`}
        role="watchdog-inspecting"
        badge={
          <div className="sa-row">
            <StatusBadge tone="info">{member.role}</StatusBadge>
            {business.require2faAll && <StatusBadge tone="signed">2FA required for all</StatusBadge>}
          </div>
        }
      />

      <SecurityAlertsBanner businessId={id} actorRole={member.role} />

      <div className="sa-tabs" role="tablist" aria-label="Workspace sections" data-sg-role={member.role}>
        {TABS.map((t) => (
          <button
            key={t.id}
            role="tab"
            type="button"
            aria-selected={tab === t.id} data-sg-control={`ws.tab.${t.id}`}
            className="sa-tab"
            onClick={() => selectTab(t.id)}
          >
            {t.label}
          </button>
        ))}
      </div>

      <div role="tabpanel">
        <PageErrorBoundary resetKey={`${id}:${tab}`}>
        {tab === "docs" && (
          <PackagesPanel businessId={id} onGoTemplates={() => selectTab("templates")} />
        )}
        {tab === "clients" && <ClientsPanel businessId={id} actorRole={member.role} actorUserId={member.userId} />}
        {tab === "templates" && <TemplatesPanel businessId={id} actorRole={member.role} />}
        {tab === "team" && (
          <TeamPanel
            businessId={id}
            actorRole={member.role}
            actorUserId={member.userId}
            require2faAll={business.require2faAll}
            onSelfRoleChanged={() => window.location.reload()}
          />
        )}
        {tab === "specimen" && <SpecimenPanel businessId={id} />}
        {tab === "matcher" && <MatcherPanel businessId={id} onGoTemplates={() => selectTab("templates")} />}
        {tab === "settings" && <SettingsPanel business={business} actorRole={member.role} onSaved={setBusiness} />}
        {tab === "keys" && <KeysPanel businessId={id} />}
        {tab === "trash" && <TrashPanel businessId={id} />}
        </PageErrorBoundary>
      </div>
    </>
  );
}
