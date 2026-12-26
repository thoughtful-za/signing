import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const src = __dirname;
const read = (p: string) => readFileSync(join(src, p), "utf8");

describe("Material 3 canonical layouts", () => {
  const m3Css = read("styles/m3-layouts.css");
  const toolkit = read("styles/toolkit.css");

  it("defines M3 window size class tokens and 16px Compact / 24px Medium+ margins", () => {
    expect(toolkit).toMatch(/--signing-container:\s*1280px/);
    expect(toolkit).toMatch(/--signing-gutter:\s*24px/);
    expect(toolkit).toMatch(/--m3-pane-gap:\s*24px/);
    expect(toolkit).toMatch(/--m3-supporting-pane-width:\s*360px/);
    expect(toolkit).toMatch(/@media\s*\(max-width:\s*599px\)[\s\S]*--signing-gutter:\s*16px/);
  });

  it("defines all three M3 canonical layout primitives", () => {
    expect(m3Css).toContain(".sg-m3-list-detail");
    expect(m3Css).toContain(".sg-m3-supporting-pane");
    expect(m3Css).toContain(".sg-m3-feed");
    expect(m3Css).toContain(".sg-m3-pane");
    expect(m3Css).toContain(".sg-m3-pane-paper");
  });

  it("uses M3 Window Size Class breakpoints (600px Medium, 840px Expanded, 1200px Large)", () => {
    expect(m3Css).toMatch(/@media\s*\(min-width:\s*600px\)/);
    expect(m3Css).toMatch(/@media\s*\(min-width:\s*840px\)/);
    expect(m3Css).toMatch(/@media\s*\(min-width:\s*1200px\)/);
    expect(m3Css).toMatch(/@media\s*\(max-width:\s*839px\)/);
  });

  it("wires canonical layouts across key SPA pages", () => {
    expect(read("pages/DashboardPage.tsx")).toContain("sg-m3-supporting-pane");
    expect(read("pages/DashboardPage.tsx")).toContain("sg-m3-feed");
    expect(read("pages/ClientsPanel.tsx")).toContain("sg-m3-list-detail");
    expect(read("pages/TemplatePreviewPage.tsx")).toContain("tp-m3-layout");
    expect(read("pages/ProfilePage.tsx")).toContain("sg-m3-supporting-pane");
    expect(read("pages/SessionsPage.tsx")).toContain("sg-m3-supporting-pane");
  });
});
