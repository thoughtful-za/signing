import { FormEvent, useEffect, useRef, useState } from "react";
import { api, ApiError } from "../api";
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
  proposal?: { part?: string; find?: string; replace?: string; summary?: string } | null;
  docStamp?: string;
};

type Props = {
  businessId: string;
  fields: FieldInfo[];
  getDocument: () => DocValue;
  onFocus: (focus: HelperFocus) => void;
  onApply: (proposal: HelperProposal, stamp: string) => Promise<{ ok: boolean; reason?: string }>;
};

const WELCOME =
  "I am the Helper. I can read this template with you. Ask me to find a clause, or to suggest a change. I will only change the page after you say yes. Nothing is saved until you press Save template.";

export default function TemplateAiPanel({ businessId, fields, getDocument, onFocus, onApply }: Props) {
  const [turns, setTurns] = useState<HelperTurn[]>([{ role: "assistant", content: WELCOME }]);
  const [draft, setDraft] = useState("");
  const [waiting, setWaiting] = useState(false);
  const [applying, setApplying] = useState(false);
  const [pending, setPending] = useState<{ proposal: HelperProposal; stamp: string } | null>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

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
    push("assistant", "Applying the change slowly so you can see where it happens.");
    const result = await onApply(pending.proposal, pending.stamp);
    setApplying(false);
    setPending(null);
    if (result.ok) {
      push("assistant", "The change is on the page. It is not saved yet. Press Undo if you want it back, or Save template when you are happy.");
    } else {
      push("assistant", result.reason || "I did not apply that change, because the document is no longer the same as when I suggested it. Ask me again if you still want the edit.");
    }
    focusInput();
  };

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

    setWaiting(true);
    try {
      const doc = getDocument();
      const history = turns.slice(-8).map((t) => ({ role: t.role, content: t.content }));
      const res = await api<HelperResponse>(`/v1/businesses/${businessId}/templates/helper`, {
        method: "POST",
        body: JSON.stringify({
          message: text,
          history,
          headerHtml: doc.headerHtml,
          bodyHtml: doc.bodyHtml,
          footerHtml: doc.footerHtml,
          fields: fields.map((f) => ({ id: f.id, label: f.label, type: f.type, party: f.party })),
        }),
      });
      setWaiting(false);
      if (res.status === "daily_limit" || res.status === "not_configured" || res.status === "error") {
        push("assistant", res.message || "The Helper cannot answer right now. You can still edit the template yourself.");
        focusInput();
        return;
      }
      const reply = (res.reply || "I am here. What would you like to do with this template?").replace(/\u2014/g, "-");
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
        };
        setPending({ proposal, stamp: docStamp(doc.headerHtml, doc.bodyHtml, doc.footerHtml) });
        if (!/yes/i.test(reply)) {
          push("assistant", "Reply yes if you want me to apply this change. Reply no to leave the template as it is.");
        }
      } else {
        setPending(null);
      }
    } catch (err) {
      setWaiting(false);
      const msg = err instanceof ApiError ? err.message : "The Helper cannot answer right now. You can still edit the template yourself.";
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
        {pending && !waiting && !applying && (
          <div className="sg-ai-proposal">
            <p>{pending.proposal.summary}</p>
            <button type="button" className="sg-ai-yes" onClick={() => void applyPending()}>
              Yes
            </button>
          </div>
        )}
      </div>
      <form className="sg-ai-form" onSubmit={onSubmit}>
        <label className="sg-sr" htmlFor="sg-ai-input">
          Message for the Helper
        </label>
        <textarea
          id="sg-ai-input"
          ref={inputRef}
          rows={2}
          value={draft}
          maxLength={1000}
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
        <button type="submit" className="sg-ai-send" disabled={waiting || applying || !draft.trim()}>
          Send
        </button>
      </form>
    </aside>
  );
}
