import { useCallback, useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type RefObject } from "react";
import {
  EDITOR_SPLIT_STEP,
  clampSideWidth,
  clearStoredSideWidth,
  preferredSideWidth,
  writeStoredSideWidth,
} from "./editorSplit";

type SplitState = {
  enabled: boolean;
  width: number;
  min: number;
  max: number;
  setFromPointer: (clientX: number, startX: number, startWidth: number) => void;
  nudge: (delta: number) => void;
  setTo: (next: number) => void;
  reset: () => void;
};

export function useEditorSideSplit(
  containerRef: RefObject<HTMLElement | null>,
  enabled: boolean,
  defaultWidth: number,
): SplitState {
  const [preferred, setPreferred] = useState(() => preferredSideWidth(defaultWidth));
  const [containerWidth, setContainerWidth] = useState(0);

  useEffect(() => {
    const sync = () => setPreferred(preferredSideWidth(defaultWidth));
    window.addEventListener("storage", sync);
    window.addEventListener("sg-editor-side-width", sync);
    return () => {
      window.removeEventListener("storage", sync);
      window.removeEventListener("sg-editor-side-width", sync);
    };
  }, [defaultWidth]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const measure = () => setContainerWidth(el.getBoundingClientRect().width);
    measure();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    window.addEventListener("resize", measure);
    return () => {
      ro?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [containerRef, enabled]);

  const measured = containerWidth || preferred + 640;
  const width = clampSideWidth(preferred, measured);
  const min = clampSideWidth(0, measured);
  const max = clampSideWidth(10000, measured);

  const commit = useCallback((next: number) => {
    const clamped = clampSideWidth(next, containerRef.current?.getBoundingClientRect().width || containerWidth || next + 640);
    setPreferred(clamped);
    writeStoredSideWidth(clamped);
    window.dispatchEvent(new Event("sg-editor-side-width"));
  }, [containerRef, containerWidth]);

  const setFromPointer = useCallback((clientX: number, startX: number, startWidth: number) => {
    commit(startWidth + (startX - clientX));
  }, [commit]);

  const nudge = useCallback((delta: number) => {
    commit(width + delta);
  }, [commit, width]);

  const reset = useCallback(() => {
    clearStoredSideWidth();
    setPreferred(defaultWidth);
    window.dispatchEvent(new Event("sg-editor-side-width"));
  }, [defaultWidth]);

  return { enabled, width, min, max, setFromPointer, nudge, setTo: commit, reset };
}

export function editorSplitStyle(width: number): CSSProperties {
  return { ["--sg-editor-side-width" as string]: width + "px" };
}

export function EditorSplit({
  width,
  min,
  max,
  onPointerDrag,
  onNudge,
  onSet,
  onReset,
}: {
  width: number;
  min: number;
  max: number;
  onPointerDrag: (clientX: number, startX: number, startWidth: number) => void;
  onNudge: (delta: number) => void;
  onSet: (next: number) => void;
  onReset: () => void;
}) {
  const drag = useRef<{ startX: number; startWidth: number } | null>(null);

  const stopDrag = () => {
    drag.current = null;
    document.body.classList.remove("sg-split-dragging");
  };

  const onPointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    drag.current = { startX: e.clientX, startWidth: width };
    document.body.classList.add("sg-split-dragging");
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const onPointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    e.preventDefault();
    onPointerDrag(e.clientX, drag.current.startX, drag.current.startWidth);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? EDITOR_SPLIT_STEP * 3 : EDITOR_SPLIT_STEP;
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      onNudge(step);
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      onNudge(-step);
    } else if (e.key === "Home") {
      e.preventDefault();
      onSet(min);
    } else if (e.key === "End") {
      e.preventDefault();
      onSet(max);
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onReset();
    }
  };

  return (
    <div
      className="sg-split"
      role="separator"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label="Resize document and settings. Use arrow keys to change the width. Double-click to restore the default."
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={width}
      aria-valuetext={width + " pixels"}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={stopDrag}
      onPointerCancel={stopDrag}
      onLostPointerCapture={stopDrag}
      onDoubleClick={(e) => {
        e.preventDefault();
        onReset();
      }}
      onKeyDown={onKeyDown}
    />
  );
}

export function useEditorExpandedFlag(): boolean {
  const [expanded, setExpanded] = useState(() => typeof document !== "undefined" && document.body.classList.contains("sg-editor-expanded"));
  useEffect(() => {
    const sync = () => setExpanded(document.body.classList.contains("sg-editor-expanded"));
    sync();
    const mo = new MutationObserver(sync);
    mo.observe(document.body, { attributes: true, attributeFilter: ["class"] });
    return () => mo.disconnect();
  }, []);
  return expanded;
}

export function useSideBySideSplit(minWidth: number): boolean {
  const [wide, setWide] = useState(() => typeof window !== "undefined" && window.matchMedia("(min-width: " + minWidth + "px)").matches);
  useEffect(() => {
    const mq = window.matchMedia("(min-width: " + minWidth + "px)");
    const sync = () => setWide(mq.matches);
    sync();
    if (mq.addEventListener) mq.addEventListener("change", sync);
    else mq.addListener(sync);
    return () => {
      if (mq.removeEventListener) mq.removeEventListener("change", sync);
      else mq.removeListener(sync);
    };
  }, [minWidth]);
  return wide;
}

export { EDITOR_SPLIT_HANDLE } from "./editorSplit";
