import { describe, expect, it } from "vitest";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

const repo = join(__dirname, "..", "..");
const helpHtml = join(repo, "site", "help.html");
const helpMd = join(repo, "web", "public", "help.md");
const llms = join(repo, "web", "public", "llms.txt");
const shots = join(repo, "site", "help", "shots");

const SHOTS = [
  "signup.png",
  "workspace-overview.png",
  "templates-list.png",
  "template-editor.png",
  "packages-new.png",
  "clients.png",
  "specimen.png",
  "client-sign.png",
];

describe("User Guide files stay in place", () => {
  it("has the human User Guide, the Markdown User Guide, and llms.txt", () => {
    expect(existsSync(helpHtml)).toBe(true);
    expect(existsSync(helpMd)).toBe(true);
    expect(existsSync(llms)).toBe(true);
  });

  it("references every screenshot and each file exists", () => {
    const html = readFileSync(helpHtml, "utf8");
    const md = readFileSync(helpMd, "utf8");
    for (const name of SHOTS) {
      expect(html).toContain("help/shots/" + name);
      expect(md).toContain("https://signing.co.za/help/shots/" + name);
      expect(existsSync(join(shots, name))).toBe(true);
    }
  });

  it("uses no em dashes and names the User Guide and API Reference", () => {
    const html = readFileSync(helpHtml, "utf8");
    const md = readFileSync(helpMd, "utf8");
    const index = readFileSync(llms, "utf8");
    for (const text of [html, md, index]) expect(text).not.toContain("\u2014");
    expect(html).toContain("User Guide");
    expect(md).toContain("User Guide");
    expect(index).toContain("https://signing.co.za/help.md");
    expect(index).toContain("API Reference");
  });

  it("links Features from the User Guide header and footer", () => {
    const html = readFileSync(helpHtml, "utf8");
    expect(html).toContain('href="/features"');
  });

  it("describes creating a block from Insert block in the editor", () => {
    const html = readFileSync(helpHtml, "utf8");
    const md = readFileSync(helpMd, "utf8");
    for (const text of [html, md]) {
      expect(text).toContain("Create a new block");
      expect(text).toContain("Insert block");
      expect(text).toContain("Fill the window");
      expect(text).not.toContain("\u2014");
      expect(text).not.toMatch(/Part 1|Part 2/);
    }
  });
});
