import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// Every signed-in page must use the one shared page container, so the left and right
// edges of the header, the page body and the footer line up (Eric, 25 Dec 2026:
// "page width not match other page", "sessions page too").

const src = __dirname;
const read = (p: string) => readFileSync(join(src, p), "utf8");

function ruleBody(css: string, selector: string): string {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = css.match(new RegExp(escaped + "\\s*\\{([^}]*)\\}"));
  if (!m) throw new Error("missing rule " + selector);
  return m[1];
}

const SIGNED_IN_PAGES = [
  "pages/DashboardPage.tsx",
  "pages/CreateBusinessPage.tsx",
  "pages/WorkspacePage.tsx",
  "pages/WorkspacePanelsA.tsx",
  "pages/WorkspacePanelsB.tsx",
  "pages/KeysPanel.tsx",
  "pages/SpecimenPanel.tsx",
  "pages/ProfilePage.tsx",
  "pages/SecurityPage.tsx",
  "pages/SessionsPage.tsx",
];

describe("signed-in pages share one container width", () => {
  const app = read("App.tsx");
  const shell = read("components/AppShell.tsx");
  const shellCss = read("components/AppShell.css");
  const footerCss = read("components/BrandFooter.css");
  const tokens = read("styles/toolkit.css");

  it("defines one shared container width and gutter", () => {
    expect(tokens).toMatch(/--signing-container:\s*\d+px/);
    expect(tokens).toMatch(/--signing-gutter:\s*\d+px/);
  });

  it("sizes the signed-in main area from the shared container and gutter", () => {
    const main = ruleBody(shellCss, ".sa-main");
    expect(main).toMatch(/max-width:\s*var\(--signing-container\)/);
    expect(main).toMatch(/padding:[^;]*var\(--signing-gutter\)/);
    expect(main).toMatch(/margin:\s*0 auto/);
  });

  it("sizes the header from the same shared container and gutter", () => {
    const header = ruleBody(tokens, ".sh-header-inner");
    expect(header).toMatch(/max-width:\s*var\(--signing-container\)/);
    expect(header).toMatch(/padding:[^;]*var\(--signing-gutter\)/);
  });

  it("sizes the footer from the same shared container and gutter", () => {
    const footer = ruleBody(footerCss, ".sf-footer-inner");
    expect(footer).toMatch(/max-width:\s*var\(--signing-container/);
    expect(footer).toMatch(/var\(--signing-gutter/);
  });

  it("never puts a signed-in route (/app...) in the narrow container", () => {
    const m = app.match(/const isNarrow =([\s\S]*?);\n/);
    expect(m, "isNarrow decision not found in App.tsx").toBeTruthy();
    expect(m![1]).not.toMatch(/\/app/);
    expect(shell).toMatch(/narrow \? "sa-main-narrow" : ""/);
  });

  it("does not let any signed-in page opt into a narrower container", () => {
    for (const file of SIGNED_IN_PAGES) {
      expect(read(file), file).not.toMatch(/sa-main-narrow|sa-main-wide|maxWidth/);
    }
  });

  it("keeps the account pages' inner limits from changing the container", () => {
    const account = shellCss.match(/\.sa-main-account[^{]*\{[^}]*\}/g) || [];
    expect(account.length).toBeGreaterThan(0);
    for (const rule of account) {
      expect(rule).not.toMatch(/^\.sa-main-account\s*\{/);
    }
  });
});
