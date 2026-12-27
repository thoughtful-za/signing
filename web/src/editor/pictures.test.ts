import { describe, expect, it } from "vitest";
import { countPictures, pictureHtml } from "./pictures";
import { sanitizeDocumentHtml } from "../signing/sanitizeHtml";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";

describe("template pictures and limits", () => {
  it("counts stored pictures and builds a tag without a remote address", () => {
    const html = pictureHtml("abcd1234efgh5678", "");
    expect(html).toContain('data-pic="abcd1234efgh5678"');
    expect(html).not.toContain("http");
    expect(countPictures(html + html)).toBe(2);
  });

  it("keeps a stored picture on the signing page and drops a remote image", () => {
    const clean = sanitizeDocumentHtml(
      '<img src="https://tracker.example/pixel.png" alt="tracker" />' +
        '<img data-pic="abcd1234efgh5678" src="/api/v1/sign/abc123/pictures/abcd1234efgh5678" alt="Logo" width="40" data-align="center" />',
    );
    expect(clean).not.toContain("tracker.example");
    expect(clean).toContain("abcd1234efgh5678");
    expect(clean).toContain("/api/v1/sign/abc123/pictures/abcd1234efgh5678");
  });

  it("recognises page and picture limit errors", () => {
    expect(limitKindFromError("this template is 57 pages. A template can be at most 50 A4 pages.", "page_limit")).toBe("pages");
    expect(limitKindFromError("this template has 21 pictures. A template can have at most 20 pictures.", "picture_limit")).toBe("pictures");
    expect(typeof LimitPrompt).toBe("function");
  });
});
