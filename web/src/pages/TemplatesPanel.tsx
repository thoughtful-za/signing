import { PublicHandleIcon, templateIsPublic } from "../components/PublicHandleIcon";
import { useEditorExpandedFlag } from "../editor/EditorSplit";
import { Suspense, lazy, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { IMPORT_SIZE_MESSAGE, importTemplateFile, MAX_UPLOAD_BYTES } from "../editor/importFile";
import { ApiError } from "../api";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { normalizeTemplate, normalizeTemplates } from "../lists";
import { EmptyState, RoleIllustration } from "../components/AppUI";
import { focusSoon } from "../formFocus";
import { Field, Member, Template, TemplateComment, TemplateVersion } from "../types";
import { TemplateCommentsTab, TemplateVersionsTab } from "../editor/TemplateReviewPanel";
import { SaveVersionDialog } from "../editor/SaveVersionDialog";
import { applySuggestionToHtml } from "../lib/templateDiff";
import { applyPlacementToFields, isMarkType } from "../markPlace";
import {
  MAX_CLIENT_COUNT,
  effectiveClientCount,
  orphanedFieldsForCount,
  partyBadgeText,
  partyClientIndex,
} from "../clientParty";
import { TemplateSharePreview } from "./TemplateSharePreview";
import { TemplatePermalinkCard } from "./TemplatePermalinkCard";
import "./TemplatesPanel.css";
import Hint, { useHintState } from "../components/Hint";

// The document editor (with its HTML parser) loads only when a template is opened.
const TemplateEditor = lazy(() => import("../editor/TemplateEditor"));

type TemplateRow = Template & { archived?: boolean; updatedAt?: string; htmlOmitted?: boolean };

const DIRTY_FLAG = "sgTemplateDirty";
const LEAVE_MSG = "You have unsaved changes to this template. Leave without saving?";

function defaultTemplate(): Template {
  return {
    id: "",
    name: "New template",
    kind: "html",
    headerHtml: "",
    bodyHtml: "Agreement between the parties.",
    footerHtml: "Page X of Y",
    clientCount: 1,
    clientRoles: [],
    viewableByTitles: [],
    signingTitles: [],
    autoSign: true,
    expiryDays: 0,
    requireInitialsEveryPage: true,
    initialsCorner: "bottom-right",
    excludeFinalSignaturePage: true,
    allowComments: false,
    fields: [
      { id: "sig", type: "signature", label: "Signature", party: "client", maxLength: 0, safeForAutoSign: false },
      { id: "ini", type: "initials", label: "Initials", party: "client", maxLength: 0, safeForAutoSign: false },
      { id: "co_sig", type: "signature", label: "Business signature", party: "company", maxLength: 0, safeForAutoSign: false },
    ],
  };
}

function snapshot(t: Template): string {
  return JSON.stringify(normalizeTemplate(t));
}

function formatUpdated(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleDateString("en-ZA", { timeZone: "Africa/Johannesburg", day: "numeric", month: "short", year: "numeric" });
}

function isArchived(t: Template): boolean {
  return Boolean((t as TemplateRow).archived);
}

/** True when leaving the Templates editor is allowed (asks first if there are unsaved changes). */
export function confirmLeaveTemplateEditor(): boolean {
  if (typeof document === "undefined" || document.body.dataset[DIRTY_FLAG] !== "1") return true;
  const ok = window.confirm(LEAVE_MSG);
  if (ok) delete document.body.dataset[DIRTY_FLAG];
  return ok;
}

export function TemplatesPanel({ businessId, actorRole }: { businessId: string; actorRole?: string }) {
  const [searchParams, setSearchParams] = useSearchParams();
  const templateParam = searchParams.get("template") || "";
  const inDetail = templateParam !== "";
  const canManage = !actorRole || actorRole === "Admin" || actorRole === "Manager";

  const [businessExpiry, setBusinessExpiry] = useState(0);
  const [businessHandle, setBusinessHandle] = useState("");
  const [teamTitles, setTeamTitles] = useState<string[]>([]);
  useEffect(() => {
    let cancelled = false;
    api<{ members: { title?: string; status?: string }[] }>(`/api/v1/businesses/${businessId}/members`)
      .then((r) => {
        if (cancelled) return;
        const seen = new Set<string>();
        const out: string[] = [];
        for (const m of r.members || []) {
          const t = (m.title || "").trim();
          if (!t || seen.has(t.toLowerCase())) continue;
          seen.add(t.toLowerCase());
          out.push(t);
        }
        out.sort((a, b) => a.localeCompare(b));
        setTeamTitles(out);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [businessId]);


  const [templates, setTemplates] = useState<Template[]>([]);
  const [listLoaded, setListLoaded] = useState(false);
  const [listError, setListError] = useState("");
  const [limitHit, setLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");
  const [listStatus, setListStatus] = useHintState("");
  const [query, setQuery] = useState("");
  const [previewOn, setPreviewOn] = useState<Record<string, boolean>>({});
  const [current, setCurrent] = useState<Template>(defaultTemplate);
  const fieldUndo = useRef<Field[][]>([]);
  const fieldRedo = useRef<Field[][]>([]);
  const fieldsNow = useRef<Field[]>([]);
  fieldsNow.current = current.fields;

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== "z") return;
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || t.closest("[contenteditable=true]") || t.closest("input, textarea"))) return;
      if (e.shiftKey) {
        const next = fieldRedo.current.pop();
        if (!next) return;
        e.preventDefault();
        fieldUndo.current.push(fieldsNow.current.map((f) => ({ ...f })));
        setCurrent((c) => ({ ...c, fields: next }));
        return;
      }
      const prev = fieldUndo.current.pop();
      if (!prev) return;
      e.preventDefault();
      fieldRedo.current.push(fieldsNow.current.map((f) => ({ ...f })));
      setCurrent((c) => ({ ...c, fields: prev }));
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);


  const [baseline, setBaseline] = useState<string>(() => snapshot(defaultTemplate()));
  const [notFound, setNotFound] = useState(false);
  const [panel, setPanel] = useState(true);
  const editorExpanded = useEditorExpandedFlag();
  // Settings can only be hidden in Fill the window and Full screen.
  const settingsShown = panel || !editorExpanded;
  const [selectedFieldId, setSelectedFieldId] = useState<string | null>(null);
  const hideSettingsRef = useRef<HTMLButtonElement>(null);
  const showSettingsRef = useRef<HTMLButtonElement>(null);
  const settingsTogglePending = useRef(false);
  const loadedFor = useRef<string | null>(null);
  const lastParam = useRef(templateParam);
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (!editorExpanded && !panel) {
      settingsTogglePending.current = false;
      setPanel(true);
    }
  }, [editorExpanded, panel]);

  useEffect(() => {
    const show = () => setPanel(true);
    window.addEventListener("sg-editor-open-insert", show);
    return () => window.removeEventListener("sg-editor-open-insert", show);
  }, []);

  function toggleSettings() {
    if (!editorExpanded) return;
    settingsTogglePending.current = true;
    setPanel((v) => !v);
  }

  // After Hide settings or Show settings, move keyboard focus to the button that replaced it.
  useEffect(() => {
    if (!settingsTogglePending.current) return;
    settingsTogglePending.current = false;
    const target = panel ? hideSettingsRef.current : showSettingsRef.current;
    target?.focus({ preventScroll: true });
  }, [panel]);

  // Clicking a yellow block opens that block's settings so it can be edited.
  useEffect(() => {
    if (!selectedFieldId) return;
    setPanel(true);
  }, [selectedFieldId]);
  const [saving, setSaving] = useState(false);
  const [busyAction, setBusyAction] = useState<"" | "save" | "publish" | "unpublish">("");
  const [savedMsg, setSavedMsg] = useHintState("");
  const [error, setError] = useState("");
  const [publishProblems, setPublishProblems] = useState<string[]>([]);
  const [rightTab, setRightTab] = useState<"settings" | "comments" | "versions">("settings");
  const [comments, setComments] = useState<TemplateComment[]>([]);
  const [commentsLoading, setCommentsLoading] = useState(false);
  const [versions, setVersions] = useState<TemplateVersion[]>([]);
  const [versionsLoading, setVersionsLoading] = useState(false);
  const [saveVersionOpen, setSaveVersionOpen] = useState(false);
  const [saveVersionBusy, setSaveVersionBusy] = useState(false);
  const [saveVersionErr, setSaveVersionErr] = useState("");
  const [restoringVersion, setRestoringVersion] = useState<number | null>(null);

  const loadComments = async (tid = current.id) => {
    if (!tid) { setComments([]); return; }
    setCommentsLoading(true);
    try {
      const res = await api<{ comments: TemplateComment[]; openCount: number }>(`/api/v1/businesses/${businessId}/templates/${tid}/comments`);
      setComments(res.comments || []);
    } catch {
      /* non-fatal */
    } finally {
      setCommentsLoading(false);
    }
  };

  const loadVersions = async (tid = current.id) => {
    if (!tid) { setVersions([]); return; }
    setVersionsLoading(true);
    try {
      const res = await api<{ versions: TemplateVersion[] }>(`/api/v1/businesses/${businessId}/templates/${tid}/versions`);
      setVersions(res.versions || []);
    } catch {
      /* non-fatal */
    } finally {
      setVersionsLoading(false);
    }
  };

  useEffect(() => {
    if (current.id) {
      void loadComments(current.id);
      void loadVersions(current.id);
    } else {
      setComments([]);
      setVersions([]);
      setRightTab("settings");
    }
  }, [businessId, current.id]);

  const applySuggestionToCurrent = (comment: TemplateComment, replacementText: string): boolean => {
    const quote = comment.anchor?.quote || "";
    if (!quote) return false;
    const part = comment.anchor?.part || "bodyHtml";
    let didReplace = false;
    setCurrent((prev) => {
      const tryPart = (key: "headerHtml" | "bodyHtml" | "footerHtml") => {
        const res = applySuggestionToHtml(prev[key] || "", quote, replacementText);
        if (res.replaced) {
          didReplace = true;
          return { ...prev, [key]: res.html };
        }
        return null;
      };
      return tryPart(part) || tryPart("bodyHtml") || tryPart("headerHtml") || tryPart("footerHtml") || prev;
    });
    if (didReplace) {
      setEditorKey((k) => k + 1);
    }
    return didReplace;
  };

  const saveAsNewVersion = async (opts: { changeKind: "major" | "minor"; label: string; note: string }) => {
    if (!current.id || saveVersionBusy) return;
    setSaveVersionBusy(true);
    setSaveVersionErr("");
    try {
      const res = await api<{ template: Template; version: TemplateVersion }>(
        `/api/v1/businesses/${businessId}/templates/${current.id}/versions`,
        {
          method: "POST",
          body: JSON.stringify({
            changeKind: opts.changeKind,
            label: opts.label,
            note: opts.note,
            template: current,
          }),
        }
      );
      const saved = normalizeTemplate(res.template);
      setCurrent(saved);
      setBaseline(snapshot(saved));
      setTemplates((list) => list.map((item) => (item.id === saved.id ? saved : item)));
      setSaveVersionOpen(false);
      setSavedMsg(`Saved as ${res.version.label}`);
      await Promise.all([loadVersions(saved.id), loadComments(saved.id)]);
    } catch (ex) {
      setSaveVersionErr(ex instanceof Error ? ex.message : "Could not save new version");
    } finally {
      setSaveVersionBusy(false);
    }
  };

  const restoreVersion = async (v: TemplateVersion) => {
    if (!current.id || restoringVersion !== null) return;
    setRestoringVersion(v.versionNumber);
    setError("");
    try {
      const res = await api<{ template: Template; version: TemplateVersion }>(
        `/api/v1/businesses/${businessId}/templates/${current.id}/versions/${v.versionNumber}/restore`,
        { method: "POST", body: JSON.stringify({}) }
      );
      const saved = normalizeTemplate(res.template);
      setCurrent(saved);
      setBaseline(snapshot(saved));
      setEditorKey((k) => k + 1);
      setTemplates((list) => list.map((item) => (item.id === saved.id ? saved : item)));
      setSavedMsg(`Restored ${v.label} as ${res.version.label}`);
      await Promise.all([loadVersions(saved.id), loadComments(saved.id)]);
    } catch (ex) {
      setError(ex instanceof Error ? ex.message : "Could not restore version");
    } finally {
      setRestoringVersion(null);
    }
  };
  const [settingsPortalTarget, setSettingsPortalTarget] = useState<HTMLElement | null>(null);
  useEffect(() => {
    const find = () => {
      const slot = document.getElementById("sg-template-options-slot");
      setSettingsPortalTarget((cur) => (cur === slot ? cur : slot));
    };
    find();
    const mo = new MutationObserver(find);
    mo.observe(document.body, { childList: true, subtree: true });
    return () => mo.disconnect();
  }, []);
  const [archiveBusy, setArchiveBusy] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [orphanBlockMsg, setOrphanBlockMsg] = useState<{ targetCount: number; blocks: Array<{ id: string; label: string; party: string }> } | null>(null);
  const [members, setMembers] = useState<Member[]>([]);
  const [ownSpecimen, setOwnSpecimen] = useState<{ signaturePng: string; initialsPng: string; userId: string } | null>(null);
  // Bumped when a different template is opened or a new one started.
  const [editorKey, setEditorKey] = useState("new-0");
  const editorSeq = useRef(0);
  function bumpEditorKey(id: string) {
    editorSeq.current += 1;
    setEditorKey((id || "new") + "-" + editorSeq.current);
    setSelectedFieldId(null);
  }

  const dirty = loadedFor.current !== null && !notFound && snapshot(current) !== baseline;
  const dirtyRef = useRef(dirty);
  dirtyRef.current = dirty;

  // Share the unsaved state with the workspace tabs, and warn before closing or reloading the page.
  useEffect(() => {
    if (dirty) document.body.dataset[DIRTY_FLAG] = "1";
    else delete document.body.dataset[DIRTY_FLAG];
    return () => {
      delete document.body.dataset[DIRTY_FLAG];
    };
  }, [dirty]);
  useEffect(() => {
    const onBefore = (e: BeforeUnloadEvent) => {
      if (!dirtyRef.current) return;
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", onBefore);
    return () => window.removeEventListener("beforeunload", onBefore);
  }, []);

  async function loadTemplates() {
    const r = await api<{ templates: Template[] }>(`/api/v1/businesses/${businessId}/templates`);
    const list = normalizeTemplates(r.templates);
    setTemplates(list);
    setListLoaded(true);
    return list;
  }

  useEffect(() => {
    setListLoaded(false);
    loadTemplates().catch((e) => {
      setListError((e as Error).message || "Could not load templates.");
      setListLoaded(true);
    });
    api<{ business: { defaultExpiryDays: number; handle?: string } }>(`/api/v1/businesses/${businessId}`)
      .then((r) => {
        setBusinessExpiry(r.business.defaultExpiryDays || 30);
        setBusinessHandle(r.business.handle || "");
      })
      .catch(() => {
        setBusinessExpiry(0);
        setBusinessHandle("");
      });
    api<{ members: Member[] }>(`/api/v1/businesses/${businessId}/members`)
      .then((r) => setMembers(r.members || []))
      .catch(() => setMembers([]));
    api<{ signaturePng: string; initialsPng: string; userId: string }>(`/api/v1/businesses/${businessId}/specimen`)
      .then((r) => setOwnSpecimen({ signaturePng: r.signaturePng || "", initialsPng: r.initialsPng || "", userId: r.userId || "" }))
      .catch(() => setOwnSpecimen(null));
  }, [businessId]);

  // Preview link status for the list (read only, one GET per saved template).
  const previewKey = templates.filter((t) => t.id && !isArchived(t)).map((t) => t.id).join(",");
  useEffect(() => {
    if (inDetail || !previewKey) return;
    let cancelled = false;
    const ids = previewKey.split(",");
    Promise.all(
      ids.map((tid) =>
        api<{ previewLink: { enabled: boolean } }>(`/api/v1/businesses/${businessId}/templates/${tid}/preview-link`)
          .then((r) => [tid, Boolean(r.previewLink?.enabled)] as const)
          .catch(() => [tid, false] as const),
      ),
    ).then((pairs) => {
      if (!cancelled) setPreviewOn(Object.fromEntries(pairs));
    });
    return () => {
      cancelled = true;
    };
  }, [businessId, previewKey, inDetail]);

  function openTemplate(t: Template, key: string) {
    const n = normalizeTemplate(t);
    setCurrent(n);
    setBaseline(snapshot(n));
    bumpEditorKey(n.id);
    setSavedMsg("");
    setError("");
    setNotFound(false);
    setConfirmArchive(false);
    setOrphanBlockMsg(null);
    loadedFor.current = key;
  }

  // Open the template named in the URL (or a new one), so refresh, Back and Forward all work.
  useEffect(() => {
    const prev = lastParam.current;
    lastParam.current = templateParam;
    if (!templateParam) {
      // Browser Back or Forward returned to the list.
      if (prev && loadedFor.current && dirtyRef.current && !window.confirm(LEAVE_MSG)) {
        setSearchParams({ tab: "templates", template: prev }, { replace: true });
        lastParam.current = prev;
        return;
      }
      loadedFor.current = null;
      setNotFound(false);
      return;
    }
    if (loadedFor.current === templateParam) return;
    if (templateParam === "new") {
      openTemplate(defaultTemplate(), "new");
      focusSoon(() => document.getElementById("tpl-name"));
      return;
    }
    if (!listLoaded) return;
    const found = templates.find((t) => t.id === templateParam) as TemplateRow | undefined;
    if (!found) {
      setNotFound(true);
      loadedFor.current = templateParam;
      return;
    }
    if (found.htmlOmitted) {
      // The list left out the HTML because it was too large. Load the full template.
      const want = templateParam;
      loadedFor.current = want;
      api<{ template: Template }>("/api/v1/businesses/" + businessId + "/templates/" + want)
        .then((res) => {
          if (loadedFor.current === want) openTemplate(res.template, want);
        })
        .catch((e) => {
          setListError((e as Error).message || "Could not open this template.");
        });
      return;
    }
    openTemplate(found, templateParam);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [templateParam, listLoaded, templates]);

  function backToList() {
    if (dirty && !window.confirm(LEAVE_MSG)) return;
    delete document.body.dataset[DIRTY_FLAG];
    // Mark the edits as kept-or-discarded so the URL change below does not ask again.
    setBaseline(snapshot(current));
    dirtyRef.current = false;
    setSearchParams({ tab: "templates" });
  }

  async function saveDraft(): Promise<Template | null> {
    if (!current.name.trim()) {
      setError("Give this template a name before saving.");
      focusSoon(() => document.getElementById("tpl-name"));
      return null;
    }
    const path = current.id
      ? `/api/v1/businesses/${businessId}/templates/${current.id}`
      : `/api/v1/businesses/${businessId}/templates`;
    const placedFields = applyPlacementToFields(current.fields, [current.headerHtml, current.bodyHtml, current.footerHtml]);
    const res = await api<{ template: Template }>(path, {
      method: current.id ? "PUT" : "POST",
      body: JSON.stringify({ ...current, fields: placedFields, saveAsDraft: true }),
    });
    const saved = normalizeTemplate(res.template);
    setCurrent(saved);
    setBaseline(snapshot(saved));
    if (saved.id && templateParam !== saved.id) {
      loadedFor.current = saved.id;
      lastParam.current = saved.id;
      setSearchParams({ tab: "templates", template: saved.id }, { replace: true });
    }
    await loadTemplates();
    return saved;
  }

  async function publish() {
    if (saving) return;
    setError("");
    setSavedMsg("");
    setPublishProblems([]);
    setLimitHit("");
    if (!current.name.trim()) {
      setError("Give this template a name before publishing.");
      focusSoon(() => document.getElementById("tpl-name"));
      return;
    }
    setSaving(true);
    setBusyAction("publish");
    try {
      const saved = await saveDraft();
      if (!saved) return;
      const pub = await api<{ template: Template }>(`/api/v1/businesses/${businessId}/templates/${saved.id}/publish`, {
        method: "POST",
        body: "{}",
      });
      const published = normalizeTemplate(pub.template);
      setCurrent(published);
      setBaseline(snapshot(published));
      setSavedMsg("Template published. Your team can use it for new packages.");
      await loadTemplates();
    } catch (err) {
      const apiErr = err as ApiError;
      if (apiErr.problems && apiErr.problems.length) {
        // The problem list already says the template is not ready to publish.
        // Do not repeat that sentence as a separate error.
        setPublishProblems(apiErr.problems);
        requestAnimationFrame(() => {
          const target = document.getElementById("tpl-publish-problems");
          target?.scrollIntoView({ block: "center", behavior: "smooth" });
        });
      }
      if (!(apiErr.problems && apiErr.problems.length)) {
        setError(apiErr.message || "Could not publish this template.");
      }
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
    } finally {
      setSaving(false);
      setBusyAction("");
    }
  }

  async function unpublish() {
    if (!current.id || saving || !canManage) return;
    setSaving(true);
    setBusyAction("unpublish");
    setError("");
    setSavedMsg("");
    try {
      const res = await api<{ template: Template }>(`/api/v1/businesses/${businessId}/templates/${current.id}/unpublish`, {
        method: "POST",
        body: "{}",
      });
      const saved = normalizeTemplate(res.template);
      setCurrent(saved);
      setBaseline(snapshot(saved));
      setSavedMsg("Template unpublished. It is a draft again, so it cannot be used for new packages until you publish it.");
      await loadTemplates();
    } catch (err) {
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not unpublish this template.");
    } finally {
      setSaving(false);
      setBusyAction("");
    }
  }

  async function save() {
    if (saving) return;
    setError("");
    setSavedMsg("");
    setPublishProblems([]);
    setLimitHit("");
    if (!current.name.trim()) {
      setError("Give this template a name before saving.");
      focusSoon(() => document.getElementById("tpl-name"));
      return;
    }
    setSaving(true);
    setBusyAction("save");
    try {
      await saveDraft();
    } catch (err) {
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not save this template.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
    } finally {
      setSaving(false);
      setBusyAction("");
    }
  }

  async function archiveCurrent() {
    if (!current.id || archiveBusy) return;
    setArchiveBusy(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/templates/${current.id}/archive`, { method: "POST", body: "{}" });
      const next = { ...current, archived: true } as Template;
      setCurrent(next);
      setBaseline(snapshot(next));
      setConfirmArchive(false);
      setSavedMsg("Template archived. It no longer appears when your team makes a package.");
      await loadTemplates();
    } catch (err) {
      setError((err as Error).message || "Could not archive this template.");
    } finally {
      setArchiveBusy(false);
    }
  }

  async function unarchiveCurrent() {
    if (!current.id || archiveBusy) return;
    setArchiveBusy(true);
    setError("");
    try {
      const body = { ...current, archived: false, saveAsDraft: true };
      const res = await api<{ template: Template }>(`/api/v1/businesses/${businessId}/templates/${current.id}`, {
        method: "PUT",
        body: JSON.stringify(body),
      });
      const saved = normalizeTemplate(res.template);
      setCurrent(saved);
      setBaseline(snapshot(saved));
      setSavedMsg("Template unarchived. Your team can use it for packages again.");
      await loadTemplates();
    } catch (err) {
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not unarchive this template.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
    } finally {
      setArchiveBusy(false);
    }
  }

  const currentClientCount = effectiveClientCount(current.clientCount, current.fields);
  const currentClientRoles = current.clientRoles || [];

  function handleClientCountChange(nextCount: number) {
    const orphans = orphanedFieldsForCount(current.fields, nextCount);
    if (orphans.length > 0) {
      setOrphanBlockMsg({
        targetCount: nextCount,
        blocks: orphans.map((f) => ({ id: f.id, label: f.label || f.id, party: f.party })),
      });
      return;
    }
    setOrphanBlockMsg(null);
    const nextRoles = currentClientRoles.slice(0, nextCount);
    setCurrent({ ...current, clientCount: nextCount, clientRoles: nextRoles });
  }

  function reassignOrphansAndLower() {
    if (!orphanBlockMsg) return;
    const { targetCount } = orphanBlockMsg;
    const nextFields = current.fields.map((f) =>
      partyClientIndex(f.party) > targetCount ? { ...f, party: "client" } : f,
    );
    setOrphanBlockMsg(null);
    setCurrent({
      ...current,
      clientCount: targetCount,
      clientRoles: currentClientRoles.slice(0, targetCount),
      fields: nextFields,
    });
  }

  function addFieldFromEditor(field: Field) {
    setCurrent((c) => (c.fields.some((f) => f.id === field.id) ? c : { ...c, fields: [...c.fields, field] }));
  }

  function removeFieldFromEditor(id: string) {
    setCurrent((c) => ({ ...c, fields: c.fields.filter((f) => f.id !== id) }));
    setOrphanBlockMsg(null);
  }

  if (!inDetail) {
    const q = query.trim().toLowerCase();
    const matches = (t: Template) => !q || t.name.toLowerCase().includes(q);
    const active = templates.filter((t) => !isArchived(t) && matches(t));
    const archived = templates.filter((t) => isArchived(t) && matches(t));
    const showSearch = templates.length > 5;

    const row = (t: Template) => {
      const count = effectiveClientCount(t.clientCount, t.fields);
      const updated = formatUpdated((t as TemplateRow).updatedAt);
      const arch = isArchived(t);
      return (
        <li key={t.id}>
          <Link
            className={"tpl-row" + (arch ? " is-archived" : "")}
            to={`?tab=templates&template=${encodeURIComponent(t.id)}`}
          >
            <span className="tpl-row-main">
              <span className="tpl-row-title">
                {t.name || "Untitled template"}
                {!arch && templateIsPublic(t, businessHandle) && <PublicHandleIcon path={businessHandle + "/" + t.handle} />}
                {arch && <span className="sa-pill tpl-pill-muted">Archived</span>}
              </span>
              <span className="tpl-row-meta">
                {count > 1 ? `${count} clients` : "1 client"}
                {updated ? ` · Updated ${updated}` : ""}
              </span>
            </span>
            <span className="tpl-row-badges">
                {t.currentVersionLabel && (
                  <span className="tpl-flag" title="Current template version">
                    {t.currentVersionLabel}
                  </span>
                )}
                {(t.openCommentCount || 0) > 0 && (
                  <span className="tpl-flag" style={{ background: "#eff6ff", color: "#1d4ed8", borderColor: "#bfdbfe" }} title="Open review comments">
                    {t.openCommentCount} comment{t.openCommentCount === 1 ? "" : "s"}
                  </span>
                )}
              {t.publishState === "draft" ? (
                <span className="tpl-flag" title="Draft: publish this template before using it in a package">
                  Draft
                </span>
              ) : (
                <span className="tpl-flag" title="Published: this template can be used for new packages">
                  <span className="tpl-flag-tick" aria-hidden="true">✓</span>
                  Published
                </span>
              )}
              {t.autoSign && (
                <span className="tpl-flag" title="Auto-sign: the business signs automatically once the client signs">
                  <span className="tpl-flag-tick" aria-hidden="true">✓</span>
                  Auto-sign
                  <span className="sr-only">: the business signs automatically once the client signs</span>
                </span>
              )}
              {!arch && previewOn[t.id] && (
                <span className="tpl-flag" title="Preview: the preview link is on">
                  <span className="tpl-flag-tick" aria-hidden="true">✓</span>
                  Preview
                  <span className="sr-only">: the preview link is on</span>
                </span>
              )}
              <span className="tpl-row-open" aria-hidden="true">Open ›</span>
            </span>
          </Link>
        </li>
      );
    };

    return (
      <div className="sg-m3-supporting-pane tpl-list-layout">
        <section className="sa-card tpl-list-card">
          <div className="sa-between tpl-list-head">
            <div>
              <h2 className="sa-card-title" style={{ marginBottom: 4 }}>
                Document templates
              </h2>
              <p className="sa-card-sub" style={{ marginBottom: 0 }}>
                {templates.length === 0
                  ? "Your saved templates will be listed here."
                  : `${templates.length} ${templates.length === 1 ? "template" : "templates"}. Open one to see its details and edit it.`}
              </p>
            </div>
            {canManage ? (
              <span className="tpl-new-actions">
              <Link className="sa-btn sa-btn-primary sa-btn-sm" to="?tab=templates&template=new" data-sg-control="tpl.new">
                + New template
              </Link>
              <label className="sa-btn sa-btn-secondary sa-btn-sm">
                Import a file
                <input type="file" hidden accept=".docx,.pdf,.txt,.rtf,.odt,.html,.htm,.doc" onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (!file) return;
                  void (async () => {
                    setListError("");
                    setListStatus("");
                    if (file.size > MAX_UPLOAD_BYTES) {
                      setListError(IMPORT_SIZE_MESSAGE);
                      return;
                    }
                    try {
                      setListStatus("Uploading the file. Please wait.");
                      const r = await importTemplateFile(businessId, file, (msg) => setListStatus(msg));
                      const next = defaultTemplate();
                      next.name = r.name || "Imported template";
                      // The editor asks the Helper to convert the file and waits
                      // for yes before putting anything on the page.
                      try {
                        sessionStorage.setItem("signing-import-convert", JSON.stringify({ html: r.html, name: r.name || file.name }));
                      } catch {
                        next.bodyHtml = r.html;
                      }
                      setListStatus("");
                      setSearchParams({ tab: "templates", template: "new" });
                      openTemplate(next, "new");
                      setSavedMsg((r.warnings && r.warnings[0]) || "Check the imported document, then press Save template.");
                    } catch (err) {
                      setListStatus("");
                      const apiErr = err as ApiError;
                      setListError(apiErr.message || "That file could not be imported.");
                      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
                    }
                  })();
                }} />
              </label>
              </span>
            ) : (
              <span className="tpl-new-locked">
                <button className="sa-btn sa-btn-primary sa-btn-sm" type="button" disabled data-sg-control="tpl.new">
                  + New template
                </button>
                <span className="sa-hint">Only an Admin or Manager can make templates.</span>
              </span>
            )}
          </div>

          {listStatus && (
            <Hint as="div" className="sa-notice sa-notice-ok">
              <span>{listStatus}</span>
            </Hint>
          )}

          {listError && !limitHit && (
            <div className="sa-notice sa-notice-error" role="alert">
              <span>{listError}</span>
            </div>
          )}
          {listError && limitHit && <LimitPrompt businessId={businessId} limit={limitHit} message={listError} />}

          {showSearch && (
            <div className="sa-field tpl-search">
              <label className="sa-label" htmlFor="tpl-search">
                Find a template
              </label>
              <input
                id="tpl-search"
                className="sa-input"
                type="search"
                placeholder="Type part of the template name"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </div>
          )}

          <div data-sg-control="tpl.list">
            {!listLoaded ? (
              <p className="sa-card-sub" aria-live="polite">Loading templates…</p>
            ) : templates.length === 0 ? (
              <EmptyState
                role="concierge"
                title="No templates yet"
                description="Make your first template, or start from a free South African sample agreement."
                action={
                  <Link className="sa-btn sa-btn-secondary sa-btn-sm" to="/lib">
                    Start from a free sample
                  </Link>
                }
              />
            ) : active.length === 0 && archived.length === 0 ? (
              <p className="sa-card-sub">No templates match "{query.trim()}". Try a shorter word.</p>
            ) : (
              <>
                {active.length > 0 && <ul className="tpl-list">{active.map(row)}</ul>}
                {archived.length > 0 && (
                  <div className="tpl-archived">
                    <h3 className="tpl-archived-title">Archived ({archived.length})</h3>
                    <Hint as="p" fixed="pages-templatespanel-8c87da1" className="sa-hint">Archived templates are kept for your records and are not offered for new packages.</Hint>
                    <ul className="tpl-list">{archived.map(row)}</ul>
                  </div>
                )}
              </>
            )}
          </div>
        </section>

        <aside className="sa-card sg-m3-pane-sticky tpl-helper" aria-labelledby="tpl-helper-title">
          <div className="tpl-helper-head">
            <RoleIllustration role="concierge" size={96} />
            <h2 className="sa-card-title" id="tpl-helper-title">
              Helper guide
            </h2>
          </div>

          <h3 className="tpl-helper-sub">What is a template?</h3>
          <p>
            A template is a reusable agreement. It holds your standard wording, plus the boxes where each person fills in
            details, initials or signs. Every new client gets a clean copy, so nobody starts from scratch.
          </p>

          <h3 className="tpl-helper-sub">How to create one</h3>
          <ol className="tpl-helper-steps">
            <li>Click <strong>+ New template</strong>.</li>
            <li>Write or paste your agreement, and add the boxes your clients and your business fill in or sign.</li>
            <li>Save it. After that, pick it whenever you make a package to send.</li>
          </ol>

          <h3 className="tpl-helper-sub">How AI can help</h3>
          <p>
            Open <strong>Get the answers now</strong> in the corner of this page and type something like "create a
            template" or "edit a template". It can show you each step on this page, or do the steps for you. It always
            stops before saving, so you check the template and press Save yourself. On a computer or tablet, the editor also shows Get the answers now (on the right in Fill the
            window, below the selected block settings in the right-hand column), so you can keep talking to the Helper
            about the open template.
          </p>
          <p>
            Your own AI tools can also work with templates through the Signing.co.za API, using an API key. They can
            list your templates, create or update one, and make signing packages from them. The{" "}
            <a href="/docs#templates">API Reference</a> shows how.
          </p>
        </aside>
      </div>
    );
  }

  const archivedNow = isArchived(current);

  const templateSettingsAside = (
        <aside className="sa-card sg-m3-pane-sticky" id="template-settings-panel" hidden={!settingsShown}>
            <div id="tpl-selected-block-slot" />
            {current.id && (
              <div className="tr-tabs" role="tablist" aria-label="Template panel tabs">
                <button
                  type="button"
                  role="tab"
                  aria-selected={rightTab === "settings"}
                  className={"tr-tab" + (rightTab === "settings" ? " is-on" : "")}
                  onClick={() => setRightTab("settings")}
                >
                  Settings
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={rightTab === "comments"}
                  className={"tr-tab" + (rightTab === "comments" ? " is-on" : "")}
                  onClick={() => { setRightTab("comments"); void loadComments(); }}
                >
                  Comments
                  {comments.filter((c) => c.status === "open").length > 0 && (
                    <span className="tr-tab-count">{comments.filter((c) => c.status === "open").length}</span>
                  )}
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={rightTab === "versions"}
                  className={"tr-tab" + (rightTab === "versions" ? " is-on" : "")}
                  onClick={() => { setRightTab("versions"); void loadVersions(); }}
                >
                  {current.currentVersionLabel || "v1.0"}
                </button>
              </div>
            )}
            {rightTab === "comments" && current.id ? (
              <TemplateCommentsTab
                businessId={businessId}
                templateId={current.id}
                allowComments={Boolean(current.allowComments)}
                publishedLock={Boolean(current.id) && current.publishState !== "draft"}
                canManage={canManage}
                comments={comments}
                loading={commentsLoading}
                onRefresh={() => loadComments(current.id)}
                onApplySuggestion={applySuggestionToCurrent}
              />
            ) : rightTab === "versions" && current.id ? (
              <TemplateVersionsTab
                templateId={current.id}
                currentVersion={current.currentVersion || 1}
                publishedVersion={current.publishedVersion}
                publishedLock={Boolean(current.id) && current.publishState !== "draft"}
                canManage={canManage}
                versions={versions}
                currentSnapshot={current}
                loading={versionsLoading}
                restoringVersion={restoringVersion}
                onRestore={restoreVersion}
                onOpenSaveVersion={() => { setSaveVersionErr(""); setSaveVersionOpen(true); }}
              />
            ) : (
            <>
            <div className="sa-tpl-settings-head">
              <h2 className="sa-card-title">Template settings</h2>
              {editorExpanded && (
              <button
                ref={hideSettingsRef}
                className="sa-btn sa-btn-ghost sa-btn-sm"
                type="button"
                aria-expanded={true}
                aria-controls="template-settings-panel"
                onClick={toggleSettings}
              >
                Hide settings
              </button>
              )}
            </div>

            <fieldset className={Boolean(current.id) && current.publishState !== "draft" ? "tpl-settings-locked" : undefined} disabled={Boolean(current.id) && current.publishState !== "draft"} style={{ border: 0, margin: 0, padding: 0, minWidth: 0 }}>
            <div className="sa-field">
              <label className="sa-label" htmlFor="tpl-name">
                Template name
              </label>
              <input
                id="tpl-name" data-sg-control="tpl.name"
                className="sa-input"
                value={current.name}
                onChange={(e) => setCurrent({ ...current, name: e.target.value })}
              />
            </div>

            <div className="tpl-title-group">
            <div className="tpl-title-label">
              <h3 className="tpl-settings-group">Job titles</h3>
              <TitleHelp />
            </div>
            <TitlePicker
              id="view-titles"
              label="Viewable by job title(s)"
              value={current.viewableByTitles}
              titles={teamTitles}
              everyone
              onChange={(next) => setCurrent({ ...current, viewableByTitles: next })}
            />

            <TitlePicker
              id="sign-titles"
              label="Signing job title(s)"
              value={current.signingTitles}
              titles={teamTitles}
              emptyLabel="No title set"
              onChange={(next) => setCurrent({ ...current, signingTitles: next })}
            />
            </div>

            <h3 className="tpl-settings-group">Signing</h3>
            <label className="sa-checkbox-row">
              <input
                type="checkbox"
                checked={current.autoSign}
                onChange={(e) => setCurrent({ ...current, autoSign: e.target.checked })}
              />
              <span className="sa-checkbox-text">
                Business Auto-Sign
                <span className="sa-checkbox-sub">
                  Applies the business Specimen automatically once the client signs.
                </span>
              </span>
            </label>
            {current.autoSign && (
              <div className="sa-field">
                <label className="sa-label" htmlFor="tpl-auto-signer">
                  Who signs for the business
                </label>
                <Hint as="span" fixed="pages-templatespanel-e9f3742" className="sa-hint">
                  Choose one person. Auto-Sign uses only that person's Specimen. If they can no longer sign, the package waits for review.
                </Hint>
                <select
                  id="tpl-auto-signer"
                  className="sa-input"
                  value={current.companySignerId || ""}
                  onChange={(e) => setCurrent({ ...current, companySignerId: e.target.value })}
                >
                  <option value="">Choose a person</option>
                  {members.filter((m) => m.status === "active" || !m.status).map((m) => {
                    const ready = Boolean(m.specimenEnabled && m.specimenSignatureSaved && m.twoFactorEnabled !== false);
                    let reason = "";
                    if (!m.specimenSignatureSaved) reason = "no Specimen saved";
                    else if (!m.specimenEnabled) reason = "Specimen not enabled";
                    else if (m.twoFactorEnabled === false) reason = "2FA is off";
                    return (
                      <option key={m.userId} value={m.userId} disabled={!ready}>
                        {m.name} ({m.title || "no title"}){reason ? ": " + reason : ""}
                      </option>
                    );
                  })}
                </select>
                {!current.companySignerId && (
                  <Hint as="p" fixed="pages-templatespanel-02b033b" className="sa-hint">If this is left empty, Auto-Sign still uses signing titles, as older templates do. If more than one person qualifies, pick one here.</Hint>
                )}
              </div>
            )}

            <h3 className="tpl-settings-group">Initials</h3>
            <label className="sa-checkbox-row">
              <input
                type="checkbox"
                checked={current.requireInitialsEveryPage}
                onChange={(e) =>
                  setCurrent({ ...current, requireInitialsEveryPage: e.target.checked })
                }
              />
              <span className="sa-checkbox-text">Require initials on every page</span>
            </label>

            <div className="sa-field">
              <label className="sa-label" htmlFor="corner">
                Initials corner
              </label>
              <select
                id="corner"
                className="sa-select"
                value={current.initialsCorner}
                onChange={(e) => setCurrent({ ...current, initialsCorner: e.target.value })}
              >
                <option value="bottom-right">Bottom right</option>
                <option value="bottom-left">Bottom left</option>
                {current.initialsCorner === "top-right" && <option value="top-right">Top right (saved)</option>}
                {current.initialsCorner === "top-left" && <option value="top-left">Top left (saved)</option>}
              </select>
            </div>

            <label className="sa-checkbox-row">
              <input
                type="checkbox"
                checked={current.excludeFinalSignaturePage}
                onChange={(e) =>
                  setCurrent({ ...current, excludeFinalSignaturePage: e.target.checked })
                }
              />
              <span className="sa-checkbox-text">Exclude initials on the final signature page</span>
            </label>

            <h3 className="tpl-settings-group">Other</h3>
            <div className="sa-field">
            <label className="sa-label" htmlFor="exp">
                Signing links expire after
              </label>
              <span className="sa-hint" id="exp-help">
                {current.expiryDays > 0
                  ? "This template uses its own number for new signing links. Choose 1 to 90 days."
                  : `This template uses the business setting${businessExpiry ? ` (${businessExpiry} ${businessExpiry === 1 ? "day" : "days"})` : ""}.`}
              </span>
              <label className="sa-checkbox-row">
                <input
                  type="checkbox"
                  checked={!current.expiryDays}
                  onChange={(e) =>
                    setCurrent({
                      ...current,
                      expiryDays: e.target.checked ? 0 : businessExpiry || 30,
                    })
                  }
                />
                <span className="sa-checkbox-text">
                  Use the business setting
                  {businessExpiry ? ` (${businessExpiry} ${businessExpiry === 1 ? "day" : "days"})` : ""}
                </span>
              </label>
              {current.expiryDays > 0 && (
                <div className="sa-row" style={{ alignItems: "center", gap: 8 }}>
                  <input
                    id="exp"
                    className="sa-input"
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={90}
                    step={1}
                    aria-describedby="exp-help"
                    value={current.expiryDays}
                    onChange={(e) =>
                      setCurrent({ ...current, expiryDays: e.target.value === "" ? 0 : Number(e.target.value) })
                    }
                    style={{ width: 96 }}
                  />
                  <span>days</span>
                </div>
              )}
            </div>

            <div className="sa-field" style={{ marginTop: 18 }}>
              <label className="sa-label" htmlFor="tpl-client-count">
                How many clients sign?
              </label>
              <Hint as="span" fixed="pages-templatespanel-93046c4" className="sa-hint">
                Each client gets their own signing link and fills in only the blocks assigned to them.
              </Hint>
              <select
                id="tpl-client-count"
                className="sa-input"
                value={currentClientCount}
                onChange={(e) => handleClientCountChange(Number(e.target.value))}
              >
                {Array.from({ length: MAX_CLIENT_COUNT }, (_, idx) => idx + 1).map((n) => (
                  <option key={n} value={n}>
                    {n === 1 ? "1 client" : `${n} clients`}
                  </option>
                ))}
              </select>
            </div>

            {orphanBlockMsg && (
              <div className="sa-notice sa-notice-warn" role="alert" style={{ marginBottom: 12 }}>
                <div>
                  <strong>
                    Cannot lower to {orphanBlockMsg.targetCount} {orphanBlockMsg.targetCount === 1 ? "client" : "clients"} yet.
                  </strong>{" "}
                  These blocks still belong to a removed client:{" "}
                  {orphanBlockMsg.blocks
                    .map((b) => `${b.label} (${partyBadgeText(b.party, currentClientRoles, currentClientCount)})`)
                    .join(", ")}
                  . Reassign or delete them below first.
                  <div className="sa-row" style={{ marginTop: 8 }}>
                    <button
                      type="button"
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      onClick={reassignOrphansAndLower}
                    >
                      Move them to Client 1 and lower
                    </button>
                    <button
                      type="button"
                      className="sa-btn sa-btn-ghost sa-btn-sm"
                      onClick={() => setOrphanBlockMsg(null)}
                    >
                      Keep {currentClientCount} clients
                    </button>
                  </div>
                </div>
              </div>
            )}

            {currentClientCount > 1 && (
              <div className="sa-field" style={{ marginBottom: 14 }}>
                <span className="sa-label">Client role names (optional)</span>
                <Hint as="span" fixed="pages-templatespanel-58111a7" className="sa-hint">
                  Example: Tenant, Co-Tenant, Guarantor. Leave blank to show Client 1, Client 2.
                </Hint>
                <div style={{ display: "grid", gap: 6, marginTop: 6 }}>
                  {Array.from({ length: currentClientCount }, (_, idx) => (
                    <input
                      key={idx}
                      className="sa-input"
                      aria-label={`Role name for Client ${idx + 1}`}
                      placeholder={`Client ${idx + 1} role (optional)`}
                      value={currentClientRoles[idx] || ""}
                      onChange={(e) => {
                        const next = Array.from({ length: currentClientCount }, (_, j) => currentClientRoles[j] || "");
                        next[idx] = e.target.value;
                        setCurrent({ ...current, clientRoles: next });
                      }}
                    />
                  ))}
                </div>
              </div>
            )}

            <h3 className="tpl-settings-group">Review comments</h3>
            <label className="sa-checkbox-row" style={{ marginBottom: 14 }}>
              <input
                type="checkbox"
                id="tpl-allow-comments"
                checked={Boolean(current.allowComments)}
                onChange={(e) => setCurrent({ ...current, allowComments: e.target.checked })}
              />
              <span className="sa-checkbox-text">
                Allow comments
                <span className="sa-hint" style={{ display: "block", marginTop: 2 }}>
                  Signed-in Signing.co.za users who have this template link can leave comments or wording suggestions.
                </span>
              </span>
            </label>

            </fieldset>

            {savedMsg && (
              <Hint as="div" className="sa-notice sa-notice-ok">
                <span>{savedMsg}</span>
              </Hint>
            )}
            {error && !limitHit && (
              <div className="sa-notice sa-notice-error" role="alert">
                <span>{error}</span>
              </div>
            )}
            {error && limitHit && <LimitPrompt businessId={businessId} limit={limitHit} message={error} />}
            {current.id && current.publishState !== "draft" ? (
              canManage ? (
                <button
                  className="sa-btn sa-btn-secondary tpl-publish-btn"
                  type="button"
                  style={{ width: "100%", marginTop: 8 }}
                  disabled={saving}
                  aria-busy={busyAction === "unpublish"}
                  onClick={() => void unpublish()}
                >
                  {busyAction === "unpublish" ? "Unpublishing…" : "Unpublish"}
                </button>
              ) : null
            ) : (
              <>
            <button
              className={"sa-btn sa-btn-primary tpl-save-btn" + ((!current.id || snapshot(current) !== baseline) ? " is-unsaved" : " is-saved")}
              type="button"
              style={{ width: "100%" }}
              disabled={saving || !(!current.id || snapshot(current) !== baseline)}
              aria-busy={busyAction === "save"}
              data-sg-control={current.id ? "tpl.save_existing" : "tpl.save"} data-sg-serious={current.id ? "true" : undefined} onClick={save}
            >
              {busyAction === "save" ? "Saving template…" : "Save template"}
            </button>
            {current.id && canManage && (
              <button
                className="sa-btn sa-btn-secondary"
                type="button"
                style={{ width: "100%", marginTop: 8 }}
                disabled={saving || saveVersionBusy}
                onClick={() => { setSaveVersionErr(""); setSaveVersionOpen(true); }}
              >
                Save as new version
              </button>
            )}
            <button
              className="sa-btn sa-btn-secondary tpl-publish-btn"
              type="button"
              style={{ width: "100%", marginTop: 8 }}
              disabled={saving}
              aria-busy={busyAction === "publish"}
              onClick={() => void publish()}
            >
              {busyAction === "publish" ? "Publishing…" : "Publish"}
            </button>
              </>
            )}
            </>
            )}
        </aside>
  );

  return (
    <>
      <div className="tpl-detail-bar">
        <button type="button" className="sa-btn sa-btn-secondary sa-btn-sm" onClick={backToList}>
          ← Back to templates
        </button>
        <h2 className="tpl-detail-title" ref={headingRef}>
          {templateParam === "new" && !current.id ? "New template" : current.name || "Template"}
          {archivedNow && <span className="sa-pill tpl-pill-muted">Archived</span>}
          {current.id && current.publishState === "draft" && <span className="sa-pill tpl-pill-muted">Draft</span>}
          {current.id && current.publishState !== "draft" && <span className="sa-pill tpl-pill-seal">Published</span>}
          {current.id && <span className="sa-pill tpl-pill-muted">{current.currentVersionLabel || "v1.0"}</span>}
          {dirty && <span className="tpl-unsaved">Unsaved changes</span>}
        </h2>
      </div>

      {notFound ? (
        <section className="sa-card">
          <h3 className="sa-card-title">Template not found</h3>
          <p className="sa-card-sub" style={{ marginBottom: 0 }}>
            This template may have been removed, or the link is wrong. Go back to templates to pick another one.
          </p>
        </section>
      ) : (
        <>
      {!settingsShown && (
        <div className="sa-tpl-show-settings">
          <button
            ref={showSettingsRef}
            className="sa-btn sa-btn-ghost sa-btn-sm"
            type="button"
            aria-expanded={false}
            aria-controls="template-settings-panel"
            onClick={toggleSettings}
          >
            Show settings
          </button>
        </div>
      )}

      <div className={settingsShown ? "sg-m3-supporting-pane" : ""}>
        <div data-sg-control="tpl.editor"><Suspense fallback={<div className="sa-paper" aria-busy="true">Loading the document editor…</div>}>
          <TemplateEditor
            value={{ headerHtml: current.headerHtml, bodyHtml: current.bodyHtml, footerHtml: current.footerHtml }}
            fields={current.fields.map((f) => ({
                    ...f,
                    partyLabel: partyBadgeText(f.party, currentClientRoles, currentClientCount),
                  }))}
            docKey={editorKey}
            templateId={current.id}
            startEditing={templateParam === "new"}
            publishedLock={Boolean(current.id) && current.publishState !== "draft"}
            onUnpublish={canManage ? () => void unpublish() : undefined}
            businessId={businessId}
            canUseHelper={canManage}
            onAddField={addFieldFromEditor}
            onRemoveField={removeFieldFromEditor}
            onChange={(v) =>
              setCurrent((c) => ({ ...c, headerHtml: v.headerHtml, bodyHtml: v.bodyHtml, footerHtml: v.footerHtml }))
            }
            onSave={save}
            onPublish={() => void publish()}
            saving={saving}
            busyAction={busyAction}
            publishProblems={publishProblems}
            onDismissPublishProblems={() => setPublishProblems([])}
            savedMsg={savedMsg}
            unsaved={!current.id || snapshot(current) !== baseline}
            error={error}
            selectedFieldId={selectedFieldId}
            onSelectField={setSelectedFieldId}
            clientCount={currentClientCount}
            clientRoles={currentClientRoles}
            requireInitialsEveryPage={current.requireInitialsEveryPage}
            onRequireInitialsEveryPage={(on) => setCurrent((c) => ({ ...c, requireInitialsEveryPage: on }))}
            autoSignPreview={(() => {
              if (!current.autoSign) return undefined;
              const ready = members.filter((m) => (m.status === "active" || !m.status) && m.specimenEnabled && m.specimenSignatureSaved);
              const chosen = current.companySignerId || (ready.length === 1 ? ready[0].userId : "");
              if (!chosen) return undefined;
              const person = members.find((m) => m.userId === chosen);
              const own = ownSpecimen && chosen === ownSpecimen.userId;
              return {
                signerName: person?.name,
                signerTitle: person?.title,
                signaturePng: own ? ownSpecimen.signaturePng : undefined,
                initialsPng: own ? ownSpecimen.initialsPng : undefined,
              };
            })()}
            onPatchField={(id, next) => {
              setCurrent((c) => {
                fieldUndo.current.push(c.fields.map((f) => ({ ...f })));
                if (fieldUndo.current.length > 40) fieldUndo.current.shift();
                fieldRedo.current = [];
                return {
                  ...c,
                  fields: c.fields.map((f) => {
                    if (f.id !== id) return f;
                    const locked = isMarkType(f.type) || isMarkType(next.type) || f.type === "signername" || f.type === "signertitle" || next.type === "signername" || next.type === "signertitle" || (f.type === "fullname" && (f.party || "").toLowerCase() === "company");
                    const type = locked ? f.type : next.type;
                    return { ...f, ...next, id: f.id, type };
                  }),
                };
              });
              setOrphanBlockMsg(null);
            }}
          />
        </Suspense></div>

        {settingsPortalTarget ? createPortal(templateSettingsAside, settingsPortalTarget) : templateSettingsAside}
      </div>

      <section className="sa-card tpl-detail-extra">
        {current.id ? (
          <><TemplatePermalinkCard
              businessId={businessId}
              businessHandle={businessHandle}
              template={current}
              canManage={canManage}
              onUpdated={(updated) => {
                setCurrent((c) => ({ ...c, handle: updated.handle, publicId: updated.publicId, publicProfile: updated.publicProfile }));
                setTemplates((list) => list.map((item) => (item.id === updated.id ? { ...item, handle: updated.handle, publicId: updated.publicId, publicProfile: updated.publicProfile } : item)));
              }}
            />
            <TemplateSharePreview
            businessId={businessId}
            templates={templates.some((t) => t.id === current.id) ? templates : [...templates, current]}
            current={current}
            onlyTemplateId={current.id}
          /></>
        ) : (
          <div className="tp-share">
            <h3 className="tp-share-title">Share a preview</h3>
            <p className="tp-share-sub" style={{ marginBottom: 0 }}>
              Save this template first. Then you can make a preview link here.
            </p>
          </div>
        )}

        {current.id && (
          <div className="tpl-archive">
            <h3 className="tp-share-title">{archivedNow ? "Archived template" : "Archive this template"}</h3>
            {!canManage ? (
              <p className="tp-share-sub" style={{ marginBottom: 0 }}>
                Only an Admin or Manager can archive or unarchive templates.
              </p>
            ) : archivedNow ? (
              <>
                <p className="tp-share-sub">
                  This template is archived, so your team cannot use it for new packages. Unarchive it to use it again.
                </p>
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={archiveBusy || dirty}
                  onClick={() => void unarchiveCurrent()}
                >
                  {archiveBusy ? "Unarchiving…" : "Unarchive template"}
                </button>
                {dirty && <p className="sa-hint">Save your changes first, then unarchive.</p>}
              </>
            ) : confirmArchive ? (
              <div role="group" aria-labelledby="tpl-archive-q">
                <p className="tp-share-sub" id="tpl-archive-q">
                  Archive this template? Your team will not be able to pick it for new packages. Packages already sent
                  stay as they are, and you can unarchive it later.
                </p>
                <div className="sa-row">
                  <button
                    type="button"
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    autoFocus
                    onClick={() => setConfirmArchive(false)}
                  >
                    Keep template
                  </button>
                  <button
                    type="button"
                    className="sa-btn sa-btn-primary sa-btn-sm"
                    disabled={archiveBusy}
                    onClick={() => void archiveCurrent()}
                  >
                    {archiveBusy ? "Archiving…" : "Archive template"}
                  </button>
                </div>
              </div>
            ) : (
              <>
                <p className="tp-share-sub">
                  Archive a template you no longer use. It stays in your list under Archived.
                </p>
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={dirty}
                  onClick={() => setConfirmArchive(true)}
                >
                  Archive template
                </button>
                {dirty && <p className="sa-hint">Save your changes first, then archive.</p>}
              </>
            )}
          </div>
        )}
      </section>
        </>
      )}
    
      <SaveVersionDialog
        open={saveVersionOpen}
        currentMajor={current.currentVersionMajor || 1}
        currentMinor={current.currentVersionMinor || 0}
        lastVersion={versions[0] || null}
        currentSnapshot={current}
        existingLabels={versions.map((v) => v.label)}
        busy={saveVersionBusy}
        error={saveVersionErr}
        onCancel={() => setSaveVersionOpen(false)}
        onConfirm={(opts) => void saveAsNewVersion(opts)}
      />
    </>
  );
}

function TitleHelp() {
  const id = "title-help-shared";
  return (
    <span className="tpl-autosign-help">
      <button type="button" className="tpl-autosign-q" aria-label="About job titles" popoverTarget={id}>
        ?
      </button>
      <div id={id} popover="auto" className="tpl-autosign-pop" role="dialog" aria-label="Job titles">
        Pick from the job titles on your team. If a title is not in the list, add that team member on the Team tab first. For Viewable by job title(s), leave it as Everyone to let anyone on the team use this template. For Signing job title(s), leaving it blank does not limit signing to a title.
      </div>
    </span>
  );
}

function TitlePicker({
  id,
  label,
  value,
  titles,
  everyone,
  emptyLabel,
  onChange,
}: {
  id: string;
  label: string;
  value: string[];
  titles: string[];
  everyone?: boolean;
  emptyLabel?: string;
  onChange: (next: string[]) => void;
}) {
  const chosen = value || [];
  const known = new Set(titles.map((t) => t.toLowerCase()));
  const available = titles.filter((t) => !chosen.some((c) => c.toLowerCase() === t.toLowerCase()));
  return (
    <div className="sa-field tpl-title-picker">
      <label className="sa-label" htmlFor={id}>
        {label}
      </label>
      <div className="tpl-title-chips">
        {chosen.length === 0 && (everyone || emptyLabel) && <span className="tpl-title-chip is-everyone">{everyone ? "Everyone" : emptyLabel}</span>}
        {chosen.map((t) => {
          const stale = !known.has(t.toLowerCase());
          return (
            <span key={t} className={"tpl-title-chip" + (stale ? " is-stale" : "")}>
              {t}
              {stale ? " (no longer on the team)" : ""}
              <button type="button" className="tpl-title-remove" aria-label={"Remove " + t} onClick={() => onChange(chosen.filter((c) => c !== t))}>
                ×
              </button>
            </span>
          );
        })}
      </div>
      <select
        id={id}
        data-sg-control={id === "view-titles" ? "tpl.view_titles" : "tpl.sign_titles"}
        className="sa-input"
        value=""
        onChange={(e) => {
          const v = e.target.value;
          if (!v) return;
          if (v === "__everyone__") onChange([]);
          else onChange([...chosen, v]);
        }}
      >
        <option value="">{chosen.length === 0 ? "Add a job title" : "Add another job title"}</option>
        {everyone && chosen.length > 0 && <option value="__everyone__">Everyone</option>}
        {available.map((t) => (
          <option key={t} value={t}>{t}</option>
        ))}
      </select>
    </div>
  );
}
