import { FormEvent, useState } from "react";
import { api } from "../api";

export function limitKindFromError(message: string, code?: string): "pages" | "pictures" | "" {
  if (code === "page_limit" || /a4 pages|too many pages/i.test(message)) return "pages";
  if (code === "picture_limit" || /at most \d+ pictures|pictures were left out/i.test(message)) return "pictures";
  return "";
}

export function LimitPrompt({
  businessId,
  limit,
  message,
}: {
  businessId: string;
  limit: "pages" | "pictures";
  message: string;
}) {
  const [answer, setAnswer] = useState("");
  const [thanks, setThanks] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function send(e: FormEvent) {
    e.preventDefault();
    if (busy || !answer.trim()) return;
    setBusy(true);
    setError("");
    try {
      const res = await api<{ message?: string }>(`/api/v1/businesses/${businessId}/limit-feedback`, {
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
        <p role="status" style={{ margin: "8px 0 0" }}>
          {thanks}
        </p>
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
