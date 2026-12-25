import { describe, expect, it } from "vitest";
import { SPECIMEN_COLUMN_TEXT, specimenColumnState } from "./teamSpecimen";

describe("specimenColumnState", () => {
  it("ticks only when enabled with signature and initials saved", () => {
    expect(specimenColumnState({ specimenEnabled: true, specimenSignatureSaved: true, specimenInitialsSaved: true })).toBe("ready");
  });
  it("says enabled but incomplete without a tick", () => {
    expect(specimenColumnState({ specimenEnabled: true, specimenSignatureSaved: false, specimenInitialsSaved: false })).toBe("enabled_nothing");
    expect(specimenColumnState({ specimenEnabled: true, specimenSignatureSaved: true, specimenInitialsSaved: false })).toBe("enabled_no_initials");
    expect(specimenColumnState({ specimenEnabled: true, specimenSignatureSaved: false, specimenInitialsSaved: true })).toBe("enabled_no_signature");
  });
  it("says not enabled when something is saved but it is off", () => {
    expect(specimenColumnState({ specimenEnabled: false, specimenSignatureSaved: true, specimenInitialsSaved: true })).toBe("not_enabled");
    expect(specimenColumnState({ specimenEnabled: false, specimenSignatureSaved: true, specimenInitialsSaved: false })).toBe("not_enabled");
    expect(specimenColumnState({ specimenEnabled: false, specimenSignatureSaved: false, specimenInitialsSaved: true })).toBe("not_enabled");
  });
  it("says none yet when nothing is saved and it is off", () => {
    expect(specimenColumnState({ specimenEnabled: false, specimenSignatureSaved: false, specimenInitialsSaved: false })).toBe("none");
    expect(specimenColumnState({})).toBe("none");
  });
  it("uses plain words", () => {
    expect(SPECIMEN_COLUMN_TEXT.not_enabled).toBe("Not enabled");
    expect(SPECIMEN_COLUMN_TEXT.none).toBe("None yet");
    for (const v of Object.values(SPECIMEN_COLUMN_TEXT)) expect(v).not.toContain("\u2014");
  });
});
