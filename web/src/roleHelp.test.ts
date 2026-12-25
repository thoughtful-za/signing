import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { ROLE_DESCRIPTIONS } from "./types";

const ROLES = ["Admin", "Manager", "Filer", "Clerk"];
const root = resolve(__dirname, "../..");
const read = (p: string) => readFileSync(resolve(root, p), "utf8");

describe("short role lines", () => {
  it("cover all four roles with a non-empty line that names the role", () => {
    expect(Object.keys(ROLE_DESCRIPTIONS).sort()).toEqual([...ROLES].sort());
    for (const role of ROLES) {
      const line = ROLE_DESCRIPTIONS[role];
      expect(line.trim().length).toBeGreaterThan(20);
      expect(line.startsWith(role + ":")).toBe(true);
      expect(line).not.toContain("\u2014");
    }
  });

  it("do not repeat the old claim that a Manager manages team members", () => {
    expect(ROLE_DESCRIPTIONS.Manager).not.toMatch(/team members/i);
  });
});

describe("role pickers link to the roles help page", () => {
  const help = read("web/src/components/RoleHelp.tsx");

  it("opens /help/roles in a new tab", () => {
    expect(help).toContain('ROLES_HELP_PATH = "/help/roles"');
    expect(help).toContain('target="_blank"');
    expect(help).toContain("What can each role do?");
  });

  it("is used on the Team invite and the Edit role pop-up, and once on the new API key form", () => {
    const team = read("web/src/pages/WorkspacePanelsB.tsx");
    const keys = read("web/src/pages/KeysPanel.tsx");
    expect(team.match(/<RoleHelp /g)?.length).toBe(2);
    expect(keys.match(/<RoleHelp /g)?.length).toBe(1);
    expect(team).not.toContain("ROLE_DESCRIPTIONS[role]");
  });

  it("has a help page that explains all four roles", () => {
    const page = read("site/help/roles");
    for (const role of ROLES) expect(page).toContain('id="role-' + role.toLowerCase() + '"');
    expect(page).toContain('<link rel="canonical" href="https://signing.co.za/help/roles">');
    expect(page).toContain('href="/help/enable-2fa"');
    expect(page).not.toContain("\u2014");
  });
});
