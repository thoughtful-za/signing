/** @vitest-environment jsdom */
import { describe, expect, it } from "vitest";
import { loadSource, serializeRoot } from "./sourceHtml";
import {
  CHIP_SELECTED_CLASS,
  chipFromTarget,
  fieldIdOfChip,
  markChipSelected,
} from "./chipSelect";

const fields = [
  { id: "emp_name", label: "Employee name", party: "client", type: "fullname", partyLabel: "Client" },
  { id: "emp_phone", label: "Phone", party: "client", type: "phone", partyLabel: "Client" },
];

function mount(html: string) {
  const host = document.createElement("div");
  host.className = "sg-editable";
  host.setAttribute("contenteditable", "true");
  document.body.appendChild(host);
  const { fragment, model } = loadSource(document, html, fields);
  host.replaceChildren(fragment);
  return { host, model };
}

describe("yellow field block selection", () => {
  it("lets a click on a yellow block find that block", () => {
    const { host } = mount('<p>Hello {{emp_name}} there</p>');
    const chip = host.querySelector(".sg-chip") as HTMLElement;
    const label = chip.querySelector(".sg-chip-label") as HTMLElement;
    expect(chipFromTarget(label)).toBe(chip);
    expect(fieldIdOfChip(chip)).toBe("emp_name");
    host.remove();
  });

  it("makes each yellow block keyboard reachable without changing saved HTML", () => {
    const source = '<p>Hello {{emp_name}} there</p>';
    const { host, model } = mount(source);
    const chip = host.querySelector(".sg-chip") as HTMLElement;
    expect(chip.getAttribute("tabindex")).toBe("0");
    expect(chip.getAttribute("role")).toBe("button");
    expect(chip.getAttribute("contenteditable")).toBe("false");
    expect(serializeRoot(host, model)).toBe(source);
    host.remove();
  });

  it("selects the clicked yellow block so its settings can open", () => {
    const { host } = mount('<p>{{emp_name}}</p><p>{{emp_phone}}</p>');
    const chips = Array.from(host.querySelectorAll<HTMLElement>(".sg-chip"));
    expect(chips).toHaveLength(2);
    markChipSelected(host, chips[0]);
    expect(chips[0].classList.contains(CHIP_SELECTED_CLASS)).toBe(true);
    expect(chips[1].classList.contains(CHIP_SELECTED_CLASS)).toBe(false);
    markChipSelected(host, chips[1]);
    expect(chips[0].classList.contains(CHIP_SELECTED_CLASS)).toBe(false);
    expect(chips[1].classList.contains(CHIP_SELECTED_CLASS)).toBe(true);
    markChipSelected(host, null);
    expect(host.querySelector("." + CHIP_SELECTED_CLASS)).toBeNull();
    host.remove();
  });

  it("ignores sample chips in the Insert block menu", () => {
    const sample = document.createElement("span");
    sample.className = "sg-chip sg-chip-sample";
    sample.innerHTML = '<span class="sg-chip-label">Employee name</span>';
    document.body.appendChild(sample);
    expect(chipFromTarget(sample.querySelector(".sg-chip-label"))).toBeNull();
    sample.remove();
  });
});
