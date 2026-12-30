import type { Business, Template } from "../types";

export function PublicHandleIcon({ path }: { path?: string }) {
  if (!path) return null;
  const label = "Public: signing.co.za/doc/" + path;
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className="sg-public-handle-icon"
      style={{ display: "inline-flex", alignItems: "center", verticalAlign: "middle", marginLeft: 6, flexShrink: 0, lineHeight: 0 }}
    >
      <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
        <circle cx="12" cy="12" r="10" />
        <path d="M2 12h20M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
      </svg>
    </span>
  );
}

export function BusinessPublicIcon({ business }: { business?: Pick<Business, "handle"> | null }) {
  return <PublicHandleIcon path={business?.handle?.trim() || undefined} />;
}

export function templateIsPublic(t: Template, businessHandle: string): boolean {
  return Boolean(businessHandle && t.handle && t.publicProfile && t.publishState !== "draft" && !(t as Template & { archived?: boolean }).archived);
}

// Native select options can only contain text.
export function businessOptionText(b: Pick<Business, "name" | "handle">): string {
  return b.handle ? b.name + " 🌐" : b.name;
}

export function businessOptionTitle(b: Pick<Business, "handle">): string | undefined {
  return b.handle ? "Public: signing.co.za/doc/" + b.handle : undefined;
}
