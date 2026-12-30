import { FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { EmptyState, StatusBadge } from "../components/AppUI";
import {
  ClientsAIConsentDialog,
  ClientsAIOrganizeSetting,
  saveClientsAIConsent,
  useClientsAIConsent,
} from "../components/ClientsAIOrganize";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { focusSoon } from "../formFocus";
import {
  ClientContact,
  ClientField,
  ClientHistoryEvent,
  ClientRecord,
  ClientSuggestion,
  ClientTidyReport,
  ClientsOrganizeResult,
} from "../types";
import "./ClientsPanel.css";
import Hint, { useHintState } from "../components/Hint";

function statusTone(
  status: string,
): "signed" | "pending" | "expired" | "draft" | "info" {
  switch (status) {
    case "signed":
      return "signed";
    case "sent":
    case "half-signed":
    case "pending_review":
      return "pending";
    case "expired":
    case "declined":
    case "cancelled":
    case "trash":
      return "expired";
    default:
      return "draft";
  }
}

function statusLabel(status: string): string {
  switch (status) {
    case "signed":
      return "Signed";
    case "sent":
      return "Waiting to sign";
    case "half-signed":
      return "Partly signed";
    case "pending_review":
      return "Waiting for business";
    case "declined":
      return "Declined";
    case "cancelled":
      return "Cancelled";
    case "expired":
      return "Expired";
    case "trash":
      return "In Trash";
    case "draft":
      return "Draft";
    default:
      return status;
  }
}

function formatDate(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleDateString("en-ZA", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

export function ClientsPanel({
  businessId,
  actorRole,
  actorUserId = "",
}: {
  businessId: string;
  actorRole: string;
  actorUserId?: string;
}) {
  const [searchParams, setSearchParams] = useSearchParams();
  const selectedId = searchParams.get("client") || "";

  const isAdmin = actorRole === "Admin";
  const isFiler = actorRole === "Filer";
  const isClerk = actorRole === "Clerk";
  const canManage = actorRole === "Admin" || actorRole === "Manager";
  const canCreate = !isFiler;
  const ownsClient = (c: ClientRecord | null | undefined) =>
    Boolean(c && actorUserId && c.createdBy && c.createdBy === actorUserId);
  const canEditRecord = (c: ClientRecord | null | undefined) =>
    Boolean(
      c && c.status === "active" && (canManage || (isClerk && ownsClient(c))),
    );

  const [clients, setClients] = useState<ClientRecord[]>([]);
  const [nextCursor, setNextCursor] = useState("");
  const [hiddenCount, setHiddenCount] = useState(0);
  const [tidyReport, setTidyReport] = useState<ClientTidyReport | null>(null);
  const { consent, setConsent } = useClientsAIConsent(businessId);
  const [organize, setOrganize] = useState<ClientsOrganizeResult | null>(null);
  const [promptBusy, setPromptBusy] = useState(false);
  const [promptError, setPromptError] = useState("");
  const aiOn = Boolean(consent?.enabled);
  const aiOffReason = isAdmin
    ? "AI organizing is off. Turn it on in the setting below, or in Settings."
    : "An Admin needs to turn on AI organizing of client data.";
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useHintState("");

  // Search & filters (one search box that takes plain words)
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [aiNote, setAiNote] = useHintState("");
  const [aiLimitHit, setAiLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");
  const [searchingAI, setSearchingAI] = useState(false);

  // Automatic safe backfill for existing packages
  const [syncing, setSyncing] = useState(false);
  const [syncText, setSyncText] = useState("");

  // Suggestions (quiet, approve or ignore)
  const [suggestions, setSuggestions] = useState<ClientSuggestion[]>([]);
  const [ignoredSugs, setIgnoredSugs] = useState<string[]>([]);
  const [loadingSugs, setLoadingSugs] = useState(false);
  const [sugAINote, setSugAINote] = useHintState("");

  // Add client form
  const [showAdd, setShowAdd] = useState(false);
  const [addKind, setAddKind] = useState<"person" | "company">("person");
  const [addName, setAddName] = useState("");
  const [addEmail, setAddEmail] = useState("");
  const [addPhone, setAddPhone] = useState("");
  const [addCompany, setAddCompany] = useState("");
  const [addTags, setAddTags] = useState("");
  const [addNotes, setAddNotes] = useState("");
  const [savingAdd, setSavingAdd] = useState(false);
  const addNameRef = useRef<HTMLInputElement>(null);

  // Detail state
  const [detail, setDetail] = useState<ClientRecord | null>(null);
  const [history, setHistory] = useState<ClientHistoryEvent[]>([]);
  const [detailLoading, setDetailLoading] = useState(false);
  const [revealed, setRevealed] = useState<Record<string, string>>({});
  const [editMode, setEditMode] = useState(false);
  const [editName, setEditName] = useState("");
  const [editKind, setEditKind] = useState<"person" | "company">("person");
  const [editEmail, setEditEmail] = useState("");
  const [editPhone, setEditPhone] = useState("");
  const [editCompany, setEditCompany] = useState("");
  const [editTags, setEditTags] = useState("");
  const [editNotes, setEditNotes] = useState("");
  const [newFieldLabel, setNewFieldLabel] = useState("");
  const [newFieldValue, setNewFieldValue] = useState("");
  const [newFieldSensitive, setNewFieldSensitive] = useState(false);
  const [newContactName, setNewContactName] = useState("");
  const [newContactRole, setNewContactRole] = useState("");
  const [newContactEmail, setNewContactEmail] = useState("");
  const [newContactPhone, setNewContactPhone] = useState("");
  const [mergeTargetSourceId, setMergeTargetSourceId] = useState("");
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [busyAction, setBusyAction] = useState(false);

  const loadList = useCallback(
    async (opts?: {
      q?: string;
      status?: string;
      kind?: string;
      ai?: boolean;
      cursor?: string;
      append?: boolean;
    }) => {
      const qVal = opts?.q !== undefined ? opts.q : query;
      const stVal = opts?.status !== undefined ? opts.status : statusFilter;
      const kVal = opts?.kind !== undefined ? opts.kind : kindFilter;
      const useAI = Boolean(opts?.ai);
      if (opts?.append) {
        setLoadingMore(true);
      } else {
        setLoading(true);
      }
      if (useAI) setSearchingAI(true);
      setError("");
      setAiNote("");
      try {
        const qs = new URLSearchParams({ limit: "25" });
        if (qVal.trim()) qs.set("q", qVal.trim());
        if (stVal) qs.set("status", stVal);
        if (kVal) qs.set("kind", kVal);
        if (useAI) qs.set("ai", "1");
        if (opts?.cursor) qs.set("cursor", opts.cursor);
        const r = await api<{
          clients: ClientRecord[];
          nextCursor?: string;
          aiStatus?: string;
          aiMessage?: string;
          syncPending?: boolean;
          hiddenCount?: number;
        }>(`/api/v1/businesses/${businessId}/clients?${qs.toString()}`);
        const rows = r.clients || [];
        setClients((prev) => (opts?.append ? [...prev, ...rows] : rows));
        setNextCursor(r.nextCursor || "");
        if (typeof r.hiddenCount === "number") setHiddenCount(r.hiddenCount);
        if (r.aiMessage) setAiNote(r.aiMessage);
        setAiLimitHit(limitKindFromError(r.aiMessage || "", r.aiStatus === "ai_limit" ? "ai_limit" : undefined));
        if (
          r.syncPending &&
          !opts?.append &&
          !opts?.cursor &&
          !qVal &&
          !stVal &&
          !kVal
        ) {
          void runBackfill();
        }
      } catch (err) {
        setError((err as Error).message || "Could not load clients.");
      } finally {
        setLoading(false);
        setLoadingMore(false);
        setSearchingAI(false);
      }
    },
    [businessId, query, statusFilter, kindFilter],
  );

  async function runBackfill() {
    if (syncing) return;
    setSyncing(true);
    setSyncText("Gathering clients from existing packages…");
    try {
      let offset = 0;
      for (let round = 0; round < 20; round++) {
        const r = await api<{
          processed: number;
          remaining: number;
          total: number;
          done: boolean;
        }>(`/api/v1/businesses/${businessId}/clients/sync`, {
          method: "POST",
          body: JSON.stringify({ offset, limit: 50 }),
        });
        setSyncText(`Checked ${r.processed} of ${r.total} packages…`);
        if (r.done || r.remaining <= 0) break;
        offset = r.processed;
      }
      setSyncText("");
      await loadList({ q: "", status: "", kind: "" });
      void loadSuggestions(false);
    } catch {
      setSyncText("");
    } finally {
      setSyncing(false);
    }
  }

  const loadSuggestions = useCallback(
    async (useAI: boolean) => {
      setLoadingSugs(true);
      setSugAINote("");
      try {
        const qs = useAI ? "?ai=1" : "";
        const r = await api<{
          suggestions: ClientSuggestion[];
          aiMessage?: string;
          aiStatus?: string;
        }>(`/api/v1/businesses/${businessId}/clients/suggestions${qs}`);
        setSuggestions(r.suggestions || []);
        if (r.aiMessage) setSugAINote(r.aiMessage);
        if (r.aiStatus === "ai_limit") {
          setAiLimitHit("ai");
        }
      } catch {
        setSuggestions([]);
      } finally {
        setLoadingSugs(false);
      }
    },
    [businessId],
  );

  const [organizedAt, setOrganizedAt] = useState(0);

  const loadOrganize = useCallback(async () => {
    try {
      const r = await api<ClientsOrganizeResult>(
        `/api/v1/businesses/${businessId}/clients/organize`,
      );
      setOrganize(r);
      if (r.enabled) setOrganizedAt(Date.now());
    } catch {
      setOrganize(null);
    }
  }, [businessId]);

  const loadTidyReport = useCallback(async () => {
    try {
      const r = await api<{ report: ClientTidyReport }>(
        `/api/v1/businesses/${businessId}/clients/tidy-report`,
      );
      setTidyReport(r.report || null);
      if (
        r.report?.justRan &&
        (r.report.formattedCount > 0 || r.report.mergedCount > 0)
      ) {
        void loadList();
      }
    } catch {
      // Quiet if unavailable
    }
  }, [businessId, loadList]);

  useEffect(() => {
    if (!organizedAt) return;
    // Organizing applies formatting-only changes, so refresh the list, the
    // suggestions left to review, and the report where undo lives.
    void loadList();
    if (!isFiler) void loadSuggestions(false);
    void loadTidyReport();
  }, [organizedAt]);

  const loadDetail = useCallback(
    async (clientId: string) => {
      if (!clientId) {
        setDetail(null);
        setHistory([]);
        return;
      }
      setDetailLoading(true);
      setError("");
      setRevealed({});
      setEditMode(false);
      setConfirmRemove(false);
      try {
        const r = await api<{
          client: ClientRecord;
          history: ClientHistoryEvent[];
        }>(`/api/v1/businesses/${businessId}/clients/${clientId}`);
        setDetail(r.client);
        setHistory(r.history || []);
        setEditName(r.client.displayName || "");
        setEditKind(r.client.kind || "person");
        setEditEmail(r.client.email || "");
        setEditPhone(r.client.phone || "");
        setEditCompany(r.client.companyName || "");
        setEditTags((r.client.tags || []).join(", "));
        setEditNotes(r.client.notes || "");
      } catch (err) {
        setError(
          (err as Error).message || "Could not open this client record.",
        );
        setDetail(null);
      } finally {
        setDetailLoading(false);
      }
    },
    [businessId],
  );

  useEffect(() => {
    void loadList({ q: "", status: "", kind: "" });
    if (!isFiler) void loadSuggestions(false);
    void loadTidyReport();
    void loadOrganize();
  }, [businessId]);

  useEffect(() => {
    void loadDetail(selectedId);
  }, [selectedId, loadDetail]);

  function openClient(id: string) {
    setSearchParams(id ? { tab: "clients", client: id } : { tab: "clients" });
  }

  function handleSearchSubmit(e: FormEvent) {
    e.preventDefault();
    void loadList({
      q: query,
      status: statusFilter,
      kind: kindFilter,
      ai: false,
    });
  }

  async function handleAddClient(e: FormEvent) {
    e.preventDefault();
    if (savingAdd) return;
    setError("");
    if (!addName.trim()) {
      setError("Enter the client's name before saving.");
      focusSoon(() => addNameRef.current);
      return;
    }
    setSavingAdd(true);
    try {
      const r = await api<{ client: ClientRecord }>(
        `/api/v1/businesses/${businessId}/clients`,
        {
          method: "POST",
          body: JSON.stringify({
            kind: addKind,
            displayName: addName.trim(),
            email: addEmail.trim(),
            phone: addPhone.trim(),
            companyName: addCompany.trim(),
            tags: addTags
              .split(",")
              .map((t) => t.trim())
              .filter(Boolean),
            notes: addNotes.trim(),
          }),
        },
      );
      setAddName("");
      setAddEmail("");
      setAddPhone("");
      setAddCompany("");
      setAddTags("");
      setAddNotes("");
      setShowAdd(false);
      setNotice(`Saved ${r.client.displayName}.`);
      await loadList();
      openClient(r.client.id);
    } catch (err) {
      setError((err as Error).message || "Could not save client.");
    } finally {
      setSavingAdd(false);
    }
  }

  async function handleSaveEdit(e: FormEvent) {
    e.preventDefault();
    if (!detail || busyAction) return;
    if (!editName.trim()) {
      setError("Client name cannot be empty.");
      return;
    }
    setBusyAction(true);
    setError("");
    try {
      const r = await api<{ client: ClientRecord }>(
        `/api/v1/businesses/${businessId}/clients/${detail.id}`,
        {
          method: "PATCH",
          body: JSON.stringify({
            kind: editKind,
            displayName: editName.trim(),
            email: editEmail.trim(),
            phone: editPhone.trim(),
            companyName: editCompany.trim(),
            tags: editTags
              .split(",")
              .map((t) => t.trim())
              .filter(Boolean),
            notes: editNotes.trim(),
          }),
        },
      );
      setDetail(r.client);
      setEditMode(false);
      setNotice("Saved client changes.");
      await loadList();
      void loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not save changes.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleAddField(e: FormEvent) {
    e.preventDefault();
    if (!detail || busyAction) return;
    if (!newFieldLabel.trim() || !newFieldValue.trim()) {
      setError("Enter both a detail name and a value.");
      return;
    }
    setBusyAction(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/clients/${detail.id}`, {
        method: "PATCH",
        body: JSON.stringify({
          addFields: [
            {
              label: newFieldLabel.trim(),
              value: newFieldValue.trim(),
              sensitive: newFieldSensitive ? true : undefined,
            },
          ],
        }),
      });
      setNewFieldLabel("");
      setNewFieldValue("");
      setNewFieldSensitive(false);
      setNotice("Added detail. Earlier values are kept in history.");
      await loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not add detail.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleAddContact(e: FormEvent) {
    e.preventDefault();
    if (!detail || busyAction) return;
    if (!newContactName.trim()) {
      setError("Enter the contact person's name.");
      return;
    }
    setBusyAction(true);
    setError("");
    try {
      const nextContacts: ClientContact[] = [
        ...(detail.contacts || []),
        {
          id: "",
          name: newContactName.trim(),
          role: newContactRole.trim(),
          email: newContactEmail.trim(),
          phone: newContactPhone.trim(),
        },
      ];
      await api(`/api/v1/businesses/${businessId}/clients/${detail.id}`, {
        method: "PATCH",
        body: JSON.stringify({ contacts: nextContacts }),
      });
      setNewContactName("");
      setNewContactRole("");
      setNewContactEmail("");
      setNewContactPhone("");
      setNotice("Added contact person.");
      await loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not add contact.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleReveal(field: ClientField) {
    if (!detail) return;
    if (revealed[field.id]) {
      setRevealed((prev) => {
        const cp = { ...prev };
        delete cp[field.id];
        return cp;
      });
      return;
    }
    try {
      const r = await api<{ fieldId: string; value: string }>(
        `/api/v1/businesses/${businessId}/clients/${detail.id}/reveal`,
        { method: "POST", body: JSON.stringify({ fieldId: field.id }) },
      );
      setRevealed((prev) => ({ ...prev, [field.id]: r.value }));
      void loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not reveal this value.");
    }
  }

  async function handleApproveSuggestion(s: ClientSuggestion) {
    setError("");
    try {
      if (s.kind === "merge_duplicate" && s.otherClientId) {
        await api(
          `/api/v1/businesses/${businessId}/clients/${s.clientId}/merge`,
          {
            method: "POST",
            body: JSON.stringify({ sourceClientId: s.otherClientId }),
          },
        );
        setNotice(
          `Merged ${s.otherName || "duplicate"} into ${s.clientName}. You can undo this from the client's page.`,
        );
      } else if (s.kind === "tidy_phone" && s.proposedValue) {
        await api(`/api/v1/businesses/${businessId}/clients/${s.clientId}`, {
          method: "PATCH",
          body: JSON.stringify({
            phone: s.proposedValue,
            sourceKind: "ai_approved",
          }),
        });
        setNotice(`Updated phone for ${s.clientName}.`);
      } else if (s.kind === "tidy_email" && s.proposedValue) {
        await api(`/api/v1/businesses/${businessId}/clients/${s.clientId}`, {
          method: "PATCH",
          body: JSON.stringify({
            email: s.proposedValue,
            sourceKind: "ai_approved",
          }),
        });
        setNotice(`Updated email for ${s.clientName}.`);
      } else if (s.kind === "tidy_name" && s.proposedValue) {
        await api(`/api/v1/businesses/${businessId}/clients/${s.clientId}`, {
          method: "PATCH",
          body: JSON.stringify({
            displayName: s.proposedValue,
            sourceKind: "ai_approved",
          }),
        });
        setNotice(`Updated name for ${s.clientName}.`);
      } else if (
        s.kind === "add_tag" &&
        s.proposedTags &&
        s.proposedTags.length > 0
      ) {
        const cur = clients.find((c) => c.id === s.clientId);
        const mergedTags = [...(cur?.tags || []), ...s.proposedTags];
        await api(`/api/v1/businesses/${businessId}/clients/${s.clientId}`, {
          method: "PATCH",
          body: JSON.stringify({ tags: mergedTags, sourceKind: "ai_approved" }),
        });
        setNotice(`Added tag to ${s.clientName}.`);
      }
      setIgnoredSugs((prev) => [...prev, s.id]);
      await loadList();
      void loadSuggestions(false);
    } catch (err) {
      setError((err as Error).message || "Could not apply suggestion.");
    }
  }

  async function handleMerge() {
    if (!detail || !mergeTargetSourceId || busyAction) return;
    setBusyAction(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/clients/${detail.id}/merge`, {
        method: "POST",
        body: JSON.stringify({ sourceClientId: mergeTargetSourceId }),
      });
      setMergeTargetSourceId("");
      setNotice(
        "Merged client records. You can undo this merge below if needed.",
      );
      await loadList();
      await loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not merge clients.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleUndoMerge(mergeId: string) {
    if (!detail || busyAction) return;
    setBusyAction(true);
    setError("");
    try {
      await api(
        `/api/v1/businesses/${businessId}/clients/${detail.id}/undo-merge`,
        {
          method: "POST",
          body: JSON.stringify({ mergeId }),
        },
      );
      setNotice("Merge undone. Both client records are separate again.");
      await loadList();
      await loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not undo merge.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleHide() {
    if (!detail || busyAction) return;
    setBusyAction(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/clients/${detail.id}/hide`, {
        method: "POST",
      });
      setNotice(
        "Client deleted (hidden). An Admin can undelete this record at any time.",
      );
      openClient("");
      await loadList();
    } catch (err) {
      setError((err as Error).message || "Could not delete client.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleUndelete() {
    if (!detail || busyAction) return;
    setBusyAction(true);
    setError("");
    try {
      await api(
        `/api/v1/businesses/${businessId}/clients/${detail.id}/undelete`,
        {
          method: "POST",
        },
      );
      setNotice("Client restored to active.");
      await loadList();
      await loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not restore client.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleUndoTidy(changeId: string) {
    if (!isAdmin || busyAction) return;
    setBusyAction(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/clients/tidy/undo`, {
        method: "POST",
        body: JSON.stringify({ changeId }),
      });
      setNotice("Undid weekly AI tidy change.");
      await loadTidyReport();
      await loadList();
      if (detail) await loadDetail(detail.id);
    } catch (err) {
      setError((err as Error).message || "Could not undo weekly tidy change.");
    } finally {
      setBusyAction(false);
    }
  }

  async function handleRemove() {
    if (!detail || busyAction) return;
    setBusyAction(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/clients/${detail.id}`, {
        method: "DELETE",
      });
      setNotice(
        "Client record removed. Signed agreements and PDFs were not changed.",
      );
      openClient("");
      await loadList();
    } catch (err) {
      setError((err as Error).message || "Could not remove client record.");
    } finally {
      setBusyAction(false);
    }
  }

  const visibleSuggestions = suggestions.filter(
    (s) => !ignoredSugs.includes(s.id),
  );

  // --- Detail Pane (M3 List-Detail) ---
  const currentFields = (detail?.fields || []).filter((f) => f.current);
  const earlierFields = (detail?.fields || []).filter((f) => !f.current);
  const canEditDetail = canEditRecord(detail);
  const canMergeDetail = Boolean(
    detail &&
    detail.status === "active" &&
    (canManage || (isClerk && ownsClient(detail))),
  );
  const mergeCandidates = clients.filter(
    (c) =>
      c.id !== detail?.id &&
      c.status === "active" &&
      (canManage || (isClerk && ownsClient(c))),
  );
  const detailPane = selectedId ? (
    <section className="sa-card sg-m3-pane-detail" data-guide="client-detail">
      <div
        className="sa-row"
        style={{
          justifyContent: "space-between",
          alignItems: "center",
          marginBottom: 14,
        }}
      >
        <button
          type="button"
          className="sa-btn sa-btn-secondary sa-btn-sm sg-m3-back-compact"
          onClick={() => openClient("")}
          data-guide="client-back"
        >
          Back to Clients
        </button>
        {detail && (
          <div className="sa-row" style={{ gap: 8 }}>
            {detail.status === "hidden" ? (
              isAdmin && (
                <button
                  type="button"
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  onClick={handleUndelete}
                  disabled={busyAction}
                  data-guide="client-undelete-btn"
                >
                  {busyAction ? "Restoring…" : "Undelete client"}
                </button>
              )
            ) : (
              <>
                {canEditDetail ? (
                  <>
                    <button
                      type="button"
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      onClick={() => setEditMode((v) => !v)}
                      data-guide="client-edit-toggle"
                    >
                      {editMode ? "Cancel edit" : "Edit details"}
                    </button>
                    <button
                      type="button"
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      onClick={handleHide}
                      disabled={busyAction}
                      data-guide="client-hide-btn"
                    >
                      Delete
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    disabled
                    title={
                      isFiler
                        ? "Filer can view and search only"
                        : "Only clients you created can be edited"
                    }
                  >
                    Edit ({isFiler ? "view only" : "creator only"})
                  </button>
                )}
                {canManage && (
                  <a
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    href={`/api/v1/businesses/${businessId}/clients/${detail.id}/export`}
                    download
                  >
                    Export JSON
                  </a>
                )}
              </>
            )}
          </div>
        )}
      </div>

      {notice && (
        <Hint as="div"
          className="sa-notice sa-notice-info"
          style={{ marginBottom: 14 }}
        >
          <span>{notice}</span>
        </Hint>
      )}
      {error && (
        <div
          className="sa-notice sa-notice-error"
          role="alert"
          style={{ marginBottom: 14 }}
        >
          <span>{error}</span>
        </div>
      )}

      {detailLoading ? (
        <p className="sa-card-sub" aria-live="polite">
          Loading client…
        </p>
      ) : !detail ? (
        <p className="sa-card-sub">This client record could not be found.</p>
      ) : (
        <>
          <div style={{ marginBottom: 16 }}>
            <div className="cli-row-title" style={{ fontSize: 20 }}>
              <span>{detail.displayName || "Needs a name"}</span>
              {detail.status === "hidden" && (
                <StatusBadge tone="expired">Deleted (hidden)</StatusBadge>
              )}
              {detail.needsName && (
                <StatusBadge tone="pending">Needs a name</StatusBadge>
              )}
              <StatusBadge tone="info">
                {detail.kind === "company" ? "Company" : "Person"}
              </StatusBadge>
            </div>
            {isClerk && !ownsClient(detail) && detail.status === "active" && (
              <p className="sa-card-sub" style={{ marginBottom: 6 }}>
                You can view this client and pick them for a new package. Only
                clients you created can be edited, combined or deleted.
              </p>
            )}
            <p className="sa-card-sub" style={{ marginBottom: 6 }}>
              {[detail.email, detail.phone, detail.companyName]
                .filter(Boolean)
                .join(" · ") || "No contact details saved yet."}
            </p>
            {detail.tags && detail.tags.length > 0 && (
              <div className="sa-row" style={{ gap: 6, marginTop: 6 }}>
                {detail.tags.map((t) => (
                  <span className="cli-tag" key={t}>
                    {t}
                  </span>
                ))}
              </div>
            )}
          </div>

          {editMode && (
            <form
              onSubmit={handleSaveEdit}
              className="cli-field-card"
              style={{ marginBottom: 18 }}
            >
              <h3 style={{ marginTop: 0, marginBottom: 12, fontSize: 15 }}>
                Edit client
              </h3>
              <div className="cli-picker-grid">
                <div className="sa-field">
                  <label className="sa-label" htmlFor="ed-name">
                    Name
                  </label>
                  <input
                    id="ed-name"
                    className="sa-input"
                    value={editName}
                    onChange={(e) => setEditName(e.target.value)}
                    required
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="ed-kind">
                    Type
                  </label>
                  <select
                    id="ed-kind"
                    className="cli-select"
                    value={editKind}
                    onChange={(e) =>
                      setEditKind(e.target.value as "person" | "company")
                    }
                  >
                    <option value="person">Person</option>
                    <option value="company">Company</option>
                  </select>
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="ed-email">
                    Email
                  </label>
                  <input
                    id="ed-email"
                    className="sa-input"
                    type="email"
                    value={editEmail}
                    onChange={(e) => setEditEmail(e.target.value)}
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="ed-phone">
                    Phone
                  </label>
                  <input
                    id="ed-phone"
                    className="sa-input"
                    value={editPhone}
                    onChange={(e) => setEditPhone(e.target.value)}
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="ed-company">
                    Company
                  </label>
                  <input
                    id="ed-company"
                    className="sa-input"
                    value={editCompany}
                    onChange={(e) => setEditCompany(e.target.value)}
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="ed-tags">
                    Tags (comma separated)
                  </label>
                  <input
                    id="ed-tags"
                    className="sa-input"
                    placeholder="tenant, vip"
                    value={editTags}
                    onChange={(e) => setEditTags(e.target.value)}
                  />
                </div>
              </div>
              <div className="sa-field" style={{ marginTop: 10 }}>
                <label className="sa-label" htmlFor="ed-notes">
                  Notes
                </label>
                <textarea
                  id="ed-notes"
                  className="sa-input"
                  rows={3}
                  value={editNotes}
                  onChange={(e) => setEditNotes(e.target.value)}
                />
              </div>
              <button
                type="submit"
                className="sa-btn sa-btn-primary sa-btn-sm"
                disabled={busyAction}
              >
                {busyAction ? "Saving…" : "Save changes"}
              </button>
            </form>
          )}

          {detail.notes && !editMode && (
            <div className="cli-field-card" style={{ marginBottom: 16 }}>
              <div className="cli-field-label">Notes</div>
              <div style={{ whiteSpace: "pre-wrap", fontSize: 14 }}>
                {detail.notes}
              </div>
            </div>
          )}

          <h3 style={{ fontSize: 15, marginBottom: 10 }}>Saved details</h3>
          {currentFields.length === 0 ? (
            <p className="sa-card-sub">
              No extra details yet. Answers filled in by this client on
              submitted agreements appear here automatically
              {canEditDetail ? ", or you can add any detail below." : "."}
            </p>
          ) : (
            <div className="cli-detail-grid">
              {currentFields.map((f) => (
                <div className="cli-field-card" key={f.id}>
                  <div className="cli-field-label">{f.label}</div>
                  <div className="cli-field-val">
                    <span>
                      {f.sensitive ? revealed[f.id] || f.value : f.value}
                    </span>
                    {f.sensitive && (
                      <button
                        type="button"
                        className="sa-btn sa-btn-secondary sa-btn-sm"
                        onClick={() => handleReveal(f)}
                      >
                        {revealed[f.id] ? "Hide" : "Show"}
                      </button>
                    )}
                  </div>
                  <div className="cli-field-src">
                    {f.sourceKind === "package"
                      ? `From ${f.sourcePackageName || "package"} · ${formatDate(f.recordedAt)}`
                      : `Added by ${f.sourceActorName || "team"} · ${formatDate(f.recordedAt)}`}
                  </div>
                </div>
              ))}
            </div>
          )}

          {canEditDetail && (
            <form
              onSubmit={handleAddField}
              className="cli-field-card"
              style={{ marginBottom: 18 }}
            >
              <div className="cli-field-label" style={{ marginBottom: 8 }}>
                Add any detail (ID, company reg, passport, birthday, custom
                note)
              </div>
              <div className="cli-picker-grid">
                <input
                  className="sa-input"
                  placeholder="Detail name (e.g. Company Reg)"
                  value={newFieldLabel}
                  onChange={(e) => setNewFieldLabel(e.target.value)}
                />
                <input
                  className="sa-input"
                  placeholder="Value"
                  value={newFieldValue}
                  onChange={(e) => setNewFieldValue(e.target.value)}
                />
              </div>
              <div
                className="sa-row"
                style={{
                  justifyContent: "space-between",
                  alignItems: "center",
                  marginTop: 10,
                }}
              >
                <label className="sa-checkbox-row" style={{ marginBottom: 0 }}>
                  <input
                    type="checkbox"
                    checked={newFieldSensitive}
                    onChange={(e) => setNewFieldSensitive(e.target.checked)}
                  />
                  <span className="sa-checkbox-text">
                    Keep masked and hidden from AI
                  </span>
                </label>
                <button
                  type="submit"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={busyAction}
                >
                  Add detail
                </button>
              </div>
            </form>
          )}

          {earlierFields.length > 0 && (
            <details style={{ marginBottom: 16 }}>
              <summary
                style={{
                  cursor: "pointer",
                  fontSize: 13.5,
                  color: "var(--signing-text-secondary)",
                }}
              >
                Earlier values ({earlierFields.length})
              </summary>
              <div className="cli-detail-grid" style={{ marginTop: 10 }}>
                {earlierFields.map((f) => (
                  <div className="cli-field-card" key={f.id}>
                    <div className="cli-field-label">{f.label} (earlier)</div>
                    <div className="cli-field-val">{f.value}</div>
                    <div className="cli-field-src">
                      {formatDate(f.recordedAt)}
                    </div>
                  </div>
                ))}
              </div>
            </details>
          )}

          {detail.kind === "company" && (
            <div style={{ marginBottom: 18 }}>
              <h3 style={{ fontSize: 15, marginBottom: 8 }}>Contact people</h3>
              {(detail.contacts || []).length > 0 && (
                <div className="cli-detail-grid">
                  {(detail.contacts || []).map((ct) => (
                    <div className="cli-field-card" key={ct.id}>
                      <div className="cli-field-val">{ct.name}</div>
                      <div className="cli-field-src">
                        {[ct.role, ct.email, ct.phone]
                          .filter(Boolean)
                          .join(" · ")}
                      </div>
                    </div>
                  ))}
                </div>
              )}
              {canEditDetail && (
                <form onSubmit={handleAddContact} className="cli-field-card">
                  <div className="cli-picker-grid">
                    <input
                      className="sa-input"
                      placeholder="Contact name"
                      value={newContactName}
                      onChange={(e) => setNewContactName(e.target.value)}
                    />
                    <input
                      className="sa-input"
                      placeholder="Role (e.g. Director)"
                      value={newContactRole}
                      onChange={(e) => setNewContactRole(e.target.value)}
                    />
                    <input
                      className="sa-input"
                      placeholder="Email"
                      value={newContactEmail}
                      onChange={(e) => setNewContactEmail(e.target.value)}
                    />
                    <input
                      className="sa-input"
                      placeholder="Phone"
                      value={newContactPhone}
                      onChange={(e) => setNewContactPhone(e.target.value)}
                    />
                  </div>
                  <button
                    type="submit"
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    style={{ marginTop: 10 }}
                    disabled={busyAction}
                  >
                    Add contact person
                  </button>
                </form>
              )}
            </div>
          )}

          <h3 style={{ fontSize: 15, marginBottom: 10 }}>
            Agreements ({(detail.packageLinks || []).length})
          </h3>
          {(detail.packageLinks || []).length === 0 ? (
            <p className="sa-card-sub">No agreements linked yet.</p>
          ) : (
            <div className="cli-list" style={{ marginBottom: 18 }}>
              {(detail.packageLinks || []).map((l) => (
                <Link
                  key={`${l.packageId}:${l.clientIndex}`}
                  className="cli-row"
                  style={{ textDecoration: "none" }}
                  to={`/app/b/${businessId}/packages/${l.packageId}`}
                >
                  <div className="cli-row-main">
                    <div className="cli-row-title">{l.packageName}</div>
                    <div className="cli-row-meta">
                      Updated {formatDate(l.updatedAt)}
                    </div>
                  </div>
                  <StatusBadge tone={statusTone(l.status)}>
                    {statusLabel(l.status)}
                  </StatusBadge>
                </Link>
              ))}
            </div>
          )}

          {detail.merges &&
            detail.merges.some((m) => !m.undone) &&
            canMergeDetail && (
              <div className="cli-field-card" style={{ marginBottom: 16 }}>
                <div className="cli-field-label">Recent merges</div>
                {detail.merges
                  .filter((m) => !m.undone)
                  .map((m) => (
                    <div className="cli-suggestion-item" key={m.mergeId}>
                      <div>
                        <strong>Merged {m.sourceName}</strong> on{" "}
                        {formatDate(m.mergedAt)}
                      </div>
                      <button
                        type="button"
                        className="sa-btn sa-btn-secondary sa-btn-sm"
                        onClick={() => handleUndoMerge(m.mergeId)}
                        disabled={busyAction}
                      >
                        Undo merge
                      </button>
                    </div>
                  ))}
              </div>
            )}

          {detail.status === "active" && (
            <div className="cli-field-card" style={{ marginBottom: 16 }}>
              <div className="cli-field-label" style={{ marginBottom: 8 }}>
                Combine a duplicate into this client
              </div>
              {canMergeDetail ? (
                <div
                  className="sa-row"
                  style={{ gap: 8, alignItems: "center" }}
                >
                  <select
                    className="cli-select"
                    value={mergeTargetSourceId}
                    onChange={(e) => setMergeTargetSourceId(e.target.value)}
                    aria-label="Choose duplicate client to combine"
                  >
                    <option value="">Choose another client…</option>
                    {mergeCandidates.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.displayName || "Needs a name"}{" "}
                        {c.email ? `(${c.email})` : ""}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    disabled={!mergeTargetSourceId || busyAction}
                    onClick={handleMerge}
                  >
                    Combine
                  </button>
                </div>
              ) : (
                <p className="sa-card-sub" style={{ marginBottom: 0 }}>
                  {isFiler
                    ? "Filer can view and search only."
                    : "Clerks can only combine clients they created."}
                </p>
              )}
            </div>
          )}

          <details style={{ marginBottom: 16 }}>
            <summary
              style={{
                cursor: "pointer",
                fontSize: 13.5,
                color: "var(--signing-text-secondary)",
              }}
            >
              Client record history ({history.length})
            </summary>
            <div className="cli-list" style={{ marginTop: 10 }}>
              {history.map((h) => (
                <div className="cli-field-card" key={h.id}>
                  <div style={{ fontSize: 13.5 }}>{h.summary}</div>
                  <div className="cli-field-src">
                    {[h.actorName, h.actorRole, formatDate(h.createdAt)]
                      .filter(Boolean)
                      .join(" · ")}
                  </div>
                </div>
              ))}
            </div>
          </details>

          {canManage && (
            <div className="cli-danger-zone">
              <div className="cli-field-label" style={{ color: "#fca5a5" }}>
                Remove client record (POPIA)
              </div>
              <p className="sa-card-sub" style={{ marginBottom: 10 }}>
                Removes this client's personal details from the Clients
                directory and keeps them from returning from older packages.
                Signed agreements, PDFs and signing records are never changed.
              </p>
              {!canManage ? (
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled
                >
                  Remove client (Admin or Manager only)
                </button>
              ) : !confirmRemove ? (
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  onClick={() => setConfirmRemove(true)}
                >
                  Remove client record
                </button>
              ) : (
                <div className="sa-row" style={{ gap: 8 }}>
                  <button
                    type="button"
                    className="sa-btn sa-btn-primary sa-btn-sm"
                    style={{ background: "#b91c1c" }}
                    onClick={handleRemove}
                    disabled={busyAction}
                  >
                    {busyAction ? "Removing…" : "Yes, remove client record"}
                  </button>
                  <button
                    type="button"
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    onClick={() => setConfirmRemove(false)}
                  >
                    Cancel
                  </button>
                </div>
              )}
            </div>
          )}
        </>
      )}
    </section>
  ) : (
    <section
      className="sa-card sg-m3-pane-detail"
      data-empty-hide="true"
      aria-label="Client details"
    >
      <h2 className="sa-card-title">Select a client</h2>
      <Hint as="p" fixed="pages-clientspanel-1b2154e" className="sa-card-sub" style={{ marginBottom: 0 }}>
        Pick any client on the left to inspect their details, linked agreements,
        history and AI suggestions, or click <strong>Add client</strong> to
        create a new record.
      </Hint>
    </section>
  );

  // --- List Pane + Detail Pane (Material 3 List-Detail) ---
  return (
    <>
      {tidyReport && tidyReport.status !== "pending" && (
        <details className="cli-tidy-report" data-guide="clients-tidy-report">
          <summary>
            <span>
              <strong>Weekly AI tidy</strong>
              {tidyReport.lastRunAt
                ? ` (${formatDate(tidyReport.lastRunAt)})`
                : ""}
              :{" "}
              {tidyReport.status === "budget_exhausted" ||
              tidyReport.status === "not_configured" ||
              tidyReport.status === "error" ||
              tidyReport.status === "off"
                ? tidyReport.message || "Skipped this run."
                : tidyReport.items.length === 0
                  ? tidyReport.message ||
                    "All visible client records look tidy."
                  : [
                      tidyReport.formattedCount > 0 &&
                        `${tidyReport.formattedCount} formatted`,
                      tidyReport.mergedCount > 0 &&
                        `${tidyReport.mergedCount} combined`,
                      tidyReport.flaggedCount > 0 &&
                        `${tidyReport.flaggedCount} flagged to review`,
                    ]
                      .filter(Boolean)
                      .join(", ") || "All changes undone."}
            </span>
            {tidyReport.items.length > 0 && (
              <span className="cli-tidy-meta">
                Details ({tidyReport.items.length})
              </span>
            )}
          </summary>
          {tidyReport.items.length > 0 && (
            <ul className="cli-tidy-list">
              {tidyReport.items.map((it) => (
                <li className="cli-tidy-item" key={it.id}>
                  <span>
                    {it.summary}
                    {it.reason && it.kind === "flagged"
                      ? ` - ${it.reason}`
                      : ""}
                    {it.undone ? " (undone)" : ""}
                  </span>
                  {isAdmin &&
                    !it.undone &&
                    (it.kind === "format" || it.kind === "merged") && (
                      <button
                        type="button"
                        className="cli-tidy-undo"
                        disabled={busyAction}
                        onClick={() => handleUndoTidy(it.id)}
                      >
                        Undo
                      </button>
                    )}
                </li>
              ))}
            </ul>
          )}
        </details>
      )}
      <ClientsAIConsentDialog
        open={Boolean(isAdmin && consent && !consent.decided)}
        busy={promptBusy}
        error={promptError}
        onConfirm={() => {
          void (async () => {
            setPromptBusy(true);
            setPromptError("");
            try {
              const view = await saveClientsAIConsent(businessId, true, true);
              setConsent(view);
              void loadTidyReport();
              void loadOrganize();
            } catch (err) {
              setPromptError((err as Error).message || "Could not save this choice.");
            } finally {
              setPromptBusy(false);
            }
          })();
        }}
        onDecline={() => {
          void (async () => {
            setPromptBusy(true);
            setPromptError("");
            try {
              const view = await saveClientsAIConsent(businessId, false, false);
              setConsent(view);
            } catch (err) {
              setPromptError((err as Error).message || "Could not save this choice.");
            } finally {
              setPromptBusy(false);
            }
          })();
        }}
      />
          {isAdmin && consent?.decided && (
            <ClientsAIOrganizeSetting
              businessId={businessId}
              actorRole={actorRole}
              compact
              onChanged={(view) => {
                setConsent(view);
                void loadTidyReport();
                void loadOrganize();
              }}
            />
          )}

          {aiOn && organize?.enabled && (
            <div className="cli-organize-card" data-guide="clients-organize">
              <strong style={{ fontSize: 14 }}>This business's clients</strong>
              <div className="cli-organize-stats">
                <div className="cli-organize-stat">
                  <strong>{organize.summary.people}</strong>
                  <span>People</span>
                </div>
                <div className="cli-organize-stat">
                  <strong>{organize.summary.companies}</strong>
                  <span>Companies</span>
                </div>
                <div className="cli-organize-stat">
                  <strong>{organize.summary.missingEmail}</strong>
                  <span>Missing email</span>
                </div>
                <div className="cli-organize-stat">
                  <strong>{organize.summary.waitingToSign}</strong>
                  <span>Waiting to sign</span>
                </div>
              </div>
              {organize.comparisons.length > 0 && (
                <div style={{ marginTop: 12 }}>
                  <div className="cli-field-label">Compare records</div>
                  {organize.comparisons.slice(0, 4).map((pair) => (
                    <div className="cli-suggestion-item" key={`${pair.clientId}:${pair.otherClientId}`}>
                      <div>
                        <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                          {pair.clientName} and {pair.otherName}
                        </div>
                        <div className="cli-row-meta">
                          {[...(pair.shared || []), ...(pair.differences || [])].join(" · ") ||
                            "These records share a contact detail."}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
              {organize.autofill.length > 0 && canCreate && (
                <div style={{ marginTop: 12 }}>
                  <div className="cli-field-label">Fill missing details from this business</div>
                  {organize.autofill.slice(0, 4).map((fill) => (
                    <div className="cli-suggestion-item" key={fill.id}>
                      <div>
                        <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                          Add {fill.field === "companyName" ? "company" : fill.field} for {fill.clientName}
                        </div>
                        <div className="cli-row-meta">{fill.reason}</div>
                      </div>
                      <button
                        type="button"
                        className="sa-btn sa-btn-primary sa-btn-sm"
                        onClick={() => {
                          void (async () => {
                            setError("");
                            try {
                              const body: Record<string, string> = { sourceKind: "ai_approved" };
                              if (fill.field === "email") body.email = fill.proposedValue;
                              if (fill.field === "phone") body.phone = fill.proposedValue;
                              if (fill.field === "companyName") body.companyName = fill.proposedValue;
                              await api(`/api/v1/businesses/${businessId}/clients/${fill.clientId}`, {
                                method: "PATCH",
                                body: JSON.stringify(body),
                              });
                              setNotice(`Updated ${fill.clientName} with a detail this business already holds.`);
                              await loadList();
                              void loadOrganize();
                            } catch (err) {
                              setError((err as Error).message || "Could not fill this detail.");
                            }
                          })();
                        }}
                      >
                        Use this detail
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

      <div
        className="sg-m3-list-detail"
        data-detail-open={selectedId ? "true" : "false"}
      >
        <section
          className="sa-card sg-m3-pane-list cli-m3-list-pane"
          data-guide="clients-panel"
        >
          <div
            className="sa-row"
            style={{
              justifyContent: "space-between",
              alignItems: "flex-start",
              gap: 12,
              marginBottom: 10,
            }}
          >
            <div>
              <h2 className="sa-card-title" style={{ marginBottom: 4 }}>
                Clients
              </h2>
              <p className="sa-card-sub" style={{ marginBottom: 0 }}>
                Everyone your business has sent a signing package to, plus any
                clients you add by hand.
              </p>
            </div>
            {canCreate ? (
              <button
                type="button"
                className="sa-btn sa-btn-primary sa-btn-sm"
                data-guide="clients-add-btn"
                onClick={() => {
                  setShowAdd((v) => !v);
                  focusSoon(() => addNameRef.current);
                }}
              >
                {showAdd ? "Close form" : "Add client"}
              </button>
            ) : (
              <button
                type="button"
                className="sa-btn sa-btn-secondary sa-btn-sm"
                disabled
                title="Filer can view and search only"
              >
                Add client (view only)
              </button>
            )}
          </div>

          <Hint as="div" fixed="pages-clientspanel-e99ae74" className="cli-privacy-note">
            Details here are gathered automatically from your signing packages
            once a client submits their part, or added by your team. Signatures,
            initials, PINs and IP addresses are never stored here. ID, passport,
            tax and bank numbers stay masked until you click Show, and are never
            sent to AI. Optional AI search and suggestions use Google's paid
            Gemini API, where prompts are not used to train Google's models (
            <a
              href="https://ai.google.dev/gemini-api/terms"
              target="_blank"
              rel="noopener noreferrer"
            >
              Google Gemini API Terms
            </a>
            ).
          </Hint>

          {syncing && syncText && (
            <div
              className="sa-notice sa-notice-info"
              role="status"
              style={{ marginBottom: 14 }}
            >
              <span>{syncText}</span>
            </div>
          )}
          {notice && (
            <Hint as="div"
              className="sa-notice sa-notice-info"
              style={{ marginBottom: 14 }}
            >
              <span>{notice}</span>
            </Hint>
          )}
          {error && (
            <div
              className="sa-notice sa-notice-error"
              role="alert"
              style={{ marginBottom: 14 }}
            >
              <span>{error}</span>
            </div>
          )}

          {showAdd && (
            <form
              onSubmit={handleAddClient}
              className="cli-field-card"
              style={{ marginBottom: 16 }}
              noValidate
            >
              <h3 style={{ marginTop: 0, marginBottom: 12, fontSize: 15 }}>
                Add a client
              </h3>
              <div className="cli-picker-grid">
                <div className="sa-field">
                  <label className="sa-label" htmlFor="add-cli-name">
                    Name
                  </label>
                  <input
                    ref={addNameRef}
                    id="add-cli-name"
                    className="sa-input"
                    placeholder="e.g. Thabo Mokoena or Karoo Solar (Pty) Ltd"
                    value={addName}
                    onChange={(e) => setAddName(e.target.value)}
                    required
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="add-cli-kind">
                    Type
                  </label>
                  <select
                    id="add-cli-kind"
                    className="cli-select"
                    value={addKind}
                    onChange={(e) =>
                      setAddKind(e.target.value as "person" | "company")
                    }
                  >
                    <option value="person">Person</option>
                    <option value="company">Company</option>
                  </select>
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="add-cli-email">
                    Email
                  </label>
                  <input
                    id="add-cli-email"
                    className="sa-input"
                    type="email"
                    placeholder="name@example.co.za"
                    value={addEmail}
                    onChange={(e) => setAddEmail(e.target.value)}
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="add-cli-phone">
                    Phone
                  </label>
                  <input
                    id="add-cli-phone"
                    className="sa-input"
                    type="tel"
                    placeholder="+27 82 123 4567"
                    value={addPhone}
                    onChange={(e) => setAddPhone(e.target.value)}
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="add-cli-company">
                    Company (optional)
                  </label>
                  <input
                    id="add-cli-company"
                    className="sa-input"
                    value={addCompany}
                    onChange={(e) => setAddCompany(e.target.value)}
                  />
                </div>
                <div className="sa-field">
                  <label className="sa-label" htmlFor="add-cli-tags">
                    Tags (optional, comma separated)
                  </label>
                  <input
                    id="add-cli-tags"
                    className="sa-input"
                    placeholder="tenant, director"
                    value={addTags}
                    onChange={(e) => setAddTags(e.target.value)}
                  />
                </div>
              </div>
              <div className="sa-field" style={{ marginTop: 10 }}>
                <label className="sa-label" htmlFor="add-cli-notes">
                  Notes (optional)
                </label>
                <textarea
                  id="add-cli-notes"
                  className="sa-input"
                  rows={2}
                  value={addNotes}
                  onChange={(e) => setAddNotes(e.target.value)}
                />
              </div>
              <button
                type="submit"
                className="sa-btn sa-btn-primary sa-btn-sm"
                disabled={savingAdd}
              >
                {savingAdd ? "Saving…" : "Save client"}
              </button>
            </form>
          )}

          {visibleSuggestions.length > 0 && (
            <div className="cli-suggestions" data-guide="clients-suggestions">
              <div
                className="sa-row"
                style={{
                  justifyContent: "space-between",
                  alignItems: "center",
                  marginBottom: 6,
                }}
              >
                <strong style={{ fontSize: 14 }}>
                  Suggestions to review ({visibleSuggestions.length})
                </strong>
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={loadingSugs || !aiOn}
                  title={!aiOn ? aiOffReason : undefined}
                  onClick={() => {
                    if (!aiOn) {
                      setError(aiOffReason);
                      return;
                    }
                    void loadSuggestions(true);
                  }}
                >
                  {loadingSugs ? "Checking…" : "Get AI ideas"}
                </button>
              </div>
              {sugAINote && (
                <Hint as="p" className="sa-card-sub" style={{ marginBottom: 8 }}>
                  {sugAINote}
                </Hint>
              )}
              {visibleSuggestions.slice(0, 6).map((s) => (
                <div className="cli-suggestion-item" key={s.id}>
                  <div>
                    <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                      {s.title}
                    </div>
                    <div className="cli-row-meta">{s.reason}</div>
                  </div>
                  <div className="sa-row" style={{ gap: 6 }}>
                    <button
                      type="button"
                      className="sa-btn sa-btn-primary sa-btn-sm"
                      onClick={() => handleApproveSuggestion(s)}
                    >
                      Approve
                    </button>
                    <button
                      type="button"
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      onClick={() => setIgnoredSugs((prev) => [...prev, s.id])}
                    >
                      Ignore
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}

          <form
            onSubmit={handleSearchSubmit}
            className="cli-toolbar"
            role="search"
          >
            <div className="cli-search-wrap">
              <input
                className="sa-input"
                type="search"
                data-guide="clients-search"
                aria-label="Search clients"
                placeholder="Search by name, email, phone, tag or plain words like 'clients who haven't signed yet'"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
              <button
                type="submit"
                className="sa-btn sa-btn-secondary sa-btn-sm"
              >
                Search
              </button>
            </div>
            <div className="cli-filters">
              <select
                className="cli-select"
                aria-label="Filter by agreement status"
                value={statusFilter}
                onChange={(e) => {
                  setStatusFilter(e.target.value);
                  void loadList({ status: e.target.value });
                }}
              >
                <option value="">All statuses</option>
                <option value="unsigned">Waiting to sign</option>
                <option value="signed">Signed</option>
                <option value="pending_review">Waiting for business</option>
                <option value="declined">Declined</option>
                <option value="expired">Expired</option>
                <option value="trash">In Trash</option>
                <option value="needs_name">Needs a name</option>
                {isAdmin && (hiddenCount > 0 || statusFilter === "hidden") && (
                  <option value="hidden">
                    Deleted / hidden ({hiddenCount})
                  </option>
                )}
              </select>
              <select
                className="cli-select"
                aria-label="Filter by client type"
                value={kindFilter}
                onChange={(e) => {
                  setKindFilter(e.target.value);
                  void loadList({ kind: e.target.value });
                }}
              >
                <option value="">People &amp; companies</option>
                <option value="person">People</option>
                <option value="company">Companies</option>
              </select>
            </div>
          </form>

          {aiNote && !aiLimitHit && (
            <Hint as="div"
              className="sa-notice sa-notice-info"
              style={{ marginBottom: 12 }}
            >
              <span>{aiNote}</span>
            </Hint>
          )}
          {aiLimitHit && (aiNote || sugAINote) && (
            <div style={{ marginBottom: 12 }}>
              <LimitPrompt businessId={businessId} limit="ai" message={aiNote || sugAINote} />
            </div>
          )}

          {loading ? (
            <p className="sa-card-sub" aria-live="polite">
              Loading clients…
            </p>
          ) : clients.length === 0 ? (
            query.trim() ? (
              <div
                className="sa-notice sa-notice-info"
                style={{
                  alignItems: "center",
                  justifyContent: "space-between",
                  flexWrap: "wrap",
                  gap: 10,
                }}
              >
                <span>No direct matches for "{query}".</span>
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={searchingAI || !aiOn}
                  title={!aiOn ? aiOffReason : undefined}
                  onClick={() => {
                    if (!aiOn) {
                      setError(aiOffReason);
                      return;
                    }
                    void loadList({
                      q: query,
                      status: statusFilter,
                      kind: kindFilter,
                      ai: true,
                    });
                  }}
                >
                  {searchingAI ? "Checking with AI…" : "Try AI search"}
                </button>
                {!aiOn && (
                  <span className="sa-card-sub" style={{ marginBottom: 0 }}>
                    {aiOffReason}
                  </span>
                )}
              </div>
            ) : (
              <EmptyState
                role="concierge"
                title="No clients yet"
                description="As soon as you create or send a signing package, your client appears here with their contact details and agreements. You can also add a client by hand."
                action={
                  <button
                    type="button"
                    className="sa-btn sa-btn-primary sa-btn-sm"
                    onClick={() => {
                      setShowAdd(true);
                      focusSoon(() => addNameRef.current);
                    }}
                  >
                    Add your first client
                  </button>
                }
              />
            )
          ) : (
            <>
              <div className="cli-list">
                {clients.map((c) => {
                  const links = c.packageLinks || [];
                  const latest = links[0];
                  return (
                    <button
                      key={c.id}
                      type="button"
                      className="cli-row"
                      onClick={() => openClient(c.id)}
                    >
                      <div className="cli-row-main">
                        <div className="cli-row-title">
                          <span>{c.displayName || "Needs a name"}</span>
                          {c.needsName && (
                            <StatusBadge tone="pending">
                              Needs a name
                            </StatusBadge>
                          )}
                          {c.kind === "company" && (
                            <StatusBadge tone="info">Company</StatusBadge>
                          )}
                        </div>
                        <div className="cli-row-meta">
                          {[c.email, c.phone, c.companyName]
                            .filter(Boolean)
                            .join(" · ") || "No contact info yet"}
                        </div>
                      </div>
                      <div className="cli-row-right">
                        {(c.tags || []).slice(0, 3).map((t) => (
                          <span className="cli-tag" key={t}>
                            {t}
                          </span>
                        ))}
                        {latest && (
                          <StatusBadge tone={statusTone(latest.status)}>
                            {links.length}{" "}
                            {links.length === 1 ? "agreement" : "agreements"} ·{" "}
                            {statusLabel(latest.status)}
                          </StatusBadge>
                        )}
                      </div>
                    </button>
                  );
                })}
              </div>
              {nextCursor && (
                <div style={{ marginTop: 14, textAlign: "center" }}>
                  <button
                    type="button"
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    disabled={loadingMore}
                    onClick={() =>
                      loadList({ cursor: nextCursor, append: true })
                    }
                  >
                    {loadingMore ? "Loading…" : "Load more clients"}
                  </button>
                </div>
              )}
            </>
          )}
        </section>
        {detailPane}
      </div>
    </>
  );
}
