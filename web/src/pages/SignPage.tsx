import { FormEvent, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, useParams } from "react-router-dom";
import { useFitFloatingBlocks } from "../signing/fitFloatingBlocks";
import { readSignedInHint } from "../signedInHint";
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
  isClientMarkField,
  isCompanyParty,
  isMarkType,
  validateSignField,
} from "../signing/fieldValidation";
import { PreparedSlot, prepareDocumentHtml, renderStaticDocumentHtml } from "../signing/sanitizeHtml";
import { fillSharedBodyCodes, sharedBlocksFor } from "../signing/sharedBlocks";
import {
  LinkFailureKind,
  MarkKind,
  MarkMethod,
  SignAppliedMark,
  SignClientSummary,
  SignDocument,
  SignField,
  SignFieldValue,
  SignPayload,
  normalizeSignPayload,
} from "../signing/types";
import { clientRoleLabel, isCompanyParty as isCoParty, partyClientIndex } from "../clientParty";
import {
  AgreementItem,
  AgreementStatus,
  agreementPosition,
  agreementStatus,
  checklistForFields,
  fieldDomId,
  firstFinishBlock,
  packageChecklist,
  readOpenedAgreements,
  suggestNextAgreement,
  writeOpenedAgreements,
} from "../signing/agreementProgress";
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
import Hint from "../components/Hint";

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
  const [downloadingDocIdx, setDownloadingDocIdx] = useState<number | null>(null);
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
  const [declineOpen, setDeclineOpen] = useState(false);
  const [declineReason, setDeclineReason] = useState("");
  const [declining, setDeclining] = useState(false);
  const [declineErr, setDeclineErr] = useState("");

  // Agreement list (packages with 2 or more agreements): null shows the list,
  // a number shows that one agreement.
  const [openIndex, setOpenIndex] = useState<number | null>(null);
  const openIndexRef = useRef<number | null>(null);
  const [openedSet, setOpenedSet] = useState<Set<number>>(new Set());
  const openedInitRef = useRef("");
  const listHeadingRef = useRef<HTMLHeadingElement | null>(null);
  const agreeHeadingRef = useRef<HTMLHeadingElement | null>(null);
  const pendingJumpRef = useRef<string | null>(null);
  const viewChangedRef = useRef(false);
  const [liveNote, setLiveNote] = useState("");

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
              partyClientIndex(f.party) === (norm.currentClient?.index || 1) &&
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

  async function handleDownloadAgreementPdf(docIndex: number, docName: string) {
    if (!code || downloadingDocIdx !== null) return;
    setDownloadingDocIdx(docIndex);
    setPdfError("");
    try {
      const res = await fetch(
        resolveApiUrl("/api/v1/sign/" + encodeURIComponent(code) + "/documents/" + (docIndex + 1) + "/pdf?download=1"),
        { method: "GET", headers: pinHeaders(), credentials: "include" },
      );
      if (!res.ok) {
        throw new Error("We could not download this PDF right now. Please try again.");
      }
      const blob = await res.blob();
      const cd = res.headers.get("Content-Disposition") || "";
      const m = cd.match(/filename="([^"]+)"/i);
      const fallback = (docName || "agreement-" + (docIndex + 1)).replace(/[^A-Za-z0-9._-]+/g, "-") + ".pdf";
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = m && m[1] ? m[1] : fallback;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
    } catch (err) {
      setPdfError(err instanceof Error ? err.message : "Could not download the PDF.");
    } finally {
      setDownloadingDocIdx(null);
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
              if (isClientMarkField(f) && partyClientIndex(f.party) === (payload?.currentClient?.index || 1) && f.type === kind && !existingIds.has(f.id)) {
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
            if (isClientMarkField(f) && partyClientIndex(f.party) === (payload?.currentClient?.index || 1) && f.type === kind && !existingIds.has(f.id)) {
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

  const multi = (payload?.documents.length || 0) > 1;

  const currentClientIndex = payload?.currentClient?.index || 1;
  const currentClientName = (payload?.currentClient?.name || payload?.package.clientName || "").trim();
  const maskedFieldSet = useMemo(() => new Set(payload?.maskedFields || []), [payload?.maskedFields]);

  const checklist = useMemo<AgreementItem[]>(() => {
    if (!payload) return [];
    return packageChecklist(payload.documents, values, marks, consented, payload.documents.length > 1, currentClientIndex);
  }, [payload, values, marks, consented, currentClientIndex]);

  const agreementItems = useMemo<AgreementItem[][]>(() => {
    if (!payload) return [];
    const scope = payload.documents.length > 1;
    return payload.documents.map((doc, i) => checklistForFields(doc.fields, values, marks, i, scope, currentClientIndex));
  }, [payload, values, marks]);

  const statuses = useMemo<AgreementStatus[]>(() => {
    if (!payload) return [];
    return payload.documents.map((doc, i) => agreementStatus(i, doc.name, agreementItems[i] || [], openedSet.has(i)));
  }, [payload, agreementItems, openedSet]);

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
        if (seen.has(f.id) || !isClientMarkField(f) || partyClientIndex(f.party) !== currentClientIndex) continue;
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
    const container =
      document.getElementById(domId) ||
      // A field placed more than once is anchored at its first copy.
      document.querySelector<HTMLElement>("[id^='" + domId.replace(/'/g, "") + "-occ-']");
    if (!container) return;
    if (!container) return;
    container.scrollIntoView({ behavior: "smooth", block: "center" });
    const focusable = container.querySelector<HTMLElement>(
      "input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled])",
    );
    if (focusable) {
      window.setTimeout(() => focusable.focus({ preventScroll: true }), 260);
    }
  }

  async function handleClientDecline() {
    if (declining || !payload) return;
    setDeclining(true);
    setDeclineErr("");
    try {
      const res = await api<{ package: { status?: string; declineReason?: string; declinedBy?: string } }>(
        "/api/v1/sign/" + encodeURIComponent(code) + "/decline",
        {
          method: "POST",
          headers: pinHeaders(),
          body: JSON.stringify({ reason: declineReason.trim() }),
        },
      );
      setPayload((prev) =>
        prev
          ? {
              ...prev,
              package: {
                ...prev.package,
                status: res.package?.status || "declined",
                declineReason: res.package?.declineReason || declineReason.trim(),
                declinedBy: res.package?.declinedBy || currentClientName,
              },
            }
          : prev,
      );
      setDeclineOpen(false);
    } catch (e) {
      setDeclineErr(e instanceof Error ? e.message : "Could not decline this agreement. Please try again.");
    } finally {
      setDeclining(false);
    }
  }

  async function handleSubmitAgreement() {
    if (submitLockRef.current || submitting || !payload) return;

    setForceShowErrors(true);
    setSubmitBanner("");

    const docs = payload.documents;
    const again = docs.length > 1 ? "Finish" : "Submit signed agreement";
    // From an open agreement, finishing happens on the list, where every
    // agreement is named. If everything is ready, go there first.
    if (docs.length > 1 && openIndexRef.current !== null && !firstFinishBlock(statuses, checklist)) {
      backToList();
      pendingJumpRef.current = "sign-consent-box";
      return;
    }

    const isMulti = docs.length > 1;
    const where = (m: AgreementItem) =>
      isMulti && m.docIndex >= 0 ? m.label + " in " + agreementPosition(m.docIndex, docs.length) + ", " + docs[m.docIndex].name : m.label;
    const goTo = (m: AgreementItem) => {
      if (isMulti && m.docIndex >= 0) goToAgreementItem(m.docIndex, m.domId);
      else if (isMulti && openIndexRef.current !== null) {
        // The consent box is on the list, under the finish step.
        pendingJumpRef.current = m.domId;
        backToList();
      } else jumpToItem(m.domId);
    };

    if (isMulti) {
      const block = firstFinishBlock(statuses, checklist);
      if (block && block.kind === "unopened") {
        const i = block.docIndex;
        setSubmitBanner(
          "Open " + agreementPosition(i, docs.length) + ", " + docs[i].name + ", and read it before you finish. Every agreement must be opened.",
        );
        goToAgreementItem(i, null);
        return;
      }
    }

    // Check if any fields are missing or invalid
    const missing = checklist.filter((item) => !item.done);
    if (missing.length > 0) {
      const previewList = missing
        .slice(0, 3)
        .map((m) => where(m))
        .join("; ");
      const more = missing.length > 3 ? " and " + (missing.length - 3) + " more" : "";
      setSubmitBanner(
        missing.length === 1
          ? "Complete this item first, then click " + again + " again: " + previewList + "."
          : "Complete these " + missing.length + " items first, then click " + again + " again: " + previewList + more + ".",
      );
      goTo(missing[0]);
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
          const docOfField = payload.documents.findIndex((d) => d.fields.some((x) => x.id === f.id));
          if (f.type === "date" && curVal.trim() !== "" && !dateReadyToSave(f, curVal)) {
            setSubmitBanner(
              "Finish choosing " + f.label + (isMulti && docOfField >= 0 ? " in " + agreementPosition(docOfField, docs.length) + ", " + docs[docOfField].name : "") + ", then click " + again + " again.",
            );
            if (isMulti && docOfField >= 0) goToAgreementItem(docOfField, fieldDomId(f.id, docOfField, true));
            else jumpToItem("sign-field-" + f.id);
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
                  (isMulti && docOfField >= 0 ? " in " + agreementPosition(docOfField, docs.length) + ", " + docs[docOfField].name : "") +
                  ". Check your connection or the field above, then click " + again + " again.",
              );
              if (isMulti && docOfField >= 0) goToAgreementItem(docOfField, fieldDomId(f.id, docOfField, true));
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
            : clean.replace(/\.?$/, ".") + " Please check your details and click " + again + " again.",
        );
      } else {
        setSubmitBanner(
          "We could not submit your signed agreement right now. Please check your connection and click " + again + " again.",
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

  // Save every client field whose latest value the server has not confirmed,
  // used when the client leaves an agreement. Leaving the agreement also
  // leaves the box, so a date chosen with the calendar is saved here too.
  async function flushUnsavedFields() {
    const pl = payloadRef.current;
    if (!pl || signedDoneRef.current) return;
    const active = document.activeElement as HTMLElement | null;
    if (active && typeof active.blur === "function" && active !== document.body) active.blur();
    for (const fid of Object.keys(dateTimersRef.current)) cancelDateTimer(fid);
    const seen = new Set<string>();
    const jobs: Promise<unknown>[] = [];
    for (const doc of pl.documents) {
      for (const f of doc.fields) {
        if (seen.has(f.id) || isCompanyParty(f.party) || f.type === "signature" || f.type === "initials") continue;
        seen.add(f.id);
        const cur = latestValuesRef.current[f.id] ?? "";
        if (f.type === "date" && cur.trim() !== "" && !dateReadyToSave(f, cur)) continue;
        if (cur === (savedValuesRef.current[f.id] ?? "")) continue;
        if (validateSignField(f, cur)) continue;
        jobs.push(handleCommitValue(f, cur));
      }
    }
    if (jobs.length > 0) await Promise.all(jobs);
  }

  function markOpened(i: number) {
    setOpenedSet((prev) => {
      if (prev.has(i)) return prev;
      const next = new Set(prev);
      next.add(i);
      if (code) writeOpenedAgreements(code, next);
      return next;
    });
  }

  function showAgreement(i: number, push: boolean) {
    if (push) {
      window.history.pushState({ signingAgreementView: "agreement", index: i }, "");
    } else if (window.history.state && window.history.state.signingAgreementView === "agreement") {
      window.history.replaceState({ signingAgreementView: "agreement", index: i }, "");
    }
    openIndexRef.current = i;
    viewChangedRef.current = true;
    setOpenIndex(i);
    markOpened(i);
  }

  function openAgreement(i: number) {
    const fromList = openIndexRef.current === null;
    void flushUnsavedFields();
    showAgreement(i, fromList);
  }

  function backToList() {
    void flushUnsavedFields();
    if (window.history.state && window.history.state.signingAgreementView === "agreement") {
      window.history.back();
      return;
    }
    openIndexRef.current = null;
    viewChangedRef.current = true;
    setOpenIndex(null);
  }

  // Browser Back (and Forward) move between an open agreement and the list.
  useEffect(() => {
    const onPop = (e: PopStateEvent) => {
      const pl = payloadRef.current;
      if (!pl || pl.documents.length < 2) return;
      const st = e.state as { signingAgreementView?: string; index?: number } | null;
      void flushUnsavedFields();
      if (st && st.signingAgreementView === "agreement" && typeof st.index === "number" && st.index >= 0 && st.index < pl.documents.length) {
        openIndexRef.current = st.index;
        setOpenIndex(st.index);
        markOpened(st.index);
      } else {
        openIndexRef.current = null;
        setOpenIndex(null);
      }
      viewChangedRef.current = true;
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [code]);

  // Remember which agreements were opened, so a reload keeps that.
  useEffect(() => {
    if (!payload || !code || openedInitRef.current === code) return;
    openedInitRef.current = code;
    const n = payload.documents.length;
    if (n < 2) return;
    const saved = readOpenedAgreements(code, n);
    const st = window.history.state as { signingAgreementView?: string; index?: number } | null;
    if (st && st.signingAgreementView === "agreement" && typeof st.index === "number" && st.index >= 0 && st.index < n) {
      saved.add(st.index);
      openIndexRef.current = st.index;
      setOpenIndex(st.index);
    } else if (st && st.signingAgreementView === "agreement") {
      window.history.replaceState(null, "");
    }
    setOpenedSet(saved);
  }, [payload, code]);

  // Move focus and scroll to the top whenever the list or an agreement opens.
  useEffect(() => {
    if (!viewChangedRef.current) return;
    viewChangedRef.current = false;
    window.scrollTo(0, 0);
    const target = openIndex === null ? listHeadingRef.current : agreeHeadingRef.current;
    if (target) target.focus({ preventScroll: true });
    const jump = pendingJumpRef.current;
    if (jump) {
      pendingJumpRef.current = null;
      window.setTimeout(() => jumpToItem(jump), 60);
    }
    if (payload && payload.documents.length > 1) {
      setLiveNote(
        openIndex === null
          ? "List of " + payload.documents.length + " agreements"
          : agreementPosition(openIndex, payload.documents.length) + ": " + payload.documents[openIndex].name,
      );
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [openIndex]);

  function goToAgreementItem(docIndex: number, domId: string | null) {
    if (!multi) {
      if (domId) jumpToItem(domId);
      return;
    }
    if (openIndexRef.current === docIndex) {
      if (domId) jumpToItem(domId);
      else {
        window.scrollTo(0, 0);
        agreeHeadingRef.current?.focus({ preventScroll: true });
      }
      return;
    }
    pendingJumpRef.current = domId;
    openAgreement(docIndex);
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
              ? payload.package.declinedBy
                ? "This agreement was declined by " + payload.package.declinedBy
                : "This agreement was declined"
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
          <AgreementNameList
            documents={payload.documents}
            heading={
              blockedStatus === "declined"
                ? "These " + payload.documents.length + " agreements were declined:"
                : "These " + payload.documents.length + " agreements are no longer available:"
            }
          />
        </section>
      </div>,
    );
  }

  // Completed / already signed view (shown when package is signed/pending_review OR this client finished while waiting for others)
  const thisClientDone = Boolean(payload.currentClient?.completedAt) || justCompleted;
  const waitingOtherClients = (payload.clients || []).filter(
    (c) => c.index !== currentClientIndex && c.status !== "signed" && !c.completedAt,
  );
  if (isCompletedStatus(payload.package.status) || thisClientDone) {
    const waitingOthers = !isCompletedStatus(payload.package.status) && waitingOtherClients.length > 0;
    const waitingCompany = payload.package.status.toLowerCase() === "pending_review";
    return renderShell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card">
          <div className="sp-state-art" aria-hidden="true">
            <RoleIllustration role="concierge-celebrating" size={120} />
          </div>
          <StatusBadge tone="signed">
            {waitingOthers || waitingCompany ? "Signed by you" : "Signed"}
          </StatusBadge>
          <h1 className="sp-state-title" style={{ marginTop: 12 }}>
            {justCompleted
              ? payload.documents.length > 1
                ? "Thank you. Your signatures are recorded."
                : "Thank you. Your signature is recorded."
              : waitingCompany
                ? "You have already signed."
                : payload.documents.length > 1
                  ? "These agreements are already signed."
                  : "This agreement is already signed."}
          </h1>
          <p className="sp-state-desc">
            <strong>{payload.package.name}</strong> from <strong>{payload.business.name}</strong>.{" "}
            {waitingOthers
              ? "Your part is complete. Waiting for " +
                waitingOtherClients.map((c) => c.name || clientRoleLabel(c.index, c.role ? Array.from({ length: c.index }, (_, k) => (k === c.index - 1 ? c.role! : "")) : undefined, payload.clients?.length || 1)).join(", ") +
                " to sign. You can return to this same link once everyone has signed to download the finished PDF."
              : waitingCompany
                ? "Your part is complete. " + (payload.documents.length > 1 ? "The agreements are" : "The document is") + " now waiting for " +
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
            <>
              <AgreementNameList
                documents={payload.documents}
                heading={"You signed these " + payload.documents.length + " agreements:"}
              />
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
            </>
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
          {!isEmbed && (
            <p className="sp-state-desc" style={{ marginTop: 16, marginBottom: 0 }}>
              {readSignedInHint() ? (
                <Link to="/app/signed">See the documents you have signed</Link>
              ) : (
                <>
                  Keep the documents you sign. <Link to="/signup?next=/app/signed">Create an account</Link>
                  {" or "}
                  <Link to="/login?next=/app/signed">sign in</Link>.
                </>
              )}
            </p>
          )}
        </section>
      </div>,
    );
  }

  // Active signing experience: one agreement opens directly, as before.
  const progressPct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;
  const expiryText = formatDateSAST(payload.package.expiresAt);

  if (!multi) return renderShell(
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
          {payload.business.hasLogo && (
            <p className="sp-biz-logo">
              <img src={resolveApiUrl("/v1/sign/" + encodeURIComponent(code) + "/logo")} alt={payload.business.name + " logo"} />
            </p>
          )}
          <p className="sp-intro-from">
            Sent by <strong>{payload.business.name}</strong>
            {currentClientName ? " for " + currentClientName : ""}
          </p>
          {payload.package.message && (
            <p className="sp-sender-note">{payload.package.message}</p>
          )}
          <Hint as="div" fixed="pages-signpage-ed9e552" className="sp-steps-hint">
            Follow three quick steps: read the agreement below, complete your highlighted boxes,
            and confirm at the bottom to submit.
          </Hint>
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
          currentClientIndex={currentClientIndex}
          clients={payload.clients}
          maskedFields={maskedFieldSet}
          packageDocs={payload.documents}
          packageBlockLookup={payload.packageBlockLookup}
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
        <div style={{ marginTop: 14, paddingTop: 12, borderTop: "1px solid rgba(148, 163, 184, 0.2)" }}>
          {!declineOpen ? (
            <button
              type="button"
              className="sa-btn sa-btn-ghost sa-btn-sm"
              onClick={() => { setDeclineOpen(true); setDeclineErr(""); }}
            >
              Decline to sign
            </button>
          ) : (
            <div>
              <p className="sa-hint" style={{ marginBottom: 8 }}>
                Declining stops this agreement for everyone. You can add a short reason for {payload.business.name}.
              </p>
              <textarea
                className="sa-input"
                rows={2}
                aria-label="Reason for declining (optional)"
                placeholder="Reason for declining (optional)"
                value={declineReason}
                onChange={(e) => setDeclineReason(e.target.value)}
                style={{ width: "100%", marginBottom: 8 }}
              />
              {declineErr && (
                <div className="sp-inline-error" role="alert" style={{ marginBottom: 8 }}>
                  {declineErr}
                </div>
              )}
              <div className="sa-row" style={{ gap: 8 }}>
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={declining}
                  onClick={() => void handleClientDecline()}
                >
                  {declining ? "Declining..." : "Confirm decline"}
                </button>
                <button
                  type="button"
                  className="sa-btn sa-btn-ghost sa-btn-sm"
                  disabled={declining}
                  onClick={() => setDeclineOpen(false)}
                >
                  Cancel
                </button>
              </div>
            </div>
          )}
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
        defaultName={currentClientName || values["fullName"]?.value || ""}
        saving={markSaving}
        error={markDialogError}
        onClose={() => {
          if (!markSaving) setCaptureTarget(null);
        }}
        onApply={handleApplyMark}
      />
    </div>,
  );


  // Several agreements on one link: a list, and one agreement open at a time.
  const docs = payload.documents;
  const n = docs.length;
  const suggested = suggestNextAgreement(statuses);
  const openedCount = statuses.filter((st) => st.opened).length;
  const doneAgreements = statuses.filter((st) => st.state === "done").length;
  const unopenedCount = n - openedCount;
  const missingFields = checklist.filter((it) => !it.done && it.kind !== "consent").length;
  const showList = openIndex === null || openIndex >= n;
  const cur = showList ? -1 : (openIndex as number);
  const nextLabel = nextPendingItem
    ? "Next: " +
      nextPendingItem.label +
      ((nextPendingItem as AgreementItem).docIndex >= 0 && (showList || (nextPendingItem as AgreementItem).docIndex !== cur)
        ? " (" + agreementPosition((nextPendingItem as AgreementItem).docIndex, n) + ")"
        : "")
    : unopenedCount > 0
      ? "Open " + (unopenedCount === 1 ? "the last agreement" : "the " + unopenedCount + " agreements") + " you have not opened yet."
      : "Everything is filled in. Ready to finish.";
  const agreementsLeft = statuses.filter((st) => st.state !== "done").length;

  const guideBar = (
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
          <span className="sp-guide-next-label">{nextLabel}</span>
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
            onClick={() => {
              const it = nextPendingItem as AgreementItem;
              if (it.docIndex >= 0) goToAgreementItem(it.docIndex, it.domId);
              else if (!showList) {
                pendingJumpRef.current = it.domId;
                backToList();
              } else jumpToItem(it.domId);
            }}
          >
            Next item
          </button>
        )}
        {!nextPendingItem && unopenedCount > 0 && suggested >= 0 && (
          <button type="button" className="sa-btn sa-btn-ghost" onClick={() => openAgreement(suggested)}>
            Open next agreement
          </button>
        )}
        {showList ? (
          <button
            type="button"
            className="sa-btn sa-btn-primary"
            onClick={handleSubmitAgreement}
            disabled={submitting}
          >
            {submitting ? "Submitting..." : "Finish"}
          </button>
        ) : (
          <button type="button" className="sa-btn sa-btn-primary" onClick={backToList}>
            All agreements
          </button>
        )}
      </div>
    </div>
  );

  const bulkBar =
    (markStats.initApplied > 0 && markStats.initRemaining > 0) ||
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
    ) : null;

  const banner = submitBanner && (
    <div
      ref={submitErrorRef}
      id="sp-submit-err"
      className="sp-alert-banner"
      role="alert"
      aria-live="assertive"
    >
      {submitBanner}
    </div>
  );

  const dialog = (
    <MarkCaptureDialog
      open={Boolean(captureTarget)}
      kind={captureTarget?.kind || "signature"}
      fieldLabel={
        captureTarget?.field?.label ||
        (captureTarget?.kind === "initials" ? "All remaining initials" : "All remaining signatures")
      }
      defaultName={currentClientName || values["fullName"]?.value || ""}
      saving={markSaving}
      error={markDialogError}
      onClose={() => {
        if (!markSaving) setCaptureTarget(null);
      }}
      onApply={handleApplyMark}
    />
  );

  const live = (
    <div className="sp-visually-hidden" aria-live="polite">
      {liveNote}
    </div>
  );

  if (showList) {
    return renderShell(
      <div className="sp-container">
        {live}
        <section className="sa-card sp-intro-card" aria-labelledby="sp-doc-title">
          <div className="sp-intro-main">
            <div className="sp-intro-badges">
              <StatusBadge tone="pending">Ready to sign</StatusBadge>
              <span className="sp-meta-chip">{n} agreements</span>
              {expiryText && <span className="sp-meta-chip">Expires {expiryText}</span>}
            </div>
            <h1 id="sp-doc-title" className="sp-doc-title" ref={listHeadingRef} tabIndex={-1}>
              {payload.package.name}
            </h1>
            {payload.business.hasLogo && (
              <p className="sp-biz-logo">
                <img src={resolveApiUrl("/v1/sign/" + encodeURIComponent(code) + "/logo")} alt={payload.business.name + " logo"} />
              </p>
            )}
            <p className="sp-intro-from">
              Sent by <strong>{payload.business.name}</strong>
              {currentClientName ? " for " + currentClientName : ""}
            </p>
            {payload.package.message && <p className="sp-sender-note">{payload.package.message}</p>}
            <Hint as="div" fixed="pages-signpage-0aff673" className="sp-steps-hint">
              {payload.business.name} sent you {n} separate agreements to sign. Open each one from the list
              below, read it, and complete your highlighted boxes. Your answers are saved as you go. When every
              agreement is done, finish once at the bottom.
            </Hint>
          </div>
          <div className="sp-intro-side">
            <button
              type="button"
              className="sa-btn sa-btn-ghost sp-pdf-btn"
              onClick={handleOpenPdf}
              disabled={pdfOpening}
            >
              {pdfOpening ? "Opening PDF..." : "Open PDF of all agreements"}
            </button>
            {pdfError && (
              <div className="sp-inline-error" role="alert">
                {pdfError}
              </div>
            )}
          </div>
        </section>

        {guideBar}
        {banner}

        <section className="sa-card sp-agree-list-card" aria-labelledby="sp-agree-list-heading">
          <div className="sp-agree-list-head">
            <h2 id="sp-agree-list-heading" className="sa-card-title">
              Your {n} agreements
            </h2>
            <p className="sa-card-sub">
              {doneAgreements} of {n} done.{" "}
              {suggested >= 0
                ? "Start with " + agreementPosition(suggested, n) + ", " + docs[suggested].name + "."
                : "Every agreement is done. Finish at the bottom of this page."}
            </p>
          </div>
          <ol className="sp-agree-list">
            {statuses.map((st) => {
              const isNext = st.index === suggested;
              const action =
                st.state === "not_opened" ? "Open" : st.state === "done" ? "Open again" : "Continue";
              return (
                <li
                  key={st.index}
                  className={"sp-agree-row is-" + st.state + (isNext ? " is-next" : "")}
                  data-agreement-index={st.index}
                >
                  <span className="sp-agree-num" aria-hidden="true">
                    {st.state === "done" ? "\u2713" : st.index + 1}
                  </span>
                  <div className="sp-agree-main">
                    <span className="sp-agree-pos">
                      {agreementPosition(st.index, n)}
                      {isNext && <span className="sp-agree-next-tag">Do this next</span>}
                    </span>
                    <span className="sp-agree-name" id={"sp-agree-name-" + st.index}>
                      {st.name}
                    </span>
                    <span className={"sp-agree-status is-" + st.state}>
                      {st.state === "done" && <span aria-hidden="true">\u2713 </span>}
                      {st.label}
                      {st.state === "not_opened" && st.total === 0 ? ", nothing to fill in, just read it" : ""}
                    </span>
                  </div>
                  <div className="sp-agree-download" data-agreement-download={st.index}>
                    {payload.package.separateDocumentPdfs && (
                      <button
                        type="button"
                        className="sa-btn sa-btn-ghost sa-btn-sm"
                        disabled={downloadingDocIdx !== null}
                        aria-busy={downloadingDocIdx === st.index}
                        aria-describedby={"sp-agree-name-" + st.index}
                        onClick={() => void handleDownloadAgreementPdf(st.index, st.name)}
                      >
                        {downloadingDocIdx === st.index ? "Preparing..." : "Download PDF"}
                      </button>
                    )}
                  </div>
                  <button
                    type="button"
                    className={"sa-btn " + (isNext ? "sa-btn-primary" : "sa-btn-ghost") + " sp-agree-open"}
                    aria-describedby={"sp-agree-name-" + st.index}
                    onClick={() => openAgreement(st.index)}
                  >
                    {action}
                    <span className="sp-visually-hidden"> {agreementPosition(st.index, n)}</span>
                  </button>
                </li>
              );
            })}
          </ol>
        </section>

        <section className="sa-card sp-consent-card" id="sign-consent-box" aria-labelledby="sp-consent-heading">
          <h2 id="sp-consent-heading" className="sa-card-title">
            Finish and sign all {n} agreements
          </h2>
          <p className="sa-card-sub">
            When you click Finish, you sign all {n} of these agreements together:
          </p>
          <ol className="sp-finish-list">
            {statuses.map((st) => (
              <li key={st.index}>
                <span className="sp-finish-name">{st.name}</span>
                <span className={"sp-agree-status is-" + st.state}>{st.label}</span>
              </li>
            ))}
          </ol>
          <p className="sa-card-sub">
            {agreementsLeft === 0
              ? "Every agreement is done. Tick the box below to confirm electronic signing, then click Finish."
              : "Before you finish: " +
                (unopenedCount > 0
                  ? unopenedCount + (unopenedCount === 1 ? " agreement is" : " agreements are") + " not opened yet"
                  : "") +
                (unopenedCount > 0 && missingFields > 0 ? ", and " : "") +
                (missingFields > 0
                  ? missingFields + (missingFields === 1 ? " item is" : " items are") + " still to complete"
                  : "") +
                ". Open each agreement from the list above to finish it."}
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
              I have read all {n} agreements listed above and I agree to sign them electronically under the
              South African Electronic Communications and Transactions Act (Act 25 of 2002).
            </span>
          </label>

          {(consentError || (forceShowErrors && !consented)) && (
            <div id="sp-consent-err" className="sp-inline-error" role="alert">
              {consentError || "Please tick the box above to confirm that you agree to sign electronically."}
            </div>
          )}

          <div className="sp-submit-row">
            <div className="sp-submit-summary">
              {doneAgreements} of {n} agreements done.
            </div>
            <button
              type="button"
              className="sa-btn sa-btn-primary sp-submit-btn"
              aria-describedby={submitBanner ? "sp-submit-err" : undefined}
              onClick={handleSubmitAgreement}
              disabled={submitting}
            >
              {submitting ? "Submitting agreements..." : "Finish and sign all " + n + " agreements"}
            </button>
          </div>
        </section>
        {dialog}
      </div>,
    );
  }

  const curStatus = statuses[cur];
  const curItems = agreementItems[cur] || [];
  const curLeft = curItems.filter((it) => !it.done).length;
  return renderShell(
    <div className="sp-container">
      {live}
      <section className="sa-card sp-agree-head" aria-labelledby="sp-agree-title">
        <button type="button" className="sp-agree-back" onClick={backToList}>
          <span aria-hidden="true">&larr;</span> All {n} agreements
        </button>
        <p className="sp-agree-pos sp-agree-head-pos">
          {agreementPosition(cur, n)}
          <span className={"sp-agree-status is-" + (curStatus ? curStatus.state : "") }>
            {curStatus && curStatus.state === "done" ? "Done" : curItems.length === 0 ? "Nothing to fill in" : curLeft + (curLeft === 1 ? " item" : " items") + " left"}
          </span>
        </p>
        <h1 id="sp-agree-title" className="sp-doc-title" ref={agreeHeadingRef} tabIndex={-1}>
          {docs[cur].name}
        </h1>
        {payload.business.hasLogo && (
          <p className="sp-biz-logo">
            <img src={resolveApiUrl("/v1/sign/" + encodeURIComponent(code) + "/logo")} alt={payload.business.name + " logo"} />
          </p>
        )}
        <p className="sp-intro-from">
          Sent by <strong>{payload.business.name}</strong>
          {currentClientName ? " for " + currentClientName : ""}
        </p>
        <Hint as="div" fixed="pages-signpage-3d6350e" className="sp-steps-hint">
          {curItems.length === 0
            ? "Read this agreement. There is nothing to fill in here. Then go on to the next agreement, or back to the list."
            : "Read this agreement and complete your highlighted boxes. Your answers are saved as you go. Then go on to the next agreement, or back to the list."}
        </Hint>
      </section>

      {guideBar}
      {banner}
      {bulkBar}

      <div className="sp-docs-stack">
        <DocumentPaper
          key={cur}
          doc={docs[cur]}
          docNumber={cur + 1}
          totalDocs={n}
          scopePerAgreement
          businessName={payload.business.name}
          currentClientIndex={currentClientIndex}
          clients={payload.clients}
          maskedFields={maskedFieldSet}
          packageDocs={payload.documents}
          packageBlockLookup={payload.packageBlockLookup}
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
      </div>

      <nav className="sa-card sp-agree-nav" aria-label="Move between agreements">
        <button
          type="button"
          className="sa-btn sa-btn-ghost"
          onClick={() => openAgreement(cur - 1)}
          disabled={cur === 0}
        >
          <span aria-hidden="true">&larr;</span> Previous
        </button>
        <button type="button" className="sa-btn sa-btn-ghost" onClick={backToList}>
          All agreements
        </button>
        {cur < n - 1 ? (
          <button type="button" className="sa-btn sa-btn-primary" onClick={() => openAgreement(cur + 1)}>
            Next <span aria-hidden="true">&rarr;</span>
          </button>
        ) : (
          <button type="button" className="sa-btn sa-btn-primary" onClick={backToList}>
            Back to the list to finish
          </button>
        )}
      </nav>
      {dialog}
    </div>,
  );
}

function AgreementNameList({ documents, heading }: { documents: { name: string }[]; heading: string }) {
  if (documents.length < 2) return null;
  return (
    <div className="sp-state-agreements">
      <p className="sp-state-agreements-heading">{heading}</p>
      <ol className="sp-state-agreements-list">
        {documents.map((d, i) => (
          <li key={i}>{d.name}</li>
        ))}
      </ol>
    </div>
  );
}

type MountedPortalSlot = PreparedSlot & { el: HTMLElement };

function DocumentPaper({
  doc,
  docNumber,
  totalDocs,
  businessName,
  currentClientIndex = 1,
  clients,
  maskedFields,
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
  scopePerAgreement = false,
  packageDocs,
  packageBlockLookup = false,
}: {
  doc: SignDocument;
  packageDocs?: SignDocument[];
  packageBlockLookup?: boolean;
  docNumber: number;
  totalDocs: number;
  scopePerAgreement?: boolean;
  businessName: string;
  currentClientIndex?: number;
  clients?: SignClientSummary[];
  maskedFields?: Set<string>;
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

  const ownFieldIds = useMemo(
    () => new Set(doc.fields.map((f) => f.id)),
    [knownFieldIdsKey],
  );
  const shared = useMemo(
    () => (packageBlockLookup && packageDocs ? sharedBlocksFor(doc.fields, packageDocs) : null),
    [packageBlockLookup, packageDocs, doc.fields],
  );
  const knownFieldIds = ownFieldIds;
  const markFieldIds = useMemo(
    () => new Set(doc.fields.filter((f) => isMarkType(f.type)).map((f) => f.id)),
    [doc.fields],
  );
  const headerFooterIds = shared ? shared.headerFooterIds : ownFieldIds;
  // Only the values of blocks shared from other agreements matter for the body,
  // so typing in this agreement's own boxes never rebuilds the body.
  const sharedValuesKey = shared
    ? Array.from(shared.bodyText.keys()).map((id) => id + "=" + (values[id]?.value || "")).join("\u0000")
    : "";
  const bodyHtml = useMemo(
    () => (shared ? fillSharedBodyCodes(doc.bodyHtml, shared.bodyText, values) : doc.bodyHtml),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [doc.bodyHtml, shared, sharedValuesKey],
  );

  // Header and footer: substitute known field tokens (company/filled values), never show raw tokens
  const cleanHeader = useMemo(
    () => renderStaticDocumentHtml(doc.headerHtml, headerFooterIds, values, marks),
    [doc.headerHtml, headerFooterIds, values, marks],
  );
  const preparedFooter = useMemo(
    () => prepareDocumentHtml(stripPagePlaceholder(doc.footerHtml), headerFooterIds, markFieldIds),
    [doc.footerHtml, headerFooterIds, markFieldIds],
  );

  // Body HTML: sanitised and tokenized ONCE per document/fields definition.
  // Does NOT depend on values/marks so typing never resets the DOM or drops focus.
  const preparedBody = useMemo(
    () => prepareDocumentHtml(bodyHtml, knownFieldIds, markFieldIds),
    [bodyHtml, knownFieldIds, markFieldIds],
  );

  const bodyRef = useRef<HTMLDivElement | null>(null);
  const footerRef = useRef<HTMLElement | null>(null);
  const [portalSlots, setPortalSlots] = useState<MountedPortalSlot[]>([]);
  const paperRef = useRef<HTMLElement | null>(null);
  useFitFloatingBlocks(paperRef, [portalSlots, preparedBody, preparedFooter]);

  useLayoutEffect(() => {
    const mounted: MountedPortalSlot[] = [];
    const mount = (container: HTMLElement | null, prepared: { html: string; slots: PreparedSlot[] }) => {
      if (!container) return;
      container.innerHTML = prepared.html;
      const slotById = new Map<string, PreparedSlot>();
      for (const s of prepared.slots) slotById.set(s.slotId, s);
      const nodes = container.querySelectorAll<HTMLElement>("[data-sp-slot]");
      for (const el of Array.from(nodes)) {
        const sid = el.getAttribute("data-sp-slot") || "";
        const meta = slotById.get(sid);
        if (meta) {
          const field = fieldsById.get(meta.fieldId);
          if (meta.placed && field && isMarkType(field.type)) {
            el.setAttribute("data-placed", "1");
            el.setAttribute("data-mark", field.type === "initials" ? "initials" : "signature");
            el.style.left = (meta.placeDx || 0) + "mm";
            el.style.top = (meta.placeDy || 0) + "mm";
          }
          mounted.push({ ...meta, el });
        }
      }
    };
    mount(bodyRef.current, preparedBody);
    mount(footerRef.current, preparedFooter);
    setPortalSlots(mounted);
  }, [preparedBody, preparedFooter, fieldsById]);

  const unplacedFields = useMemo(
    () => doc.fields.filter((f) => !preparedBody.placedFieldIds.has(f.id) && !preparedFooter.placedFieldIds.has(f.id)),
    [doc.fields, preparedBody.placedFieldIds, preparedFooter.placedFieldIds],
  );

  return (
    <article ref={paperRef} className="sp-paper" aria-label={doc.name}>
      {totalDocs > 1 && !scopePerAgreement && (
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
        const domId = fieldDomId(field.id, docNumber - 1, scopePerAgreement, slot.occurrence);
        const fIdx = partyClientIndex(field.party);
        const isOtherClient = !isCoParty(field.party) && fIdx !== currentClientIndex;
        const otherClient = isOtherClient ? (clients || []).find((c) => c.index === fIdx) : undefined;
        const otherLabel = isOtherClient
          ? (otherClient?.name || clientRoleLabel(fIdx, doc.clientRoles, Math.max(doc.clientCount || 1, (clients || []).length)))
          : undefined;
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
            otherSignerLabel={otherLabel}
            maskedForPrivacy={Boolean(maskedFields?.has(field.id))}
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
            {unplacedFields.map((field) => {
              const fIdx = partyClientIndex(field.party);
              const isOtherClient = !isCoParty(field.party) && fIdx !== currentClientIndex;
              const otherClient = isOtherClient ? (clients || []).find((c) => c.index === fIdx) : undefined;
              const otherLabel = isOtherClient
                ? (otherClient?.name || clientRoleLabel(fIdx, doc.clientRoles, Math.max(doc.clientCount || 1, (clients || []).length)))
                : undefined;
              return (
                <SignFieldControl
                  key={field.id}
                  field={field}
                  domId={scopePerAgreement ? fieldDomId(field.id, docNumber - 1, true) : undefined}
                  display="block"
                  fieldValue={values[field.id]}
                  appliedMark={marksByField.get(field.id)}
                  saveState={fieldSaveState[field.id] || "idle"}
                  saveError={fieldSaveError[field.id]}
                  forceShowError={forceShowErrors}
                  businessName={businessName}
                  otherSignerLabel={otherLabel}
                  maskedForPrivacy={Boolean(maskedFields?.has(field.id))}
                  disabled={disabled}
                  onChangeValue={onChangeValue}
                  onCommitValue={onCommitValue}
                  onOpenMark={onOpenMark}
                />
              );
            })}
          </div>
        </section>
      )}

      {preparedFooter.html && (
        <footer
          ref={footerRef}
          className="sp-paper-footer sp-prose"
        />
      )}
    </article>
  );
}

function stripPagePlaceholder(html: string): string {
  if (!html) return "";
  let out = html.replace(/\s*[|·•/-]\s*Page\s+X\s+of\s+Y\b/gi, "");
  out = out.replace(/\bPage\s+X\s+of\s+Y\s*[|·•/-]\s*/gi, "");
  out = out.replace(/\bPage\s+X\s+of\s+Y\b/gi, "");
  return out;
}
