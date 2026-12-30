import { createElement, isValidElement, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { Dispatch, HTMLAttributes, ReactNode, SetStateAction } from "react";
import "./Hint.css";

const PREFIX = "signing.hint.closed.";
const RESTORE = "signing:restore-hints";
const memory = new Set<string>();

type Listener = (text: string) => void;
const updates = new Set<Listener>();

/** Same as useState for message text, but repeated messages restart their hint timer. */
export function useHintState<S>(initial: S | (() => S)): [S, Dispatch<SetStateAction<S>>] {
  const [value, setValue] = useState<S>(initial);
  const current = useRef(value);
  current.current = value;
  const setter = useRef<Dispatch<SetStateAction<S>> | null>(null);
  if (!setter.current) {
    setter.current = (next) => {
      const prev = current.current;
      const resolved = typeof next === "function" ? (next as (p: S) => S)(prev) : next;
      current.current = resolved;
      setValue(resolved);
      if (typeof resolved === "string" && resolved) {
        for (const listener of Array.from(updates)) listener(resolved);
      }
    };
  }
  return [value, setter.current];
}

export function hintDuration(text: string, fixed = false): number {
  const words = text.trim() ? text.trim().split(/\s+/).length : 0;
  const reading = Math.ceil(words / 12) * 1000;
  return Math.max(4000, fixed ? 8000 : 6000, reading);
}

function closedBefore(id: string): boolean {
  if (memory.has(id)) return true;
  try {
    return localStorage.getItem(PREFIX + id) === "1";
  } catch {
    return false;
  }
}

function remember(id: string) {
  memory.add(id);
  try {
    localStorage.setItem(PREFIX + id, "1");
  } catch {
    // Keep it closed for this visit if storage is unavailable.
  }
}

/** Show fixed hints again in this browser. */
export function restoreHints() {
  memory.clear();
  try {
    const keys: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k && (k.startsWith(PREFIX) || k === "signing_fill_window_tip_dismissed")) keys.push(k);
    }
    for (const k of keys) localStorage.removeItem(k);
  } catch {
    // Storage may be blocked.
  }
  window.dispatchEvent(new Event(RESTORE));
}

function signature(node: ReactNode): string {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(signature).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) return signature(node.props.children);
  return "";
}

type Transient = { dismiss: () => void };
const transients = new Set<Transient>();

type Props = Omit<HTMLAttributes<HTMLElement>, "role"> & {
  as?: "p" | "div" | "span";
  /** Stable id for always-on guidance. Closing it is remembered in this browser. */
  fixed?: string;
  /** Keep errors and ongoing work visible exactly as before. */
  persistent?: boolean;
  onDismiss?: () => void;
  children?: ReactNode;
};

export default function Hint({
  as = "div",
  fixed,
  persistent = false,
  onDismiss,
  className = "",
  style,
  children,
  ...rest
}: Props) {
  const text = signature(children);
  const [closed, setClosed] = useState(() => (fixed ? closedBefore(fixed) : false));
  const [fading, setFading] = useState(false);
  const [cycle, setCycle] = useState(0);
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [shown, setShown] = useState(true);
  const ref = useRef<HTMLElement | null>(null);
  const contentRef = useRef<HTMLSpanElement>(null);
  const remaining = useRef(0);
  const lastText = useRef(text);
  const dismissRef = useRef(onDismiss);
  dismissRef.current = onDismiss;
  const textRef = useRef(text);
  textRef.current = text;
  const enabled = !persistent;
  const empty = !text.trim() && !fixed;

  const restart = () => {
    setClosed(false);
    setFading(false);
    remaining.current = 0;
    setCycle((c) => c + 1);
  };

  useLayoutEffect(() => {
    if (lastText.current === text) return;
    lastText.current = text;
    if (!fixed && enabled) restart();
  }, [text, fixed, enabled]);

  useEffect(() => {
    if (fixed || !enabled) return;
    const onUpdate = (next: string) => {
      if (next === textRef.current) restart();
    };
    updates.add(onUpdate);
    return () => {
      updates.delete(onUpdate);
    };
  }, [fixed, enabled]);

  const finishRef = useRef<() => void>(() => {});
  finishRef.current = () => {
    setClosed(true);
    setFading(false);
    setHovered(false);
    setFocused(false);
    if (fixed) remember(fixed);
    dismissRef.current?.();
  };

  useEffect(() => {
    if (!fixed) return;
    const onRestore = () => {
      restart();
    };
    window.addEventListener(RESTORE, onRestore);
    return () => window.removeEventListener(RESTORE, onRestore);
  }, [fixed]);

  // A new transient message replaces the transient message already on screen.
  useEffect(() => {
    if (fixed || !enabled || closed || empty) return;
    const me: Transient = { dismiss: () => finishRef.current() };
    for (const other of Array.from(transients)) {
      if (other !== me) {
        transients.delete(other);
        other.dismiss();
      }
    }
    transients.add(me);
    return () => {
      transients.delete(me);
    };
  }, [fixed, enabled, cycle, empty, closed]);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => setShown(getComputedStyle(el).display !== "none" && el.getClientRects().length > 0);
    check();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(check);
    ro.observe(el);
    return () => ro.disconnect();
  }, [closed, enabled, cycle]);

  useLayoutEffect(() => {
    if (!enabled) return;
    remaining.current = hintDuration(contentRef.current?.textContent || textRef.current, Boolean(fixed));
  }, [cycle, fixed, enabled]);

  const paused = hovered || focused || !shown;

  useEffect(() => {
    if (closed || !enabled || paused || fading || empty) return;
    if (!remaining.current) {
      remaining.current = hintDuration(contentRef.current?.textContent || textRef.current, Boolean(fixed));
    }
    const started = Date.now();
    const timer = window.setTimeout(() => {
      remaining.current = 0;
      setFading(true);
    }, remaining.current);
    return () => {
      window.clearTimeout(timer);
      if (remaining.current > 0) {
        remaining.current = Math.max(1, remaining.current - (Date.now() - started));
      }
    };
  }, [closed, enabled, paused, fading, cycle, empty, fixed]);

  useEffect(() => {
    if (!fading || closed) return;
    if (paused) {
      // The user returned while it was fading: keep it until they leave.
      remaining.current = 1500;
      setFading(false);
      return;
    }
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const timer = window.setTimeout(() => finishRef.current(), reduced ? 0 : 350);
    return () => window.clearTimeout(timer);
  }, [fading, closed, paused]);

  if (persistent) {
    return createElement(as, { ...rest, ref, className, style }, children);
  }
  if (closed || empty) return null;

  const Tag = as;
  return (
    <Tag
      {...rest}
      ref={ref as never}
      className={(className + " sk-hint" + (!/(sa-notice|da-notice|sh-alert|sg-phone-note|sg-fill-tip)/.test(className) ? " sk-hint-plain" : "") + (fixed ? " sk-hint-fixed" : "") + (fading ? " is-fading" : "")).trim()}
      style={style}
      role="status"
      aria-live="polite"
      data-hint={fixed || "transient"}
      onPointerEnter={(e) => {
        rest.onPointerEnter?.(e);
        if (e.pointerType !== "touch") setHovered(true);
      }}
      onPointerLeave={(e) => {
        rest.onPointerLeave?.(e);
        if (e.pointerType !== "touch") setHovered(false);
      }}
      onFocus={(e) => {
        rest.onFocus?.(e);
        setFocused(true);
      }}
      onBlur={(e) => {
        rest.onBlur?.(e);
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setFocused(false);
      }}
    >
      <span className="sk-hint-content" ref={contentRef}>{children}</span>
      <button
        type="button"
        className="sk-hint-close"
        aria-label="Close hint"
        title="Close hint"
        onMouseDown={(e) => e.preventDefault()}
        onClick={(e) => {
          e.preventDefault();
          e.stopPropagation();
          finishRef.current();
        }}
      >
        <span aria-hidden="true">×</span>
      </button>
    </Tag>
  );
}
