import { FormEvent, useState } from "react";
import { api } from "../api";
import Hint, { useHintState } from "./Hint";

export type LimitKind =
  | "pages"
  | "pictures"
  | "templates"
  | "members"
  | "businesses"
  | "api_keys"
  | "package_templates"
  | "ai"
  | "";

export function limitKindFromError(message: string, code?: string): LimitKind {
  if (code === "page_limit" || /a4 pages|too many pages/i.test(message)) return "pages";
  if (code === "picture_limit" || /at most \d+ pictures|pictures were left out/i.test(message)) return "pictures";
  if (code === "template_limit" || /active templates/i.test(message)) return "templates";
  if (code === "member_limit" || /members, including pending/i.test(message)) return "members";
  if (code === "business_limit" || /belong to \d+ businesses/i.test(message)) return "businesses";
  if (code === "api_key_limit" || /active API keys/i.test(message)) return "api_keys";
  if (code === "package_template_limit" || /at most \d+ agreements/i.test(message)) return "package_templates";
  if (code === "ai_limit" || /AI requests for today/i.test(message)) return "ai";
  return "";
}

export function LimitPrompt({
  businessId,
  limit,
  message,
}: {
  businessId?: string;
  limit: Exclude<LimitKind, "">;
  message: string;
}) {
  const [answer, setAnswer] = useState("");
  const [thanks, setThanks] = useHintState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function send(e: FormEvent) {
    e.preventDefault();
    if (busy || !answer.trim()) return;
    setBusy(true);
    setError("");
    try {
      const path = businessId
        ? `/api/v1/businesses/${businessId}/limit-feedback`
        : "/api/v1/limit-feedback";
      const res = await api<{ message?: string }>(path, {
        method: "POST",
        body: JSON.stringify({ limit, answer: answer.trim() }),
      });
      setThanks(res.message || "Thank you. We have saved your answer.");
    } catch (err) {
      setError((err as Error).message || "Could not save that answer.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="sa-notice sa-notice-error" role="alert" style={{ flexDirection: "column", alignItems: "stretch", gap: 8 }}>
      <strong>{message ? message.charAt(0).toUpperCase() + message.slice(1) : ""}</strong>
      <p style={{ margin: 0, lineHeight: 1.5 }}>
        Please slow down a little. We are thinking about a power-up package, but we do not have one yet.
        What limit would you want, and what monthly cost would be reasonable for you?
      </p>
      {thanks ? (
        <Hint as="p" style={{ margin: "8px 0 0" }}>
          {thanks}
        </Hint>
      ) : (
        <form onSubmit={send} style={{ marginTop: 8 }}>
          <label className="sa-label" htmlFor={"limit-answer-" + limit}>
            Your answer
          </label>
          <textarea style={{ width: "100%", boxSizing: "border-box" }}
            id={"limit-answer-" + limit}
            className="sa-input"
            rows={3}
            value={answer}
            onChange={(e) => setAnswer(e.target.value)}
            maxLength={400}
          />
          {error && <p role="alert">{error}</p>}
          <button className="sa-btn sa-btn-secondary sa-btn-sm" type="submit" disabled={busy || !answer.trim()}>
            {busy ? "Sending…" : "Send answer"}
          </button>
        </form>
      )}
    </div>
  );
}
