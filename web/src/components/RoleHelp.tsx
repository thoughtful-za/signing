import { ROLE_DESCRIPTIONS } from "../types";

export const ROLES_HELP_PATH = "/help/roles";

/**
 * One short line describing the selected role, followed by a link to the
 * roles help page. The link opens in a new tab so anything already typed
 * on this screen stays where it is.
 */
export function RoleHelp({ role, id }: { role: string; id: string }) {
  const text = ROLE_DESCRIPTIONS[role] || "";
  return (
    <p className="sa-hint sa-hint-below sa-role-help" id={id}>
      <span className="sa-role-help-text" aria-live="polite">
        {text}
      </span>{" "}
      <a href={ROLES_HELP_PATH} target="_blank" rel="noopener noreferrer">
        What can each role do?
        <span className="sr-only"> (opens in a new tab)</span>
      </a>
    </p>
  );
}
