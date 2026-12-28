import { Link } from "react-router-dom";
import { StatusBadge } from "../components/AppUI";
import { PackLike, packageDetailPath, packageStatus, sortForList } from "./packageStatus";
import "./PackageDetail.css";

type Row = PackLike & { updatedAt?: string; createdAt?: string };

export function sortPackagesForList<T extends Row>(list: T[]): T[] {
  return sortForList(list);
}

export function WaitingForCompanyBanner({ businessId, packages }: { businessId: string; packages: Row[] }) {
  const waiting = packages.filter((p) => packageStatus(p).waitingForCompany);
  if (waiting.length === 0) return null;
  return (
    <div className="sa-notice sa-notice-warn cs-waiting-banner" role="status">
      <div style={{ flex: 1 }}>
        <strong>
          {waiting.length === 1
            ? "1 package is waiting for the business signature."
            : waiting.length + " packages are waiting for the business signature."}
        </strong>{" "}
        The client has finished. Open each one, read what they completed, then sign for the business.
        <ul className="cs-waiting-list">
          {waiting.map((p) => (
            <li key={p.id}>
              <Link to={packageDetailPath(businessId, p.id)}>{p.name}</Link>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

export function PackageNameLink({ businessId, pkg }: { businessId: string; pkg: Row }) {
  return (
    <Link className="cs-pkg-link" to={packageDetailPath(businessId, pkg.id)}>
      <strong>{pkg.name}</strong>
    </Link>
  );
}

export function PackageStatusCell({ pkg }: { pkg: Row }) {
  const st = packageStatus(pkg);
  return <StatusBadge tone={st.tone}>{st.label}</StatusBadge>;
}

export function PackageOpenAction({ businessId, pkg }: { businessId: string; pkg: Row }) {
  const st = packageStatus(pkg);
  return (
    <Link
      className={"sa-btn sa-btn-sm " + (st.waitingForCompany ? "sa-btn-primary" : "sa-btn-secondary")}
      to={packageDetailPath(businessId, pkg.id)}
    >
      {st.waitingForCompany ? "Review and sign" : "Open"}
    </Link>
  );
}

export function packageRowClass(pkg: Row): string | undefined {
  return packageStatus(pkg).waitingForCompany ? "cs-row-waiting" : undefined;
}
