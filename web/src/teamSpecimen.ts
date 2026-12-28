// What the Specimen column on the Team tab shows for one member.
//
// A Specimen is used on documents only when an Admin has enabled it
// (member.specimenEnabled) and a signature picture is saved: sealing the
// business signature fails when the signature image is missing. Initials are
// added when saved, but a Specimen without initials cannot add them. So the
// green tick means enabled, with both a signature and initials saved.
// Anything else is said in words, never with a tick.

export type SpecimenColumnState =
  | "ready"
  | "enabled_nothing"
  | "enabled_no_signature"
  | "enabled_no_initials"
  | "not_enabled"
  | "none";

export type SpecimenColumnMember = {
  specimenEnabled?: boolean;
  specimenSignatureSaved?: boolean;
  specimenInitialsSaved?: boolean;
};

export function specimenColumnState(m: SpecimenColumnMember): SpecimenColumnState {
  const sig = m.specimenSignatureSaved === true;
  const ini = m.specimenInitialsSaved === true;
  if (m.specimenEnabled === true) {
    if (sig && ini) return "ready";
    if (!sig && !ini) return "enabled_nothing";
    if (!sig) return "enabled_no_signature";
    return "enabled_no_initials";
  }
  return sig || ini ? "not_enabled" : "none";
}

export const SPECIMEN_COLUMN_TEXT: Record<Exclude<SpecimenColumnState, "ready">, string> = {
  enabled_nothing: "Enabled, nothing saved",
  enabled_no_signature: "Enabled, no signature saved",
  enabled_no_initials: "Enabled, no initials saved",
  not_enabled: "Not enabled",
  none: "None yet",
};

export const SPECIMEN_READY_TEXT = "Specimen enabled";
