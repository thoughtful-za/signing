import { describe, expect, it } from "vitest";
import { auditLabel, blockerHelp, packageDetailPath, packageStatus, sortForList } from "./packageStatus";

describe("packageStatus", () => {
  it("marks a client-finished package as waiting for the business", () => {
    const s = packageStatus({ id: "1", name: "A", status: "pending_review", clientCompletedAt: "2026-12-25T08:00:00Z" });
    expect(s.waitingForCompany).toBe(true);
    expect(s.label).toBe("Client finished, waiting for business signature");
  });
  it("does not treat half-signed as finished", () => {
    const s = packageStatus({ id: "1", name: "A", status: "half-signed" });
    expect(s.waitingForCompany).toBe(false);
    expect(s.label).toBe("Client started, not finished yet");
  });
  it("treats half-signed with a recorded completion as waiting", () => {
    const s = packageStatus({ id: "1", name: "A", status: "half-signed", clientCompletedAt: "2026-12-25T08:00:00Z" });
    expect(s.waitingForCompany).toBe(true);
  });
  it("uses plain words for the other states", () => {
    expect(packageStatus({ id: "1", name: "A", status: "draft" }).label).toBe("Draft, not sent yet");
    expect(packageStatus({ id: "1", name: "A", status: "sent" }).label).toBe("Sent, waiting for the client");
    expect(packageStatus({ id: "1", name: "A", status: "signed" }).label).toBe("Signed by everyone");
    expect(packageStatus({ id: "1", name: "A", status: "declined" }).label).toBe("Declined by the business");
  });
  it("puts waiting packages first", () => {
    const list = [
      { id: "a", name: "a", status: "sent", updatedAt: "2026-12-25T10:00:00Z" },
      { id: "b", name: "b", status: "pending_review", clientCompletedAt: "2026-12-24T10:00:00Z", updatedAt: "2026-12-24T10:00:00Z" },
    ];
    expect(sortForList(list).map((p) => p.id)).toEqual(["b", "a"]);
  });
  it("builds the detail path", () => {
    expect(packageDetailPath("b1", "p1")).toBe("/app/b/b1/packages/p1");
  });
  it("links each blocker to a next step", () => {
    expect(blockerHelp({ code: "no_2fa", message: "" }, "b1", { role: "Clerk", name: "x" }).href).toBe("/app/security");
    expect(blockerHelp({ code: "specimen_not_saved", message: "" }, "b1", { role: "Clerk", name: "x" }).href).toBe("/app/b/b1?tab=specimen");
    expect(blockerHelp({ code: "specimen_not_enabled", message: "" }, "b1", { role: "Admin", name: "x" }).href).toBe("/app/b/b1?tab=team");
  });
  it("labels audit actions", () => {
    expect(auditLabel("countersigned")).toBe("Signed for the business");
    expect(auditLabel("viewed", "client")).toBe("Opened signing link");
    expect(auditLabel("viewed", "member")).toBe("Opened in the dashboard");
    expect(auditLabel("viewed_dashboard", "member")).toBe("Opened in the dashboard");
    expect(auditLabel("resent")).toBe("Resent signing link");
  });
  it("never uses an em dash in visible labels", () => {
    for (const s of ["draft", "sent", "half-signed", "pending_review", "signed", "declined"]) {
      expect(packageStatus({ id: "1", name: "A", status: s }).label).not.toContain("\u2014");
    }
  });
});
