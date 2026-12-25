import { describe, expect, it } from "vitest";
import { alertCase, joinNames, templateTitles } from "./titleAlerts";
import { Member } from "./types";
import { validateTitle } from "./validate";

const person = (name: string, title: string, specimenEnabled: boolean, status = "active"): Member => ({
  businessId: "b1",
  userId: name,
  name,
  title,
  role: "Clerk",
  status,
  specimenEnabled,
});

describe("alertCase", () => {
  const team = [person("Eric Yin", "Managing Director", false), person("Sipho Dlamini", "Clerk Desk", true)];

  it("says Specimen off when the API sends that reason", () => {
    expect(alertCase({ title: "Managing Director", kind: "signing", reason: "specimen_off" }, team)).toBe("specimen_off");
  });

  it("works out Specimen off for older alerts without a reason", () => {
    expect(alertCase({ title: "Managing Director", kind: "signing" }, team)).toBe("specimen_off");
  });

  it("says nobody holds the title when no active member has it", () => {
    expect(alertCase({ title: "Finance Director", kind: "signing" }, team)).toBe("no_holder");
    expect(alertCase({ title: "Managing Director", kind: "signing" }, [person("Eric Yin", "Managing Director", false, "paused")])).toBe("no_holder");
  });

  it("keeps viewer alerts separate", () => {
    expect(alertCase({ title: "Clerk Desk", kind: "viewer" }, team)).toBe("viewer");
  });
});

describe("templateTitles", () => {
  it("lists titles templates use, without duplicates", () => {
    expect(
      templateTitles([
        { signingTitles: ["Managing Director"], viewableByTitles: ["HR Manager", "Managing Director"] },
        { signingTitles: null, viewableByTitles: null },
      ]),
    ).toEqual(["HR Manager", "Managing Director"]);
  });
});

describe("joinNames", () => {
  it("joins names in plain English", () => {
    expect(joinNames(["A"])).toBe("A");
    expect(joinNames(["A", "B"])).toBe("A and B");
    expect(joinNames(["A", "B", "C"])).toBe("A, B and C");
  });
});

describe("job title validation matches the backend", () => {
  it("accepts normal titles and rejects bad ones", () => {
    expect(validateTitle("  Managing   Director ")).toBeNull();
    expect(validateTitle("HR 2")).not.toBeNull();
    expect(validateTitle("A")).not.toBeNull();
  });
});
