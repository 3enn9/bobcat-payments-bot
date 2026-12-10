import { useState } from "react";
import type { BunkerHaulMessage } from "../api/bunkerHauls";

type Props = {
  message: BunkerHaulMessage;
  surname: string;
  date: string;
  onSaved: (text: string | null) => void;
};

export default function HaulActions({ message, surname, date, onSaved }: Props) {
  const [mode, setMode] = useState<"edit" | "delete" | null>(null);
  const [draft, setDraft] = useState(message.text);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function save() {
    if (!mode || busy) return;
    setBusy(true);
    setError("");
    const text = mode === "edit" ? draft.trim() : null;
    try {
      const params = new URLSearchParams({ surname: surname.trim(), date });
      const response = await fetch(`/api/miniapp/bunker-hauls/${message.id}?${params}`, {
        method: text === null ? "DELETE" : "PUT",
        headers: { "Content-Type": "application/json" },
        body: text === null ? undefined : JSON.stringify({ text }),
      });
      const data = await response.json();
      if (!response.ok || !data.success) throw new Error(data.error || "Не удалось изменить рейс");
      onSaved(text);
      setMode(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось изменить рейс");
    } finally {
      setBusy(false);
    }
  }

  return <>
    <button type="button" className="fuels-filter-btn haul-icon" aria-label="Удалить рейс" disabled={busy}
      onClick={() => { setError(""); setMode("delete"); }}>×</button>
    <button type="button" className="fuels-filter-btn haul-icon" aria-label="Редактировать текст рейса" disabled={busy}
      onClick={() => { setDraft(message.text); setError(""); setMode("edit"); }}>✎</button>
    {mode && <div className="haul-action-panel">
      {mode === "edit"
        ? <textarea aria-label="Текст рейса" autoFocus rows={3} value={draft} disabled={busy} onChange={e => setDraft(e.target.value)} />
        : <span>Удалить этот рейс из отчёта?</span>}
      {error && <div className="error" role="alert">{error}</div>}
      <button type="button" className="fuels-filter-btn" disabled={busy || (mode === "edit" && !draft.trim())}
        onClick={() => void save()}>{mode === "edit" ? "Сохранить текст" : "Удалить рейс"}</button>
      <button type="button" className="fuels-filter-btn" disabled={busy} onClick={() => setMode(null)}>Отмена</button>
    </div>}
  </>;
}
