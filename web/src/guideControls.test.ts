import { describe, expect, it } from "vitest";
import fs from "node:fs";
import path from "node:path";

function walkTsx(dir: string): string[] {
  const out: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walkTsx(full));
    else if (entry.name.endsWith(".tsx")) out.push(full);
  }
  return out;
}

describe("Registered guide controls", () => {
  it("every control in backend ControlRegistry exists in web/src JSX", () => {
    const guideGo = fs.readFileSync(path.resolve(__dirname, "../../backend/internal/ask/guide.go"), "utf8");
    const regBlock = guideGo.match(/var ControlRegistry = map\[string\]ControlSpec\{([\s\S]*?)\n\}/);
    expect(regBlock).not.toBeNull();
    const ids = [...regBlock![1].matchAll(/"([a-z0-9_.]+)":\s*\{ID:/g)].map((m) => m[1]);
    expect(ids.length).toBeGreaterThan(40);

    const allJsx = walkTsx(path.resolve(__dirname))
      .map((f) => fs.readFileSync(f, "utf8"))
      .join("\n");

    const missing: string[] = [];
    for (const id of ids) {
      if (id.startsWith("ws.tab.")) {
        if (!allJsx.includes("ws.tab.") || !allJsx.includes('"' + id.slice("ws.tab.".length) + '"')) {
          missing.push(id);
        }
        continue;
      }
      if (!allJsx.includes('"' + id + '"')) {
        missing.push(id);
      }
    }
    expect(missing).toEqual([]);
  });
});
