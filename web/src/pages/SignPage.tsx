import { FormEvent, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useParams } from "react-router-dom";
import { ApiError, api, resolveApiUrl } from "../api";
import { AgreementDownloads } from "../components/AgreementDownloads";
import { RoleIllustration, StatusBadge } from "../components/AppUI";
import { BrandFooter } from "../components/BrandFooter";
import { BrandHeader } from "../components/BrandHeader";
import { focusSoon } from "../formFocus";
import { MarkCaptureDialog } from "../signing/MarkCaptureDialog";
import { FieldSaveState, SignFieldControl } from "../signing/SignFieldControl";
import {
  classifyOpenError,
  computeSigningChecklist,
  isClientMarkField,
  isCompanyParty,
  validateSignField,
} from "../signing/fieldValidation";
import { PreparedSlot, prepareDocumentHtml, renderStaticDocumentHtml, renderScreenFooterHtml } from "../signing/sanitizeHtml";
import {
  LinkFailureKind,
  MarkKind,
  MarkMethod,
  SignAppliedMark,
  SignDocument,
  SignField,
  SignFieldValue,
  SignPayload,
  normalizeSignPayload,
} from "../signing/types";
import {
  DATE_SAVE_DELAY_MS,
  clearPendingDate,
  dateReadyToSave,
  readPendingDate,
  takeDateKeyboardEdit,
  writePendingDate,
} from "../signing/dateSave";
import "../components/AppShell.css";
import "./SignPage.css";

function detectEmbedMode(): boolean {
  if (typeof window === "undefined") return false;
  try {
    if (window.self !== window.top) return true;
  } catch {
    return true;
  }
  return new URLSearchParams(window.location.search).get("embed") === "1";
}

function formatDateSAST(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  try {
    return new Intl.DateTimeFormat("en-ZA", {
      timeZone: "Africa/Johannesburg",
      day: "numeric",
      month: "long",
      year: "numeric",
    }).format(d);
  } catch {
    return d.toISOString().slice(0, 10);
  }
}

function previewStorageKey(code: string, fieldId: string): string {
  return "signing_mark_preview:" + code + ":" + fieldId;
}

function loadCachedPreview(code: string, fieldId: string): string | undefined {
  if (typeof window === "undefined") return undefined;
  try {
    const v = window.sessionStorage.getItem(previewStorageKey(code, fieldId));
    return v && v.startsWith("data:image/png;base64,") ? v : undefined;
  } catch {
    return undefined;
  }
}

function findFieldIn(pl: SignPayload, fieldId: string): SignField | null {
  for (const doc of pl.documents) {
    for (const f of doc.fields) {
      if (f.id === fieldId) return f;
    }
  }
  return null;
}

function saveCachedPreview(code: string, fieldId: string, png: string) {
  if (typeof window === "undefined" || !png) return;
  try {
    window.sessionStorage.setItem(previewStorageKey(code, fieldId), png);
  } catch {
    // ignore storage quota errors
  }
}

function isCompletedStatus(status?: string): boolean {
  const s = (status || "").toLowerCase();
  return s === "signed" || s === "completed" || s === "pending_review";
}

function isTerminalBlockedStatus(status?: string): "declined" | "deleted" | null {
  const s = (status || "").toLowerCase();
  if (s === "declined") return "declined";
  if (s === "cancelled" || s === "voided") return "deleted";
  return null;
}

export function SignPage() {
  const { code = "" } = useParams();
  const isEmbed = useMemo(() => detectEmbedMode(), []);

  // Core data & loading states
  const [loading, setLoading] = useState(true);
  const [payload, setPayload] = useState<SignPayload | null>(null);
  const [failure, setFailure] = useState<{
    kind: LinkFailureKind;
    title: string;
    detail: string;
  } | null>(null);

  // PIN state (kept only in memory; never put in URL, storage or console)
  const [pinInput, setPinInput] = useState("");
  const [pinVisible, setPinVisible] = useState(false);
  const [pinError, setPinError] = useState("");
  const [pinSubmitting, setPinSubmitting] = useState(false);
  const activePinRef = useRef("");
  const pinInputRef = useRef<HTMLInputElement | null>(null);

  // Interactive signing state
  const [values, setValues] = useState<Record<string, SignFieldValue>>({});
  const [marks, setMarks] = useState<SignAppliedMark[]>([]);
  const [consented, setConsented] = useState(false);
  const [consentSaving, setConsentSaving] = useState(false);
  const [consentError, setConsentError] = useState("");
  const [fieldSaveState, setFieldSaveState] = useState<Record<string, FieldSaveState>>({});
  const [fieldSaveError, setFieldSaveError] = useState<Record<string, string>>({});

  // Mark capture dialog state
  const [captureTarget, setCaptureTarget] = useState<{
    field: SignField | null;
    kind: MarkKind;
    applyAllAfter?: boolean;
  } | null>(null);
  const [markSaving, setMarkSaving] = useState(false);
  const [markDialogError, setMarkDialogError] = useState("");
  const [bulkSavingKind, setBulkSavingKind] = useState<MarkKind | null>(null);
  const [lastMarkByKind, setLastMarkByKind] = useState<
    Partial<Record<MarkKind, { method: MarkMethod; imagePng: string }>>
  >({});

  // PDF open state
  const [pdfOpening, setPdfOpening] = useState(false);
  const [pdfError, setPdfError] = useState("");

  // Submit & guidance state
  const [forceShowErrors, setForceShowErrors] = useState(false);
  const [submitBanner, setSubmitBanner] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const submitErrorRef = useRef<HTMLDivElement | null>(null);
  const submitLockRef = useRef(false);
  const savedValuesRef = useRef<Record<string, string>>({});
  // Latest value typed in each field, updated at once (state can lag a render).
  const latestValuesRef = useRef<Record<string, string>>({});
  // One save chain per field, so saves reach the server in the order they were made.
  const saveChainRef = useRef<Record<string, Promise<unknown>>>({});
  const dateTimersRef = useRef<Record<string, number>>({});
  const payloadRef = useRef<SignPayload | null>(null);
  const signedDoneRef = useRef(false);
  // Dates the signer changed on this page (auto-filled dates they never touched are not included).
  const editedDatesRef = useRef<Set<string>>(new Set());
  const [justCompleted, setJustCompleted] = useState(false);

  const pinHeaders = useCallback((): Record<string, string> => {
    const headers: Record<string, string> = {};
    if (activePinRef.current) {
      headers["X-Signing-PIN"] = activePinRef.current;
    }
    return headers;
  }, []);

  const loadDocument = useCallback(
    async (enteredPin?: string) => {
      if (!code) {
        setFailure({
          kind: "invalid",
          title: "We could not find this signing link",
          detail: "The link is missing its signing code. Ask the sender to share the full link.",
        });
        setLoading(false);
        return;
      }

      const headers: Record<string, string> = {};
      const pinToUse = enteredPin !== undefined ? enteredPin : activePinRef.current;
      if (pinToUse) {
        headers["X-Signing-PIN"] = pinToUse;
      }

      try {
        const raw = await api<unknown>("/api/v1/sign/" + encodeURIComponent(code), { headers });
        const norm = normalizeSignPayload(raw);

        // Hydrate any cached mark preview PNGs for marks confirmed by the server
        const hydratedMarks = norm.marks.map((m) => ({
          ...m,
          imagePng: m.imagePng || loadCachedPreview(code, m.fieldId),
        }));

        // Remember latest known mark PNG per kind so "Apply to all remaining" works after refresh
        const nextLast: Partial<Record<MarkKind, { method: MarkMethod; imagePng: string }>> = {};
        for (const m of hydratedMarks) {
          if (m.imagePng) {
            nextLast[m.kind] = { method: m.method, imagePng: m.imagePng };
          }
        }

        // Default autoFillSigningDate fields to today (SAST) only if empty and client-editable
        const mergedValues: Record<string, SignFieldValue> = { ...norm.values };
        const todayStr = new Date().toLocaleDateString("en-CA", {
          timeZone: "Africa/Johannesburg",
        });
        for (const doc of norm.documents) {
          for (const f of doc.fields) {
            if (
              f.type === "date" &&
              f.autoFillSigningDate &&
              !isCompanyParty(f.party) &&
              !mergedValues[f.id]?.value
            ) {
              mergedValues[f.id] = { value: todayStr };
            }
          }
        }

        if (pinToUse) {
          activePinRef.current = pinToUse;
        }
        const initialSaved: Record<string, string> = {};
        const initialStates: Record<string, "idle" | "saving" | "saved" | "error"> = {};
        for (const [fid, fv] of Object.entries(norm.values || {})) {
          const v = fv?.value ?? "";
          initialSaved[fid] = v;
          if (v.trim() !== "") {
            initialStates[fid] = "saved";
          }
        }
        savedValuesRef.current = initialSaved;

        // A date changed just before the page was closed or reloaded may not have
        // reached the server. If this tab kept it, put it back and save it again.
        const restoreIds: string[] = [];
        const openForSigning = norm.package.status === "sent" || norm.package.status === "half-signed";
        if (openForSigning && code) {
          for (const doc of norm.documents) {
            for (const f of doc.fields) {
              if (f.type !== "date" || isCompanyParty(f.party) || mergedValues[f.id]?.locked) continue;
              const pending = readPendingDate(code, f.id);
              if (pending === null) continue;
              const serverVal = norm.values[f.id]?.value ?? "";
              if (pending === serverVal || !dateReadyToSave(f, pending)) {
                clearPendingDate(code, f.id);
                continue;
              }
              mergedValues[f.id] = { ...(mergedValues[f.id] || {}), value: pending };
              restoreIds.push(f.id);
              editedDatesRef.current.add(f.id);
            }
          }
        }
        const latest: Record<string, string> = {};
        for (const [fid, fv] of Object.entries(mergedValues)) latest[fid] = fv?.value ?? "";
        latestValuesRef.current = latest;
        payloadRef.current = norm;
        signedDoneRef.current = !openForSigning;
        setFieldSaveState(initialStates);
        setPayload(norm);
        if (restoreIds.length > 0) {
          window.setTimeout(() => {
            for (const fid of restoreIds) {
              const f = findFieldIn(norm, fid);
              if (f) void handleCommitValue(f, latestValuesRef.current[fid] ?? "");
            }
          }, 0);
        }
        setValues(mergedValues);
        setMarks(hydratedMarks);
        setLastMarkByKind(nextLast);
        setConsented(Boolean(norm.package.consented));
        setFailure(null);
        setPinError("");
      } catch (err) {
        const status = err instanceof ApiError ? err.status : 0;
        const msg = err instanceof Error ? err.message : "Could not load document.";
        const errCode = err instanceof ApiError ? err.code : undefined;
        const classified = classifyOpenError(status, msg, errCode);

        if (classified.kind === "pin_required" && enteredPin) {
          setPinError("That PIN did not match. Check the PIN from the sender and try again.");
          focusSoon(() => pinInputRef.current);
        }
        setFailure(classified);
        if (classified.kind === "pin_required" && !enteredPin) {
          focusSoon(() => pinInputRef.current);
        }
      } finally {
        setLoading(false);
        setPinSubmitting(false);
      }
    },
    [code],
  );

  useEffect(() => {
    setLoading(true);
    loadDocument();
  }, [loadDocument]);

  // Document title
  useEffect(() => {
    if (!payload) return;
    document.title = payload.package.name + " | Signing.co.za";
  }, [payload]);

  async function handlePinSubmit(e: FormEvent) {
    e.preventDefault();
    if (pinSubmitting) return;
    const trimmed = pinInput.trim();
    if (!trimmed) {
      setPinError("Enter the PIN from the sender to open this document.");
      focusSoon(() => pinInputRef.current);
      return;
    }
    setPinError("");
    setPinSubmitting(true);
    await loadDocument(trimmed);
  }

  async function handleOpenPdf() {
    if (pdfOpening || !code) return;
    setPdfError("");
    setPdfOpening(true);
    try {
      const res = await fetch(
        resolveApiUrl("/api/v1/sign/" + encodeURIComponent(code) + "/document.pdf"),
        {
          method: "GET",
          headers: pinHeaders(),
          credentials: "include",
        },
      );
      if (!res.ok) {
        throw new Error("We could not open the PDF right now. You can still read the full agreement on this page.");
      }
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const pdfKind = res.headers.get("X-Signing-Pdf-Kind") || "";
      const win = window.open(url, "_blank", "noopener,noreferrer");
      if (!win) {
        const a = document.createElement("a");
        a.href = url;
        const base = (payload?.package.name || "agreement").replace(/[^A-Za-z0-9._-]+/g, "-");
        a.download =
          pdfKind === "waiting"
            ? base + "-not-final-waiting-for-company-signature.pdf"
            : (payload?.package.status === "signed" ? "signed-" : "") + base + ".pdf";
        document.body.appendChild(a);
        a.click();
        a.remove();
      }
      window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (err) {
      setPdfError(err instanceof Error ? err.message : "Could not open the PDF.");
    } finally {
      setPdfOpening(false);
    }
  }

  function handleChangeValue(fieldId: string, val: string) {
    latestValuesRef.current[fieldId] = val;
    setValues((prev) => ({
      ...prev,
      [fieldId]: { ...(prev[fieldId] || {}), value: val },
    }));
    if (savedValuesRef.current[fieldId] !== val) {
      setFieldSaveState((prev) => (prev[fieldId] && prev[fieldId] !== "idle" ? { ...prev, [fieldId]: "idle" } : prev));
    }
    setFieldSaveError((prev) => (prev[fieldId] ? { ...prev, [fieldId]: "" } : prev));
    setSubmitBanner("");
    const field = payloadRef.current ? findFieldIn(payloadRef.current, fieldId) : null;
    if (field && field.type === "date") {
      editedDatesRef.current.add(fieldId);
      // Keep a complete date in this tab until the server confirms it, so a
      // close or reload straight after the change does not lose it.
      if (code && dateReadyToSave(field, val) && val.trim() !== "" && savedValuesRef.current[fieldId] !== val) {
        writePendingDate(code, fieldId, val);
      } else if (code && savedValuesRef.current[fieldId] === val) {
        clearPendingDate(code, fieldId);
      }
      // Only keyboard typing uses the short timer. A change made with the
      // calendar or a phone picker can be a month arrow or a wheel still
      // moving, so it waits until the signer leaves the box, submits, or the
      // page is closed or hidden. The complete value is already kept in this
      // tab above, so none of those can lose it.
      if (takeDateKeyboardEdit(fieldId)) {
        scheduleDateSave(field);
      } else {
        cancelDateTimer(fieldId);
      }
    }
  }

  function scheduleDateSave(field: SignField) {
    cancelDateTimer(field.id);
    dateTimersRef.current[field.id] = window.setTimeout(() => {
      delete dateTimersRef.current[field.id];
      const val = latestValuesRef.current[field.id] ?? "";
      if (!dateReadyToSave(field, val)) return;
      if ((savedValuesRef.current[field.id] ?? "") === val) return;
      void handleCommitValue(field, val);
    }, DATE_SAVE_DELAY_MS);
  }

  function cancelDateTimer(fieldId: string) {
    const t = dateTimersRef.current[fieldId];
    if (t) {
      window.clearTimeout(t);
      delete dateTimersRef.current[fieldId];
    }
  }

  // Saves run one at a time per field, in the order they were asked for, so an
  // older value can never land on the server after a newer one.
  function handleCommitValue(field: SignField, val: string): Promise<boolean> {
    if (field.type === "date") cancelDateTimer(field.id);
    const prev = saveChainRef.current[field.id] || Promise.resolve();
    const run = () => commitValueNow(field, val);
    const next = prev.then(run, run);
    saveChainRef.current[field.id] = next.then(
      () => undefined,
      () => undefined,
    );
    return next;
  }

  async function commitValueNow(field: SignField, val: string): Promise<boolean> {
    const current = () => latestValuesRef.current[field.id] ?? val;
    if (field.type === "date" && val.trim() !== "" && !dateReadyToSave(field, val)) {
      // Half-typed (for example year 0002) or invalid: wait for a complete date.
      return false;
    }
    const err = validateSignField(field, val);
    if (err) {
      setFieldSaveState((prev) => ({ ...prev, [field.id]: "idle" }));
      return false;
    }
    if (savedValuesRef.current[field.id] === val && val.trim() !== "") {
      if (current() === val) {
        setFieldSaveState((prev) => ({ ...prev, [field.id]: "saved" }));
      }
      return true;
    }
    // A newer value is already typed in this field: skip this older one.
    if (current() !== val) {
      return true;
    }
    setFieldSaveState((prev) => ({ ...prev, [field.id]: "saving" }));
    setFieldSaveError((prev) => ({ ...prev, [field.id]: "" }));
    try {
      await api("/api/v1/sign/" + encodeURIComponent(code) + "/fields", {
        method: "POST",
        headers: pinHeaders(),
        body: JSON.stringify({ fieldId: field.id, value: val }),
      });
      savedValuesRef.current[field.id] = val;
      if (code && field.type === "date" && readPendingDate(code, field.id) === val) {
        clearPendingDate(code, field.id);
      }
      // "Saved" only when the server confirmed exactly what is in the box now.
      if (current() === val) {
        setFieldSaveState((prev) => ({ ...prev, [field.id]: "saved" }));
      } else {
        setFieldSaveState((prev) => ({ ...prev, [field.id]: "idle" }));
      }
      return true;
    } catch (e) {
      if (current() !== val) return false;
      setFieldSaveState((prev) => ({ ...prev, [field.id]: "error" }));
      setFieldSaveError((prev) => ({
        ...prev,
        [field.id]:
          e instanceof Error
            ? e.message + " Try editing the field again to save."
            : "Could not save this field. Check your connection and try again.",
      }));
      return false;
    }
  }

  // Page closed, reloaded or hidden straight after a date change: send any
  // complete date the server has not confirmed yet, with keepalive so the
  // browser still delivers it while the page goes away.
  const flushDatesOnLeave = useCallback(() => {
    const pl = payloadRef.current;
    if (!pl || !code || signedDoneRef.current) return;
    const seen = new Set<string>();
    for (const doc of pl.documents) {
      for (const f of doc.fields) {
        if (seen.has(f.id) || f.type !== "date" || isCompanyParty(f.party)) continue;
        if (!editedDatesRef.current.has(f.id)) continue;
        seen.add(f.id);
        cancelDateTimer(f.id);
        const val = latestValuesRef.current[f.id] ?? "";
        if (!dateReadyToSave(f, val) || val.trim() === "") continue;
        if ((savedValuesRef.current[f.id] ?? "") === val) continue;
        writePendingDate(code, f.id, val);
        const headers: Record<string, string> = { "Content-Type": "application/json" };
        const body: Record<string, string> = { fieldId: f.id, value: val };
        if (activePinRef.current) {
          headers["X-Signing-PIN"] = activePinRef.current;
          body.pin = activePinRef.current;
        }
        try {
          void fetch(resolveApiUrl("/api/v1/sign/" + encodeURIComponent(code) + "/fields"), {
            method: "POST",
            headers,
            body: JSON.stringify(body),
            keepalive: true,
            credentials: "include",
          }).catch(() => undefined);
        } catch {
          // The copy kept in this tab is saved again when the link is reopened.
        }
      }
    }
  }, [code]);

  useEffect(() => {
    const onHide = () => flushDatesOnLeave();
    const onVisibility = () => {
      if (document.visibilityState === "hidden") flushDatesOnLeave();
    };
    window.addEventListener("pagehide", onHide);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.removeEventListener("pagehide", onHide);
      document.removeEventListener("visibilitychange", onVisibility);
      for (const t of Object.values(dateTimersRef.current)) window.clearTimeout(t);
      dateTimersRef.current = {};
    };
  }, [flushDatesOnLeave]);

  async function handleToggleConsent(nextChecked: boolean) {
    if (consentSaving) return;
    setConsentError("");
    setSubmitBanner("");
    if (!nextChecked) {
      // Consent is a one-way server record once granted; keep UI honest
      setConsented(false);
      return;
    }
    setConsented(true);
    setConsentSaving(true);
    try {
      await api("/api/v1/sign/" + encodeURIComponent(code) + "/consent", {
        method: "POST",
        headers: pinHeaders(),
        body: JSON.stringify({}),
      });
    } catch (e) {
      setConsented(false);
      setConsentError(
        e instanceof Error
          ? e.message
          : "Could not record your agreement to sign electronically. Please try again.",
      );
    } finally {
      setConsentSaving(false);
    }
  }

  async function handleApplyMark(method: MarkMethod, imagePng: string) {
    if (!captureTarget || markSaving) return;
    setMarkSaving(true);
    setMarkDialogError("");
    setSubmitBanner("");
    const { field, kind, applyAllAfter } = captureTarget;

    try {
      if (applyAllAfter || !field) {
        await api("/api/v1/sign/" + encodeURIComponent(code) + "/marks/all", {
          method: "POST",
          headers: pinHeaders(),
          body: JSON.stringify({ kind, method, imagePng }),
        });
        // Update all remaining client mark fields of this kind
        const nowIso = new Date().toISOString();
        setMarks((prev) => {
          const existingIds = new Set(prev.map((m) => m.fieldId));
          const additions: SignAppliedMark[] = [];
          for (const doc of payload?.documents || []) {
            for (const f of doc.fields) {
              if (isClientMarkField(f) && f.type === kind && !existingIds.has(f.id)) {
                saveCachedPreview(code, f.id, imagePng);
                additions.push({
                  fieldId: f.id,
                  kind,
                  method,
                  imagePng,
                  appliedAt: nowIso,
                  bulk: true,
                });
              }
            }
          }
          return [...prev, ...additions];
        });
      } else {
        await api("/api/v1/sign/" + encodeURIComponent(code) + "/marks", {
          method: "POST",
          headers: pinHeaders(),
          body: JSON.stringify({ fieldId: field.id, kind, method, imagePng }),
        });
        saveCachedPreview(code, field.id, imagePng);
        const nowIso = new Date().toISOString();
        setMarks((prev) => {
          const filtered = prev.filter((m) => m.fieldId !== field.id);
          return [
            ...filtered,
            { fieldId: field.id, kind, method, imagePng, appliedAt: nowIso },
          ];
        });
      }

      setLastMarkByKind((prev) => ({ ...prev, [kind]: { method, imagePng } }));
      setCaptureTarget(null);
    } catch (e) {
      setMarkDialogError(
        e instanceof Error
          ? e.message
          : "Could not save your " + kind + ". Check your connection and try again.",
      );
    } finally {
      setMarkSaving(false);
    }
  }

  async function handleApplyAllRemaining(kind: MarkKind) {
    if (bulkSavingKind || !payload) return;
    const saved = lastMarkByKind[kind];
    if (!saved) {
      // After a reload without cached PNG, ask them to create/confirm the mark once
      setCaptureTarget({ field: null, kind, applyAllAfter: true });
      return;
    }
    setBulkSavingKind(kind);
    setSubmitBanner("");
    try {
      await api("/api/v1/sign/" + encodeURIComponent(code) + "/marks/all", {
        method: "POST",
        headers: pinHeaders(),
        body: JSON.stringify({
          kind,
          method: saved.method,
          imagePng: saved.imagePng,
        }),
      });
      const nowIso = new Date().toISOString();
      setMarks((prev) => {
        const existingIds = new Set(prev.map((m) => m.fieldId));
        const additions: SignAppliedMark[] = [];
        for (const doc of payload.documents) {
          for (const f of doc.fields) {
            if (isClientMarkField(f) && f.type === kind && !existingIds.has(f.id)) {
              saveCachedPreview(code, f.id, saved.imagePng);
              additions.push({
                fieldId: f.id,
                kind,
                method: saved.method,
                imagePng: saved.imagePng,
                appliedAt: nowIso,
                bulk: true,
              });
            }
          }
        }
        return [...prev, ...additions];
      });
    } catch (e) {
      setSubmitBanner(
        e instanceof Error
          ? e.message
          : "Could not apply to all remaining boxes. Please try again.",
      );
    } finally {
      setBulkSavingKind(null);
    }
  }

  const checklist = useMemo(() => {
    if (!payload) return [];
    return computeSigningChecklist(payload.documents, values, marks, consented);
  }, [payload, values, marks, consented]);

  const doneCount = checklist.filter((item) => item.done).length;
  const totalCount = checklist.length;
  const nextPendingItem = checklist.find((item) => !item.done) || null;

  // Separate counts for "Apply to all remaining" per kind
  const markStats = useMemo(() => {
    const appliedIds = new Set(marks.map((m) => m.fieldId));
    let sigApplied = 0;
    let sigRemaining = 0;
    let initApplied = 0;
    let initRemaining = 0;

    const seen = new Set<string>();
    for (const doc of payload?.documents || []) {
      for (const f of doc.fields) {
        if (seen.has(f.id) || !isClientMarkField(f)) continue;
        seen.add(f.id);
        const done = appliedIds.has(f.id);
        if (f.type === "signature") {
          if (done) sigApplied++;
          else sigRemaining++;
        } else if (f.type === "initials") {
          if (done) initApplied++;
          else initRemaining++;
        }
      }
    }
    return { sigApplied, sigRemaining, initApplied, initRemaining };
  }, [payload, marks]);

  function jumpToItem(domId: string) {
    const container = document.getElementById(domId);
    if (!container) return;
    container.scrollIntoView({ behavior: "smooth", block: "center" });
    const focusable = container.querySelector<HTMLElement>(
      "input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled])",
    );
    if (focusable) {
      window.setTimeout(() => focusable.focus({ preventScroll: true }), 260);
    }
  }

  async function handleSubmitAgreement() {
    if (submitLockRef.current || submitting || !payload) return;

    setForceShowErrors(true);
    setSubmitBanner("");

    // Check if any fields are missing or invalid
    const missing = checklist.filter((item) => !item.done);
    if (missing.length > 0) {
      const previewList = missing
        .slice(0, 3)
        .map((m) => m.label)
        .join(", ");
      const more = missing.length > 3 ? " and " + (missing.length - 3) + " more" : "";
      setSubmitBanner(
        missing.length === 1
          ? "Complete this item first, then click Submit signed agreement again: " + previewList + "."
          : "Complete these " + missing.length + " items first, then click Submit signed agreement again: " + previewList + more + ".",
      );
      jumpToItem(missing[0].domId);
      return;
    }

    // Flush every unsaved client field (dates, text, etc.) before completing
    submitLockRef.current = true;
    setSubmitting(true);
    for (const fid of Object.keys(dateTimersRef.current)) cancelDateTimer(fid);
    try {
      const seenFieldIds = new Set<string>();
      for (const doc of payload.documents) {
        for (const f of doc.fields) {
          if (seenFieldIds.has(f.id) || isCompanyParty(f.party) || (f.type === "signature" || f.type === "initials")) {
            continue;
          }
          seenFieldIds.add(f.id);
          const curVal = latestValuesRef.current[f.id] ?? values[f.id]?.value ?? "";
          const prevSaved = savedValuesRef.current[f.id];
          if (f.type === "date" && curVal.trim() !== "" && !dateReadyToSave(f, curVal)) {
            setSubmitBanner(
              "Finish choosing " + f.label + ", then click Submit signed agreement again.",
            );
            jumpToItem("sign-field-" + f.id);
            return;
          }
          const needsSave =
            curVal !== (prevSaved ?? "") ||
            (curVal.trim() !== "" && fieldSaveState[f.id] !== "saved");
          if (needsSave) {
            const ok = await handleCommitValue(f, curVal);
            if (!ok) {
              setSubmitBanner(
                "Could not save " +
                  f.label +
                  ". Check your connection or the field above, then click Submit signed agreement again.",
              );
              window.setTimeout(() => {
                submitErrorRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
              }, 40);
              return;
            }
          }
        }
      }

      const res = await api<{ package?: { status?: string }; message?: string }>(
        "/api/v1/sign/" + encodeURIComponent(code) + "/complete",
        {
          method: "POST",
          headers: pinHeaders(),
          body: JSON.stringify({}),
        },
      );

      const nextStatus = res.package?.status || "signed";
      signedDoneRef.current = true;
      setPayload((prev) =>
        prev
          ? {
              ...prev,
              package: { ...prev.package, status: nextStatus },
            }
          : prev,
      );
      setJustCompleted(true);
      window.scrollTo(0, 0);

      // Notify embed.js host without sending any sensitive data (no PIN, no PII, no values)
      if (window.parent && window.parent !== window) {
        window.parent.postMessage(
          { type: "signing.completed", code, status: nextStatus },
          "*",
        );
      }
    } catch (e) {
      const msg = e instanceof Error && e.message.trim() ? e.message.trim() : "";
      if (msg) {
        const clean = msg.replace(/\u2014/g, ", ");
        setSubmitBanner(
          /try again|refresh|reload/i.test(clean)
            ? clean
            : clean.replace(/\.?$/, ".") + " Please check your details and click Submit signed agreement again.",
        );
      } else {
        setSubmitBanner(
          "We could not submit your signed agreement right now. Please check your connection and click Submit signed agreement again.",
        );
      }
      window.setTimeout(() => {
        submitErrorRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
      }, 40);
    } finally {
      submitLockRef.current = false;
      setSubmitting(false);
    }
  }

  const marksByField = useMemo(() => {
    const map = new Map<string, SignAppliedMark>();
    for (const m of marks) map.set(m.fieldId, m);
    return map;
  }, [marks]);

  // Shell wrapper (includes BrandHeader & BrandFooter unless embedded)
  function renderShell(children: React.ReactNode) {
    return (
      <div className={"sa-shell sp-shell" + (isEmbed ? " is-embed" : "")}>
        <div className="sa-backdrop" aria-hidden="true">
          <div className="sa-backdrop-studio" />
          <div className="sa-backdrop-linen" />
          <div className="sa-backdrop-guilloche" />
          <div className="sa-backdrop-vignette" />
        </div>
        {!isEmbed && <BrandHeader />}
        <main id="content" className={"sp-main" + (isEmbed ? " is-embed" : "")}>
          {children}
        </main>
        {!isEmbed && <BrandFooter />}
      </div>
    );
  }

  // Loading view
  if (loading) {
    return renderShell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card" aria-live="polite">
          <div className="sp-state-art" aria-hidden="true">
            <RoleIllustration role="concierge" size={112} />
          </div>
          <h1 className="sp-state-title">Opening your agreement...</h1>
          <p className="sp-state-desc">
            Please wait a moment while Signing.co.za loads the document.
          </p>
        </section>
      </div>,
    );
  }

  // PIN gate view
  if (failure && failure.kind === "pin_required") {
    return renderShell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card">
          <div className="sp-state-art" aria-hidden="true">
            <RoleIllustration role="guardian" size={112} />
          </div>
          <StatusBadge tone="info">PIN protected</StatusBadge>
          <h1 className="sp-state-title" style={{ marginTop: 12 }}>
            {failure.title}
          </h1>
          <p className="sp-state-desc">{failure.detail}</p>

          <form className="sp-pin-form" onSubmit={handlePinSubmit} noValidate>
            <div className="sa-field">
              <label className="sa-label" htmlFor="sp-pin-input">
                Document PIN
              </label>
              <div className="sp-pin-row">
                <input
                  ref={pinInputRef}
                  id="sp-pin-input"
                  type={pinVisible ? "text" : "password"}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  className="sa-input"
                  placeholder="Enter your PIN"
                  value={pinInput}
                  aria-invalid={pinError ? "true" : undefined}
                  aria-describedby={pinError ? "sp-pin-err" : undefined}
                  onChange={(e) => {
                    setPinInput(e.target.value);
                    if (pinError) setPinError("");
                  }}
                />
                <button
                  type="button"
                  className="sa-btn sa-btn-ghost sp-pin-toggle"
                  onClick={() => setPinVisible((v) => !v)}
                  aria-pressed={pinVisible}
                >
                  {pinVisible ? "Hide" : "Show"}
                </button>
              </div>
              {pinError && (
                <div id="sp-pin-err" className="sp-inline-error" role="alert">
                  {pinError}
                </div>
              )}
            </div>

            <button
              type="submit"
              className="sa-btn sa-btn-primary sp-full-btn"
              disabled={pinSubmitting}
            >
              {pinSubmitting ? "Checking PIN..." : "Unlock document"}
            </button>
          </form>
        </section>
      </div>,
    );
  }

  // Error / expired / invalid / declined / deleted view
  if (failure || !payload) {
    const f = failure || {
      kind: "network" as LinkFailureKind,
      title: "We could not load this document",
      detail: "Please try again in a moment.",
    };
    const dogRole =
      f.kind === "expired" || f.kind === "legacy"
        ? "rescue-resting"
        : f.kind === "network"
          ? "watchdog-inspecting"
          : "guardian-lying";
    const badgeTone = f.kind === "network" || f.kind === "legacy" ? "pending" : "expired";
    const badgeLabel =
      f.kind === "legacy"
        ? "Older link"
        : f.kind === "expired"
          ? "Link expired"
          : f.kind === "declined"
            ? "Declined"
            : f.kind === "deleted"
              ? "Unavailable"
              : f.kind === "invalid"
                ? "Invalid link"
                : "Connection issue";

    return renderShell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card" role="alert">
          <div className="sp-state-art" aria-hidden="true">
            <RoleIllustration role={dogRole} size={112} />
          </div>
          <StatusBadge tone={badgeTone}>{badgeLabel}</StatusBadge>
          <h1 className="sp-state-title" style={{ marginTop: 12 }}>
            {f.title}
          </h1>
          <p className="sp-state-desc">{f.detail}</p>
          {f.kind === "network" && (
            <button
              type="button"
              className="sa-btn sa-btn-primary"
              onClick={() => {
                setLoading(true);
                loadDocument();
              }}
            >
              Try again
            </button>
          )}
        </section>
      </div>,
    );
  }

  // Check if package itself carries a declined or cancelled status
  const blockedStatus = isTerminalBlockedStatus(payload.package.status);
  if (blockedStatus) {
    return renderShell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card">
          <div className="sp-state-art" aria-hidden="true">
            <RoleIllustration role="guardian-lying" size={112} />
          </div>
          <StatusBadge tone="expired">
            {blockedStatus === "declined" ? "Declined" : "Unavailable"}
          </StatusBadge>
          <h1 className="sp-state-title" style={{ marginTop: 12 }}>
            {blockedStatus === "declined"
              ? "This agreement was declined"
              : "This document is no longer available"}
          </h1>
          <p className="sp-state-desc">
            {blockedStatus === "declined"
              ? payload.package.declineReason
                ? "Reason recorded: " + payload.package.declineReason
                : "This agreement is no longer open for signing. Contact " +
                  payload.business.name +
                  " if you need a revised copy."
              : payload.business.name +
                " cancelled or removed this signing link. Contact them if you still need to sign."}
          </p>
        </section>
      </div>,
    );
  }

  // Completed / already signed view (only shown when server confirms signed or pending_review)
  if (isCompletedStatus(payload.package.status)) {
    const waitingCompany = payload.package.status.toLowerCase() === "pending_review";
    return renderShell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card">
          <div className="sp-state-art" aria-hidden="true">
            <RoleIllustration role="concierge-celebrating" size={120} />
          </div>
          <StatusBadge tone="signed">
            {waitingCompany ? "Signed by you" : "Signed"}
          </StatusBadge>
          <h1 className="sp-state-title" style={{ marginTop: 12 }}>
            {justCompleted
              ? "Thank you. Your signature is recorded."
              : waitingCompany
                ? "You have already signed."
                : "This agreement is already signed."}
          </h1>
          <p className="sp-state-desc">
            <strong>{payload.package.name}</strong> from <strong>{payload.business.name}</strong>.{" "}
            {waitingCompany
              ? "Your part is complete. The document is now waiting for " +
                payload.business.name +
                " to review and counter-sign."
              : "All required signing steps are complete and recorded on Signing.co.za."}
          </p>
          {payload.package.separateDocumentPdfs && payload.documents.length > 1 ? (
            <>
              <AgreementDownloads
                agreements={payload.documents.map((d, i) => ({
                  index: d.index || i + 1,
                  name: d.name,
                  filename: d.filename,
                }))}
                packageName={payload.package.name}
                mode={waitingCompany ? "waiting" : "signed"}
                documentPdfPath={(n) =>
                  "/api/v1/sign/" + encodeURIComponent(code) + "/documents/" + n + "/pdf?download=1"
                }
                zipPath={() => "/api/v1/sign/" + encodeURIComponent(code) + "/documents.zip"}
                headers={pinHeaders()}
              />
              {payload.package.redirectUrl && (
                <div className="sp-state-actions" style={{ marginTop: 14 }}>
                  <a
                    className="sa-btn sa-btn-primary"
                    href={payload.package.redirectUrl}
                    rel="noopener noreferrer"
                  >
                    Continue to {payload.business.name}
                  </a>
                </div>
              )}
            </>
          ) : (
            <div className="sp-state-actions">
              <button
                type="button"
                className="sa-btn sa-btn-ghost"
                onClick={handleOpenPdf}
                disabled={pdfOpening}
              >
                {pdfOpening ? "Opening PDF..." : waitingCompany ? "Open copy with your details" : "Open signed PDF"}
              </button>
              {payload.package.redirectUrl && (
                <a
                  className="sa-btn sa-btn-primary"
                  href={payload.package.redirectUrl}
                  rel="noopener noreferrer"
                >
                  Continue to {payload.business.name}
                </a>
              )}
            </div>
          )}
          {waitingCompany && (
            <p className="sp-state-desc sp-pdf-note" style={{ marginTop: 12 }}>
              The PDF shows what you filled in and signed. {payload.business.name} has not signed yet, so it is
              not the final document. You can open the final PDF from this same link once everyone has signed.
            </p>
          )}
          {pdfError && (
            <div className="sp-inline-error" role="alert" style={{ marginTop: 12 }}>
              {pdfError}
            </div>
          )}
        </section>
      </div>,
    );
  }

  // Active signing experience
  const progressPct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;
  const expiryText = formatDateSAST(payload.package.expiresAt);

  return renderShell(
    <div className="sp-container">
      {/* Intro & sender card */}
      <section className="sa-card sp-intro-card" aria-labelledby="sp-doc-title">
        <div className="sp-intro-main">
          <div className="sp-intro-badges">
            <StatusBadge tone="pending">Ready to sign</StatusBadge>
            {expiryText && <span className="sp-meta-chip">Expires {expiryText}</span>}
          </div>
          <h1 id="sp-doc-title" className="sp-doc-title">
            {payload.package.name}
          </h1>
          <p className="sp-intro-from">
            Sent by <strong>{payload.business.name}</strong>
            {payload.package.clientName ? " for " + payload.package.clientName : ""}
          </p>
          {payload.package.message && (
            <p className="sp-sender-note">{payload.package.message}</p>
          )}
          <div className="sp-steps-hint">
            Follow three quick steps: read the agreement below, complete your highlighted boxes,
            and confirm at the bottom to submit.
          </div>
        </div>
        <div className="sp-intro-side">
          <button
            type="button"
            className="sa-btn sa-btn-ghost sp-pdf-btn"
            onClick={handleOpenPdf}
            disabled={pdfOpening}
          >
            {pdfOpening ? "Opening PDF..." : "Open PDF"}
          </button>
          {pdfError && (
            <div className="sp-inline-error" role="alert">
              {pdfError}
            </div>
          )}
        </div>
      </section>

      {/* Sticky step-by-step guidance bar */}
      <div
        className={"sp-guide-bar" + (isEmbed ? " is-embed" : "")}
        role="region"
        aria-label="Signing progress"
      >
        <div className="sp-guide-progress">
          <div className="sp-guide-counts">
            <strong>
              {doneCount} of {totalCount} items done
            </strong>
            <span className="sp-guide-next-label">
              {nextPendingItem
                ? "Next: " + nextPendingItem.label
                : "Everything is filled in. Ready to submit."}
            </span>
          </div>
          <div
            className="sp-progress-track"
            role="progressbar"
            aria-valuenow={doneCount}
            aria-valuemin={0}
            aria-valuemax={totalCount}
          >
            <div className="sp-progress-fill" style={{ width: progressPct + "%" }} />
          </div>
        </div>
        <div className="sp-guide-actions">
          {nextPendingItem && (
            <button
              type="button"
              className="sa-btn sa-btn-ghost"
              onClick={() => jumpToItem(nextPendingItem.domId)}
            >
              Next item
            </button>
          )}
          <button
            type="button"
            className="sa-btn sa-btn-primary"
            onClick={handleSubmitAgreement}
            disabled={submitting}
          >
            {submitting ? "Submitting..." : "Submit"}
          </button>
        </div>
      </div>

      {/* Separate "Apply to all remaining" helpers once first mark of a kind is placed */}
      {(markStats.initApplied > 0 && markStats.initRemaining > 0) ||
      (markStats.sigApplied > 0 && markStats.sigRemaining > 0) ? (
        <div className="sp-bulk-bar" role="region" aria-label="Apply mark to remaining boxes">
          {markStats.initApplied > 0 && markStats.initRemaining > 0 && (
            <button
              type="button"
              className="sa-btn sa-btn-ghost"
              disabled={bulkSavingKind !== null}
              onClick={() => handleApplyAllRemaining("initials")}
            >
              {bulkSavingKind === "initials"
                ? "Applying initials..."
                : "Apply initials to all remaining (" + markStats.initRemaining + ")"}
            </button>
          )}
          {markStats.sigApplied > 0 && markStats.sigRemaining > 0 && (
            <button
              type="button"
              className="sa-btn sa-btn-ghost"
              disabled={bulkSavingKind !== null}
              onClick={() => handleApplyAllRemaining("signature")}
            >
              {bulkSavingKind === "signature"
                ? "Applying signature..."
                : "Apply signature to all remaining (" + markStats.sigRemaining + ")"}
            </button>
          )}
        </div>
      ) : null}

      {/* White A4 Document Pages */}
      <div className="sp-docs-stack">
        {payload.documents.map((doc, docIndex) => (
          <DocumentPaper
            key={doc.templateId || docIndex}
            doc={doc}
            docNumber={docIndex + 1}
            totalDocs={payload.documents.length}
            businessName={payload.business.name}
            values={values}
            marks={marks}
            marksByField={marksByField}
            fieldSaveState={fieldSaveState}
            fieldSaveError={fieldSaveError}
            forceShowErrors={forceShowErrors}
            disabled={submitting}
            onChangeValue={handleChangeValue}
            onCommitValue={handleCommitValue}
            onOpenMark={(field, kind) => {
              setMarkDialogError("");
              setCaptureTarget({ field, kind });
            }}
          />
        ))}
      </div>

      {/* Explicit Electronic Signing Consent & Final Submit */}
      <section className="sa-card sp-consent-card" id="sign-consent-box" aria-labelledby="sp-consent-heading">
        <h2 id="sp-consent-heading" className="sa-card-title">
          Confirm and submit your signed agreement
        </h2>
        <p className="sa-card-sub">
          Your progress is saved as you go. Review your details above, tick the box below to
          confirm electronic signing, then click Submit.
        </p>

        <label
          className={
            "sp-consent-row" +
            (consented ? " is-checked" : "") +
            (forceShowErrors && !consented ? " is-error" : "")
          }
        >
          <input
            type="checkbox"
            checked={consented}
            disabled={consentSaving || submitting}
            aria-invalid={forceShowErrors && !consented ? "true" : undefined}
            aria-describedby={consentError || (forceShowErrors && !consented) ? "sp-consent-err" : undefined}
            onChange={(e) => handleToggleConsent(e.target.checked)}
          />
          <span>
            I have read this agreement and I agree to sign it electronically under the South
            African Electronic Communications and Transactions Act (Act 25 of 2002).
          </span>
        </label>

        {(consentError || (forceShowErrors && !consented)) && (
          <div id="sp-consent-err" className="sp-inline-error" role="alert">
            {consentError || "Please tick the box above to confirm that you agree to sign electronically."}
          </div>
        )}

        {submitBanner && (
          <div
            ref={submitErrorRef}
            id="sp-submit-err"
            className="sp-alert-banner"
            role="alert"
            aria-live="assertive"
            style={{ marginBottom: 12 }}
          >
            {submitBanner}
          </div>
        )}

        <div className="sp-submit-row">
          <div className="sp-submit-summary">
            {doneCount === totalCount
              ? "All " + totalCount + " required items are complete."
              : totalCount - doneCount + " of " + totalCount + " items still to complete."}
          </div>
          <button
            type="button"
            className="sa-btn sa-btn-primary sp-submit-btn"
            aria-describedby={submitBanner ? "sp-submit-err" : undefined}
            onClick={handleSubmitAgreement}
            disabled={submitting}
          >
            {submitting ? "Submitting agreement..." : "Submit signed agreement"}
          </button>
        </div>
      </section>

      {/* Separate Signature / Initials Capture Dialog */}
      <MarkCaptureDialog
        open={Boolean(captureTarget)}
        kind={captureTarget?.kind || "signature"}
        fieldLabel={
          captureTarget?.field?.label ||
          (captureTarget?.kind === "initials" ? "All remaining initials" : "All remaining signatures")
        }
        defaultName={payload.package.clientName || values["fullName"]?.value || ""}
        saving={markSaving}
        error={markDialogError}
        onClose={() => {
          if (!markSaving) setCaptureTarget(null);
        }}
        onApply={handleApplyMark}
      />
    </div>,
  );
}

type MountedPortalSlot = PreparedSlot & { el: HTMLElement };

function DocumentPaper({
  doc,
  docNumber,
  totalDocs,
  businessName,
  values,
  marks,
  marksByField,
  fieldSaveState,
  fieldSaveError,
  forceShowErrors,
  disabled,
  onChangeValue,
  onCommitValue,
  onOpenMark,
}: {
  doc: SignDocument;
  docNumber: number;
  totalDocs: number;
  businessName: string;
  values: Record<string, SignFieldValue>;
  marks: SignAppliedMark[];
  marksByField: Map<string, SignAppliedMark>;
  fieldSaveState: Record<string, FieldSaveState>;
  fieldSaveError: Record<string, string>;
  forceShowErrors: boolean;
  disabled: boolean;
  onChangeValue: (fieldId: string, value: string) => void;
  onCommitValue: (field: SignField, value: string) => void;
  onOpenMark: (field: SignField, kind: MarkKind) => void;
}) {
  const fieldsById = useMemo(() => {
    const m = new Map<string, SignField>();
    for (const f of doc.fields) m.set(f.id, f);
    return m;
  }, [doc.fields]);

  const knownFieldIdsKey = useMemo(
    () => doc.fields.map((f) => f.id).join("\u0000"),
    [doc.fields],
  );

  const knownFieldIds = useMemo(
    () => new Set(doc.fields.map((f) => f.id)),
    [knownFieldIdsKey],
  );

  // Header and footer: substitute known field tokens (company/filled values), never show raw tokens
  const cleanHeader = useMemo(
    () => renderStaticDocumentHtml(doc.headerHtml, knownFieldIds, values, marks),
    [doc.headerHtml, knownFieldIds, values, marks],
  );
  const cleanFooter = useMemo(
    () => renderScreenFooterHtml(doc.footerHtml, knownFieldIds, values, marks),
    [doc.footerHtml, knownFieldIds, values, marks],
  );

  // Body HTML: sanitised and tokenized ONCE per document/fields definition.
  // Does NOT depend on values/marks so typing never resets the DOM or drops focus.
  const preparedBody = useMemo(
    () => prepareDocumentHtml(doc.bodyHtml, knownFieldIds),
    [doc.bodyHtml, knownFieldIds],
  );

  const bodyRef = useRef<HTMLDivElement | null>(null);
  const [portalSlots, setPortalSlots] = useState<MountedPortalSlot[]>([]);

  useLayoutEffect(() => {
    const container = bodyRef.current;
    if (!container) return;
    container.innerHTML = preparedBody.html;

    const slotById = new Map<string, PreparedSlot>();
    for (const s of preparedBody.slots) slotById.set(s.slotId, s);

    const mounted: MountedPortalSlot[] = [];
    const nodes = container.querySelectorAll<HTMLElement>("[data-sp-slot]");
    for (const el of Array.from(nodes)) {
      const sid = el.getAttribute("data-sp-slot") || "";
      const meta = slotById.get(sid);
      if (meta) {
        mounted.push({ ...meta, el });
      }
    }
    setPortalSlots(mounted);
  }, [preparedBody]);

  const unplacedFields = useMemo(
    () => doc.fields.filter((f) => !preparedBody.placedFieldIds.has(f.id)),
    [doc.fields, preparedBody.placedFieldIds],
  );

  return (
    <article className="sp-paper" aria-label={doc.name}>
      {totalDocs > 1 && (
        <div className="sp-paper-doc-tag">
          Document {docNumber} of {totalDocs}: {doc.name}
        </div>
      )}

      {cleanHeader && (
        <header
          className="sp-paper-header sp-prose"
          dangerouslySetInnerHTML={{ __html: cleanHeader }}
        />
      )}

      {preparedBody.html ? (
        <div ref={bodyRef} className="sp-paper-body sp-prose" />
      ) : (
        <div className="sp-paper-body sp-prose">
          <p className="sp-readonly-muted">
            No inline document text was provided. Use the Open PDF button above to view the file.
          </p>
        </div>
      )}

      {portalSlots.map((slot) => {
        const field = fieldsById.get(slot.fieldId);
        if (!field) return null;
        const domId =
          slot.occurrence === 0
            ? "sign-field-" + field.id
            : "sign-field-" + field.id + "-occ-" + slot.occurrence;
        return createPortal(
          <SignFieldControl
            key={slot.slotId}
            field={field}
            domId={domId}
            display={slot.display}
            fieldValue={values[field.id]}
            appliedMark={marksByField.get(field.id)}
            saveState={fieldSaveState[field.id] || "idle"}
            saveError={fieldSaveError[field.id]}
            forceShowError={forceShowErrors}
            businessName={businessName}
            disabled={disabled}
            onChangeValue={onChangeValue}
            onCommitValue={onCommitValue}
            onOpenMark={onOpenMark}
          />,
          slot.el,
        );
      })}

      {unplacedFields.length > 0 && (
        <section className="sp-paper-fields-block" aria-label={"Fields for " + doc.name}>
          <h3 className="sp-paper-fields-heading">Details and signing section</h3>
          <div className="sp-paper-fields-grid">
            {unplacedFields.map((field) => (
              <SignFieldControl
                key={field.id}
                field={field}
                display="block"
                fieldValue={values[field.id]}
                appliedMark={marksByField.get(field.id)}
                saveState={fieldSaveState[field.id] || "idle"}
                saveError={fieldSaveError[field.id]}
                forceShowError={forceShowErrors}
                businessName={businessName}
                disabled={disabled}
                onChangeValue={onChangeValue}
                onCommitValue={onCommitValue}
                onOpenMark={onOpenMark}
              />
            ))}
          </div>
        </section>
      )}

      {cleanFooter && (
        <footer
          className="sp-paper-footer sp-prose"
          dangerouslySetInnerHTML={{ __html: cleanFooter }}
        />
      )}
    </article>
  );
}
