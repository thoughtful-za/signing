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
    expect(limitKindFromError("this business already has 100 active templates. Archive a template before adding another.", "template_limit")).toBe("templates");
    expect(limitKindFromError("this business already has 100 members, including pending invitations.", "member_limit")).toBe("members");
    expect(limitKindFromError("you already belong to 10 businesses.", "business_limit")).toBe("businesses");
    expect(limitKindFromError("this business already has 10 active API keys.", "api_key_limit")).toBe("api_keys");
    expect(limitKindFromError("a package can include at most 10 agreements.", "package_template_limit")).toBe("package_templates");
    expect(limitKindFromError("this business has used its 100 AI requests for today.", "ai_limit")).toBe("ai");
    expect(typeof LimitPrompt).toBe("function");
  });
});
