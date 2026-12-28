import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";

type Alert = { id: string; summary: string; packageName: string };

export function SecurityAlertsBanner({ businessId, actorRole }: { businessId: string; actorRole: string }) {
  const [alerts, setAlerts] = useState<Alert[]>([]);
  useEffect(() => {
    if (actorRole !== "Admin" && actorRole !== "Manager") return;
    api<{ alerts: Alert[] }>(`/api/v1/businesses/${businessId}/security/alerts?open=1`)
      .then((r) => setAlerts(r.alerts || []))
      .catch(() => undefined);
  }, [businessId, actorRole]);
  if (alerts.length === 0) return null;
  return (
    <div className="sa-notice sa-notice-error" role="status" style={{ marginBottom: 16 }}>
      <div style={{ minWidth: 0 }}>
      <strong>Security has {alerts.length === 1 ? "an open alert" : `${alerts.length} open alerts`}.</strong>
      <ul>
        {alerts.slice(0, 5).map((a) => (
          <li key={a.id}>
            <Link to={`/app/alerts/${encodeURIComponent(a.id)}`} style={{ color: "inherit", textDecoration: "underline" }}>
              {a.packageName}: {a.summary}
            </Link>
          </li>
        ))}
      </ul>
      </div>
    </div>
  );
}
