/** Remembered width of the template editor settings column. */

export const EDITOR_SIDE_WIDTH_KEY = "signing_editor_side_width";
export const EDITOR_SIDE_DEFAULT = 340;
export const EDITOR_SIDE_DEFAULT_NORMAL = 360;
export const EDITOR_SIDE_MIN = 240;
export const EDITOR_MAIN_MIN = 280;
export const EDITOR_SPLIT_HANDLE = 12;
export const EDITOR_SPLIT_STEP = 16;

export function clampSideWidth(
  wanted: number,
  containerWidth: number,
  minSide = EDITOR_SIDE_MIN,
  minMain = EDITOR_MAIN_MIN,
  handle = EDITOR_SPLIT_HANDLE,
): number {
  const available = Math.max(0, containerWidth - handle);
  if (available <= 0) return minSide;
  const sideFloor = Math.min(minSide, Math.max(160, Math.floor(available * 0.34)));
  const mainFloor = Math.min(minMain, Math.max(160, Math.floor(available * 0.42)));
  const maxSide = Math.max(sideFloor, available - mainFloor);
  const target = Number.isFinite(wanted) ? wanted : EDITOR_SIDE_DEFAULT;
  return Math.round(Math.min(maxSide, Math.max(sideFloor, target)));
}

export function readStoredSideWidth(): number | null {
  try {
    const raw = localStorage.getItem(EDITOR_SIDE_WIDTH_KEY);
    if (raw == null || raw === "") return null;
    const n = Number(raw);
    return Number.isFinite(n) ? n : null;
  } catch {
    return null;
  }
}

export function writeStoredSideWidth(width: number): void {
  try {
    localStorage.setItem(EDITOR_SIDE_WIDTH_KEY, String(Math.round(width)));
  } catch {
    // Storage blocked: keep the width for this visit only.
  }
}

export function clearStoredSideWidth(): void {
  try {
    localStorage.removeItem(EDITOR_SIDE_WIDTH_KEY);
  } catch {
    // Ignore blocked storage.
  }
}

export function preferredSideWidth(fallback: number): number {
  return readStoredSideWidth() ?? fallback;
}
