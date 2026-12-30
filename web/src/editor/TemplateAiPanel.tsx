import { attachTemplateFile, IMPORT_SIZE_MESSAGE, MAX_UPLOAD_BYTES } from "./importFile";
import { FormEvent, useEffect, useRef, useState } from "react";
import { api, ApiError } from "../api";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { FieldInfo } from "./sourceHtml";
import {
  HelperFocus,
  HelperProposal,
  HelperTurn,
  cleanPart,
  docStamp,
  isNoReply,
  isYesReply,
} from "./templateAi";
import "./TemplateAiPanel.css";

type DocValue = { headerHtml: string; bodyHtml: string; footerHtml: string };

type HelperResponse = {
  status: string;
  reply?: string;
  message?: string;
  focus?: { part?: string; quote?: string } | null;
  proposal?: { part?: string; find?: string; replace?: string; summary?: string; newFields?: HelperProposal["newFields"]; requireInitialsEveryPage?: boolean } | null;
  docStamp?: string;
};

type Props = {
  businessId: string;
  templateId?: string;
  fields: FieldInfo[];
  getDocument: () => DocValue;
  onFocus: (focus: HelperFocus) => void;
  onApply: (proposal: HelperProposal, stamp: string) => Promise<{ ok: boolean; reason?: string }>;
  pendingInsert?: string | null;
  onInsertChoice?: (where: "cursor" | "end") => void;
  /** A file imported into the editor that should be converted into a signable template. */
  pendingConvert?: { html: string; name: string } | null;
  onConvertDone?: () => void;
  /** Plain-text fallback when the AI conversion cannot propose blocks. */
  onConvertFallback?: () => void;
};

const WELCOME =
  "I'm the Helper. I can read this template with you. Ask me to find a clause, or to suggest a change. I'll only change the page after you say yes. Nothing is saved until you press Save template.";

export default function TemplateAiPanel({ businessId, templateId = "", fields, getDocument, onFocus, onApply, pendingInsert, onInsertChoice, pendingConvert, onConvertDone, onConvertFallback }: Props) {
  const [turns, setTurns] = useState<HelperTurn[]>([{ role: "assistant", content: WELCOME }]);
  const [draft, setDraft] = useState("");
  const [waiting, setWaiting] = useState(false);
  const [applying, setApplying] = useState(false);
  const [pending, setPending] = useState<{ proposal: HelperProposal; stamp: string } | null>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const attachRef = useRef<HTMLInputElement>(null);
  const [attach, setAttach] = useState<{ name: string; base64?: string; uploadId?: string } | null>(null);
  const [attaching, setAttaching] = useState(false);
  const [limitHit, setLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");
  const [limitMessage, setLimitMessage] = useState("");

  useEffect(() => {
    if (pendingInsert) {
      push("assistant", "I've read the file. Should I put it at the cursor, or at the end of the document?");
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingInsert]);

  useEffect(() => {
    listRef.current?.scrollTo({ top: listRef.current.scrollHeight });
  }, [turns, waiting, pending, applying]);

  const focusInput = () => {
    requestAnimationFrame(() => inputRef.current?.focus());
  };

  const push = (role: HelperTurn["role"], content: string) => {
    setTurns((prev) => [...prev, { role, content }]);
  };

  const applyPending = async () => {
    if (!pending || applying) return;
    setApplying(true);
    const result = await onApply(pending.proposal, pending.stamp);
    setApplying(false);
    setPending(null);
    if (result.ok) {
      push("assistant", "The change is on the page. It isn't saved yet. Press Undo if you want it back, or Save template when you're happy.");
    } else {
      push("assistant", result.reason || "I did not apply that change, because the document is no longer the same as when I suggested it. Ask me again if you still want the edit.");
    }
    focusInput();
  };

  const convertSeq = useRef(0);
  useEffect(() => {
    if (!pendingConvert) return;
    const seq = ++convertSeq.current;
    void (async () => {
      setPending(null);
      push("assistant", "I'm reading " + (pendingConvert.name || "the file") + " and turning it into a ready-to-sign template. Please wait.");
      setWaiting(true);
      try {
        const doc = getDocument();
        const res = await api<HelperResponse>(`/v1/businesses/${businessId}/templates/helper`, {
          method: "POST",
          body: JSON.stringify({
            message: "Turn this imported document into a ready-to-sign template. Copy all of its text in full, and add blocks for the parties, fill-in blanks, signatures, initials and signing dates.",
            templateId: templateId || undefined,
            headerHtml: doc.headerHtml,
            bodyHtml: doc.bodyHtml,
            footerHtml: doc.footerHtml,
            fields: fields.map((f) => ({ id: f.id, label: f.label, type: f.type, party: f.party })),
            sourceHtml: pendingConvert.html,
            convert: true,
          }),
        });
        if (seq !== convertSeq.current) return;
        setWaiting(false);
        if (res.status !== "ok" || !res.proposal?.find || !res.proposal.replace || !res.proposal.newFields?.length) {
          push("assistant", (res.message || res.reply || "I couldn't turn that file into blocks.") + " I've kept the imported text so you can add blocks yourself. Nothing is saved until you press Save template.");
          onConvertFallback?.();
          onConvertDone?.();
          return;
        }
        push("assistant", (res.reply || "I've prepared a ready-to-sign version of the imported document.").replace(/—/g, "-"));
        const proposal: HelperProposal = {
          part: cleanPart(res.proposal.part),
          find: res.proposal.find,
          replace: res.proposal.replace,
          summary: (res.proposal.summary || "Add the imported document as a ready-to-sign template.").replace(/—/g, "-"),
          newFields: res.proposal.newFields,
          requireInitialsEveryPage: Boolean(res.proposal.requireInitialsEveryPage),
        };
        setPending({ proposal, stamp: docStamp(doc.headerHtml, doc.bodyHtml, doc.footerHtml) });
        push("assistant", "Reply yes to put this on the page, or no to leave the template as it is. Nothing is saved until you press Save template.");
      } catch (err) {
        if (seq !== convertSeq.current) return;
        setWaiting(false);
        push("assistant", ((err as Error).message || "The Helper cannot answer right now.") + " I've kept the imported text so you can add blocks yourself.");
        onConvertFallback?.();
      }
      onConvertDone?.();
    })();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingConvert]);

  const send = async (raw: string) => {
    const text = raw.trim();
    if (!text || waiting || applying) return;
    setDraft("");
    push("user", text);

    if (pending && isYesReply(text)) {
      await applyPending();
      return;
    }
    if (pending && isNoReply(text)) {
      setPending(null);
      push("assistant", "I left the template as it is. Tell me if you want a different change.");
      focusInput();
      return;
    }
    if (pendingInsert && onInsertChoice) {
      if (/\b(cursor|here|caret)\b/i.test(text)) {
        onInsertChoice("cursor");
        push("assistant", "I've put the file at the cursor. Undo still works. Nothing is saved until you press Save template.");
        focusInput();
        return;
      }
      if (/\b(end|bottom|last)\b/i.test(text)) {
        onInsertChoice("end");
        push("assistant", "I've put the file at the end. Undo still works. Nothing is saved until you press Save template.");
        focusInput();
        return;
      }
    }

    setWaiting(true);
    try {
      const doc = getDocument();
      const history = turns.slice(-8).map((t) => ({ role: t.role, content: t.content }));
      const res = await api<HelperResponse>(`/v1/businesses/${businessId}/templates/helper`, {
        method: "POST",
        body: JSON.stringify({
          message: text,
          history,
          templateId: templateId || undefined,
          headerHtml: doc.headerHtml,
          bodyHtml: doc.bodyHtml,
          footerHtml: doc.footerHtml,
          fields: fields.map((f) => ({ id: f.id, label: f.label, type: f.type, party: f.party })),
          fileName: attach?.name,
          fileBase64: attach?.base64,
          uploadId: attach?.uploadId,
        }),
      });
      setWaiting(false);
      setAttach(null);
      if (res.status === "daily_limit" || res.status === "not_configured" || res.status === "error") {
        push("assistant", res.message || "The Helper cannot answer right now. You can still edit the template yourself.");
        focusInput();
        return;
      }
      const reply = (res.reply || "I'm here. What would you like to do with this template?").replace(/\u2014/g, "-");
      push("assistant", reply);
      if (res.focus?.quote) {
        onFocus({ part: cleanPart(res.focus.part), quote: res.focus.quote });
      }
      if (res.proposal?.find && res.proposal.replace) {
        const proposal: HelperProposal = {
          part: cleanPart(res.proposal.part),
          find: res.proposal.find,
          replace: res.proposal.replace,
          summary: (res.proposal.summary || "Change this part of the template.").replace(/\u2014/g, "-"),
          newFields: Array.isArray(res.proposal.newFields) ? res.proposal.newFields : undefined,
          requireInitialsEveryPage: Boolean(res.proposal.requireInitialsEveryPage),
        };
        setPending({ proposal, stamp: docStamp(doc.headerHtml, doc.bodyHtml, doc.footerHtml) });
        if (!/\byes\b/i.test(reply)) {
          push("assistant", "Reply yes if you want me to apply this change, or no to leave the template as it is.");
        }
      } else {
        setPending(null);
      }
    } catch (err) {
      setWaiting(false);
      const apiErr = err instanceof ApiError ? err : null;
      const msg = apiErr ? apiErr.message : "The Helper cannot answer right now. You can still edit the template yourself.";
      const kind = apiErr ? limitKindFromError(apiErr.message || "", apiErr.code) : "";
      if (kind) {
        setLimitHit(kind);
        setLimitMessage(msg);
      }
      push("assistant", msg.replace(/\u2014/g, "-"));
    }
    focusInput();
  };

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    void send(draft);
  };

  return (
    <aside className="sg-ai" aria-labelledby="sg-ai-title">
      <div className="sg-ai-head">
        <img src="/ask/helper-avatar.png" alt="" width={40} height={40} />
        <div>
          <h2 id="sg-ai-title">Get the answers now</h2>
          <p>or ask AI do it for you</p>
        </div>
      </div>
      <div className="sg-ai-log" ref={listRef} role="log" aria-live="polite" aria-relevant="additions">
        {turns.map((t, i) => (
          <p key={i} className={"sg-ai-bubble" + (t.role === "user" ? " is-user" : " is-helper")}>
            {t.content}
          </p>
        ))}
        {waiting && (
          <p className="sg-ai-wait" role="status">
            Helper is reading the template. Please wait.
          </p>
        )}
        {applying && (
          <p className="sg-ai-wait" role="status">
            Applying the change on the page.
          </p>
        )}
      </div>
      {limitHit && limitMessage && (
        <LimitPrompt businessId={businessId} limit={limitHit} message={limitMessage} />
      )}
      <form className="sg-ai-form" onSubmit={onSubmit}>
        <label className="sg-sr" htmlFor="sg-ai-input">
          Message for the Helper
        </label>
        <textarea
          id="sg-ai-input"
          ref={inputRef}
          rows={2}
          value={draft}
          maxLength={30000}
          placeholder="Ask about this template, or say yes to a change"
          disabled={waiting || applying}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              void send(draft);
            }
          }}
        />
        <button type="button" className="sg-ai-attach" disabled={waiting || applying || attaching} onClick={() => attachRef.current?.click()}>
          Attach file
        </button>
        <input ref={attachRef} type="file" hidden accept=".docx,.pdf,.txt,.rtf,.odt,.html,.htm,.doc" onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (!file) return;
          if (file.size > MAX_UPLOAD_BYTES) {
            push("assistant", IMPORT_SIZE_MESSAGE);
            focusInput();
            return;
          }
          setAttaching(true);
          push("assistant", "Uploading the file. Please wait.");
          void attachTemplateFile(businessId, file, (msg) => {
            setTurns((prev) => {
              const next = prev.slice();
              if (next.length) next[next.length - 1] = { role: "assistant", content: msg };
              return next;
            });
          }).then((got) => {
            setAttach(got);
            push("assistant", "I've got " + file.name + ". Tell me what you want me to do with it.");
            focusInput();
          }).catch((err: Error) => {
            push("assistant", err.message || "That file could not be attached.");
            focusInput();
          }).finally(() => setAttaching(false));
        }} />
        {attaching && (
          <p className="sg-ai-wait" role="status">
            Uploading the file. Please wait.
          </p>
        )}
        {attach && <p className="sg-ai-attach-name">{attach.name}</p>}
        <button type="submit" className="sg-ai-send" disabled={waiting || applying || attaching || !draft.trim()}>
          Send
        </button>
      </form>
    </aside>
  );
}
