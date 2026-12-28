/** Click and keyboard helpers for yellow field blocks in the template editor. */

export const CHIP_SELECTED_CLASS = "is-selected";

export function chipFromTarget(target: EventTarget | null): HTMLElement | null {
  if (!target || !(target instanceof Element)) return null;
  const chip = target.closest(".sg-chip");
  if (!(chip instanceof HTMLElement)) return null;
  if (chip.classList.contains("sg-chip-sample")) return null;
  // Header and footer blocks are lifted onto the page sheet, outside their band.
  if (!chip.closest(".sg-editable") && !chip.hasAttribute("data-sg-lift")) return null;
  return chip;
}

export function fieldIdOfChip(chip: HTMLElement): string {
  return (chip.getAttribute("data-sg-chip") || "").trim();
}

export function chipAriaLabel(chip: HTMLElement): string {
  const label = (chip.querySelector(".sg-chip-label")?.textContent || "").trim();
  const party = (chip.querySelector(".sg-chip-party")?.textContent || "").trim();
  const name = label || fieldIdOfChip(chip) || "block";
  return party ? name + ", " + party + ". Press Enter to open this block's settings." : name + ". Press Enter to open this block's settings.";
}

/** Make a yellow block selectable by click and keyboard. Editor-only attributes. */
export function prepareChipForSelect(chip: HTMLElement): void {
  chip.setAttribute("tabindex", "0");
  chip.setAttribute("role", "button");
  chip.setAttribute("aria-label", chipAriaLabel(chip));
  if (!chip.hasAttribute("aria-pressed")) chip.setAttribute("aria-pressed", "false");
}

export function markChipSelected(root: ParentNode, chip: HTMLElement | null): void {
  for (const el of Array.from(root.querySelectorAll<HTMLElement>(".sg-chip." + CHIP_SELECTED_CLASS))) {
    el.classList.remove(CHIP_SELECTED_CLASS);
    el.setAttribute("aria-pressed", "false");
  }
  if (!chip) return;
  chip.classList.add(CHIP_SELECTED_CLASS);
  chip.setAttribute("aria-pressed", "true");
}

export function chipsInEditor(root: ParentNode): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(".sg-editable .sg-chip")).filter(
    (chip) => !chip.classList.contains("sg-chip-sample"),
  );
}
