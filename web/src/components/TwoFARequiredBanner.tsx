import { useEffect, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { isOtherPerson2FA, TWO_FA_REQUIRED_EVENT, TwoFARequiredDetail } from "../api";

/**
 * Shown anywhere in the signed-in app when the API answers 2fa_required.
 * Listens for the event sent by api() so every screen gets the same explanation.
 */
export function TwoFARequiredBanner() {
  const location = useLocation();
  const [detail, setDetail] = useState<TwoFARequiredDetail | null>(null);

  useEffect(() => {
    const onRequired = (e: Event) => {
      const d = (e as CustomEvent<TwoFARequiredDetail>).detail;
      if (d) setDetail(d);
    };
    window.addEventListener(TWO_FA_REQUIRED_EVENT, onRequired);
    return () => window.removeEventListener(TWO_FA_REQUIRED_EVENT, onRequired);
  }, []);

  // Clear the notice when the user moves to another page.
  useEffect(() => {
    setDetail(null);
  }, [location.pathname, location.search]);

  if (!detail) return null;
  // Create Business already shows its own full 2FA gate.
  if (location.pathname === "/app/businesses/new") return null;

  const here = location.pathname + location.search;
  const onSecurity = location.pathname === "/app/security";
  const other = isOtherPerson2FA(detail.message);
  const invite = location.pathname.startsWith("/invite/");

  return (
    <div className="sa-notice sa-notice-warn sa-2fa-required" role="alert">
      <div>
        {other ? (
          <>
            <strong>This person needs to turn on 2FA first.</strong>{" "}
            The change was not saved because the team member does not have two-factor
            authentication (2FA) turned on yet. Ask them to sign in, open their Security page,
            and turn on 2FA. Then try again.
          </>
        ) : (
          <>
            <strong>You need to turn on 2FA first.</strong>{" "}
            {invite
              ? "This invitation gives you a role that needs two-factor authentication (2FA). "
              : "This action needs two-factor authentication (2FA) on your account. "}
            It takes under 2 minutes: install a free authenticator app on your phone, scan the QR
            code on the Security page, and type the 6 numbers it shows.
            {!onSecurity && (
              <div className="sa-row" style={{ marginTop: 10 }}>
                <Link
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  to={`/app/security?next=${encodeURIComponent(here)}`}
                >
                  Set up 2FA and come back
                </Link>
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}
