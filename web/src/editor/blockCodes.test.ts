import { describe, expect, it } from "vitest";
import { blockCodesInHtml, missingBlockCodeWarnings } from "./blockCodes";

describe("block codes", () => {
  it("finds the codes the PDF renderer recognises", () => {
    const ids = blockCodesInHtml('<p>{{emp_name}} [[ emp_no ]] {{ emp name }} {{a:b}} <span data-field="ghost"></span></p><script>{{hidden}}</script>').map((h) => h.id);
    expect(ids).toEqual(["emp_name", "emp_no", "ghost"]);
  });
  it("warns only about codes without a block", () => {
    expect(missingBlockCodeWarnings({ headerHtml: "", bodyHtml: "<p>{{emp_name}}</p>", footerHtml: "" }, ["emp_name"])).toEqual([]);
    const w = missingBlockCodeWarnings({ headerHtml: "", bodyHtml: "<p>{{emp_name}}</p>", footerHtml: "" }, []);
    expect(w).toHaveLength(1);
    expect(w[0]).toContain("The text of this template uses {{emp_name}}, but the template has no block with that name. Add the block or remove the code.");
    expect(w.join("")).not.toContain("\u2014");
  });
});
