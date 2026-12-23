import { Fragment, useEffect, useMemo, useState } from "react";
import {
  cancelInvoice,
  listInvoiceItems,
  listUnpaidFirms,
  listUnpaidInvoices,
  sendInvoiceByEmail,
  setInvoiceHidden,
  type InvoiceLine,
  type UnpaidFirm,
  type UnpaidInvoice,
} from "../api/invoices";

function money(value: number): string {
  const n = Math.round(value * 100) / 100;
  if (Number.isInteger(n)) {
    return String(n);
  }
  return String(n).replace(".", ",");
}

function shortDate(value: string): string {
  if (!value) return "—";
  const iso = value.slice(0, 10);
  const [y, m, d] = iso.split("-");
  if (!y || !m || !d) return value;
  return `${d}.${m}.${y.slice(2)}`;
}

const LEGAL_PREFIXES = [
  /^индивидуальный\s+предприниматель\s+/i,
  /^общество\s+с\s+ограниченной\s+ответственностью\s+/i,
  /^публичное\s+акционерное\s+общество\s+/i,
  /^открытое\s+акционерное\s+общество\s+/i,
  /^закрытое\s+акционерное\s+общество\s+/i,
  /^акционерное\s+общество\s+/i,
  /^(ип|ооо|оао|пао|зао|нао|ао)\s+/i,
];

function shortBuyerName(name: string): string {
  let s = name.replace(/\u00a0/g, " ").replace(/\s+/g, " ").trim();
  if (!s) return "—";
  for (let i = 0; i < 3; i++) {
    let cut = false;
    for (const re of LEGAL_PREFIXES) {
      const next = s.replace(re, "");
      if (next !== s) {
        s = next.trim().replace(/^[,.\-–—]\s*/, "");
        cut = true;
        break;
      }
    }
    if (!cut) break;
  }
  return s.replace(/^["«]+|["»]+$/g, "").trim() || name;
}

function qty(value: number): string {
  const n = Math.round(value * 1000) / 1000;
  if (Number.isInteger(n)) {
    return String(n);
  }
  return String(n).replace(".", ",");
}

export default function UnpaidInvoicesTable() {
  const [firms, setFirms] = useState<UnpaidFirm[]>([]);
  const [supplierId, setSupplierId] = useState<number | null>(null);
  const [buyerQuery, setBuyerQuery] = useState("");
  const [invoices, setInvoices] = useState<UnpaidInvoice[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [expandedId, setExpandedId] = useState<number | null>(null);
  const [itemsById, setItemsById] = useState<Record<number, InvoiceLine[]>>({});
  const [itemsLoading, setItemsLoading] = useState<number | null>(null);
  const [cancellingId, setCancellingId] = useState<number | null>(null);
  const [pendingCancel, setPendingCancel] = useState<UnpaidInvoice | null>(null);
  const [sendingInvoiceId, setSendingInvoiceId] = useState<number | null>(null);
  const [sendNotice, setSendNotice] = useState("");
  const [showHidden, setShowHidden] = useState(false);
  const [hidingId, setHidingId] = useState<number | null>(null);

  useEffect(() => {
    void listUnpaidFirms()
      .then((items) => {
        setFirms(items);
        if (items.length === 1) {
          setSupplierId(items[0].id);
        }
      })
      .catch((err: Error) => setError(err.message));
  }, []);

  useEffect(() => {
    if (!supplierId) {
      setInvoices([]);
      setExpandedId(null);
      return;
    }
    setLoading(true);
    setError("");
    setExpandedId(null);
    void listUnpaidInvoices(supplierId, showHidden)
      .then(setInvoices)
      .catch((err: Error) => setError(err.message))
      .finally(() => setLoading(false));
  }, [supplierId, showHidden]);

  async function toggleHidden(invoice: UnpaidInvoice) {
    setHidingId(invoice.id);
    setError("");
    try {
      await setInvoiceHidden(invoice.id, invoice.status !== "hide");
      setInvoices((current) => current.filter((item) => item.id !== invoice.id));
      if (expandedId === invoice.id) setExpandedId(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось изменить видимость счёта");
    } finally {
      setHidingId(null);
    }
  }

  const visibleInvoices = useMemo(() => {
    const query = buyerQuery.trim().toLocaleLowerCase().replace(/ё/g, "е");
    if (!query) return invoices;
    return invoices.filter((invoice) =>
      invoice.buyerName.toLocaleLowerCase().replace(/ё/g, "е").includes(query),
    );
  }, [invoices, buyerQuery]);

  const totals = useMemo(() => {
    let remaining = 0;
    let total = 0;
    let paid = 0;
    for (const inv of visibleInvoices) {
      remaining += inv.remainingAmount;
      total += inv.total;
      paid += inv.paidAmount;
    }
    return {
      remaining: Math.round(remaining * 100) / 100,
      total: Math.round(total * 100) / 100,
      paid: Math.round(paid * 100) / 100,
    };
  }, [visibleInvoices]);

  async function toggleInvoice(id: number) {
    if (expandedId === id) {
      setExpandedId(null);
      return;
    }
    setExpandedId(id);
    if (itemsById[id]) {
      return;
    }
    setItemsLoading(id);
    try {
      const items = await listInvoiceItems(id);
      setItemsById((prev) => ({ ...prev, [id]: items }));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка загрузки позиций");
      setExpandedId(null);
    } finally {
      setItemsLoading(null);
    }
  }

  async function confirmCancelInvoiceRow(invoice: UnpaidInvoice) {
    setCancellingId(invoice.id);
    setError("");
    try {
      await cancelInvoice(invoice.id);
      setPendingCancel(null);
      const remainingInvoices = invoices.filter((item) => item.id !== invoice.id);
      setInvoices(remainingInvoices);
      if (expandedId === invoice.id) setExpandedId(null);

      const nextFirms = firms
        .map((firm) =>
          firm.id === supplierId
            ? { ...firm, unpaidInvoiceCount: remainingInvoices.length }
            : firm,
        )
        .filter((firm) => firm.unpaidInvoiceCount > 0);
      setFirms(nextFirms);
      if (!nextFirms.some((firm) => firm.id === supplierId)) {
        setSupplierId(nextFirms[0]?.id ?? null);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось отменить счёт");
      setPendingCancel(null);
    } finally {
      setCancellingId(null);
    }
  }

  async function sendInvoiceEmail(invoice: UnpaidInvoice) {
    setSendingInvoiceId(invoice.id);
    setError("");
    setSendNotice("");
    try {
      const result = await sendInvoiceByEmail(invoice.id);
      setSendNotice(
        result.sentCopyWarning
          ? `Счёт № ${invoice.number} отправлен на ${result.sent} адресов, но копия не сохранилась в «Отправленных»`
          : `Счёт № ${invoice.number} отправлен на ${result.sent} адресов и сохранён в «Отправленных»`,
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось отправить счёт на почту");
    } finally {
      setSendingInvoiceId(null);
    }
  }

  return (
    <div className="unpaid-form">
      <label className="invoice-field">
        <span>Фирма</span>
        <select
          value={supplierId ?? ""}
          onChange={(e) => {
            const v = e.target.value;
            setSupplierId(v ? Number(v) : null);
            setBuyerQuery("");
            setSendNotice("");
          }}
        >
          <option value="">Выберите фирму</option>
          {firms.map((f) => (
            <option key={f.id} value={f.id}>
              {f.name} · {f.unpaidInvoiceCount}
            </option>
          ))}
        </select>
      </label>

      {firms.length === 0 && !error && (
        <p className="invoice-hint">Нет фирм с неоплаченными счетами</p>
      )}

      {loading && <p className="invoice-hint">Загрузка…</p>}
      {supplierId && <label className="invoice-field"><span><input type="checkbox" checked={showHidden} onChange={(event) => setShowHidden(event.target.checked)} /> Показывать скрытые счета</span></label>}
      {sendNotice && <p className="invoice-email-success">{sendNotice}</p>}

      {supplierId && !loading && invoices.length === 0 && !error && (
        <p className="invoice-hint">Нет открытых счетов</p>
      )}

      {supplierId && !loading && invoices.length > 0 && (
        <div className="unpaid-table-wrap">
          <table className="unpaid-table">
            <thead>
              <tr>
                <th>№</th>
                <th className="date">Дата</th>
                <th className="buyer">
                  <label className="unpaid-buyer-filter">
                    <span>Получатель</span>
                    <input
                      type="search"
                      value={buyerQuery}
                      placeholder="Поиск фирмы"
                      aria-label="Фильтр по получателю"
                      onClick={(event) => event.stopPropagation()}
                      onChange={(event) => setBuyerQuery(event.target.value)}
                    />
                  </label>
                </th>
                <th className="num">Сумма</th>
                <th className="num">Опл.</th>
                <th className="num">К оплате</th>
              </tr>
            </thead>
            <tbody>
              {visibleInvoices.map((inv) => {
                const open = expandedId === inv.id;
                const lines = itemsById[inv.id];
                return (
                  <Fragment key={inv.id}>
                    <tr
                      className={open ? "unpaid-row open" : "unpaid-row"}
                      onClick={() => void toggleInvoice(inv.id)}
                    >
                      <td>{inv.number}</td>
                      <td className="date">
                        {shortDate(String(inv.invoiceDate))}
                      </td>
                      <td className="buyer" title={inv.buyerName}>
                        {shortBuyerName(inv.buyerName)}
                      </td>
                      <td className="num">{money(inv.total)}</td>
                      <td className="num">{money(inv.paidAmount)}</td>
                      <td className="num">{money(inv.remainingAmount)}</td>
                    </tr>
                    {open && (
                      <tr className="unpaid-items-row">
                        <td colSpan={6}>
                          {itemsLoading === inv.id && (
                            <p className="invoice-hint">Загрузка позиций…</p>
                          )}
                          {lines && lines.length === 0 && (
                            <p className="invoice-hint">Нет позиций</p>
                          )}
                          {lines && lines.length > 0 && (
                            <ul className="unpaid-items">
                              {lines.map((line, idx) => (
                                <li key={`${inv.id}-${line.position}-${idx}`}>
                                  <span className="unpaid-item-title">
                                    {line.title}
                                  </span>
                                  <span className="unpaid-item-sum">
                                    {qty(line.quantity)} {line.unit} ×{" "}
                                    {money(line.price)} = {money(line.amount)}
                                  </span>
                                </li>
                              ))}
                            </ul>
                          )}
                          <div className="invoice-row-actions">
                            <button type="button" className="secondary-button invoice-send-button" disabled={hidingId !== null} onClick={(event) => { event.stopPropagation(); void toggleHidden(inv); }}>
                              {hidingId === inv.id ? "…" : inv.status === "hide" ? "Показать" : "Скрыть"}
                            </button>
                            <button
                              type="button"
                              className="secondary-button invoice-send-button"
                              title="Отправить PDF счёта на адреса фирмы"
                              disabled={sendingInvoiceId !== null}
                              onClick={(event) => {
                                event.stopPropagation();
                                void sendInvoiceEmail(inv);
                              }}
                            >
                              {sendingInvoiceId === inv.id ? "Отправляем…" : "Отправить"}
                            </button>
                            <button
                              type="button"
                              className="invoice-cancel-button"
                              title="Отменить счёт"
                              aria-label={`Отменить счёт №${inv.number}`}
                              disabled={cancellingId !== null}
                              onClick={() => {
                                setError("");
                                setPendingCancel(inv);
                              }}
                            >
                              {cancellingId === inv.id ? "…" : "×"}
                            </button>
                          </div>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                );
              })}
              {visibleInvoices.length === 0 && (
                <tr>
                  <td colSpan={6} className="unpaid-filter-empty">
                    Нет совпадений по получателю
                  </td>
                </tr>
              )}
            </tbody>
            <tfoot>
              <tr>
                <td colSpan={6}>
                  <div className="unpaid-totals">
                    <div>Итого · {visibleInvoices.length} сч.</div>
                    <div>
                      <span>Сумма</span>
                      <strong>{money(totals.total)}</strong>
                    </div>
                    <div>
                      <span>Опл.</span>
                      <strong>{money(totals.paid)}</strong>
                    </div>
                    <div>
                      <span>К оплате</span>
                      <strong>{money(totals.remaining)}</strong>
                    </div>
                  </div>
                </td>
              </tr>
            </tfoot>
          </table>
        </div>
      )}

      {error && <p className="error">{error}</p>}

      {pendingCancel && (
        <div
          className="invoice-confirm-backdrop"
          role="presentation"
          onClick={() => {
            if (cancellingId === null) setPendingCancel(null);
          }}
        >
          <section
            className="invoice-confirm-dialog"
            role="dialog"
            aria-modal="true"
            aria-labelledby="invoice-confirm-title"
            aria-describedby="invoice-confirm-description"
            onClick={(event) => event.stopPropagation()}
          >
            <h2 id="invoice-confirm-title">Отменить счёт?</h2>
            <p id="invoice-confirm-description">
              Счёт №{pendingCancel.number} от{" "}
              {shortDate(String(pendingCancel.invoiceDate))} будет помечен как
              отменённый.
            </p>
            <div className="invoice-confirm-actions">
              <button
                type="button"
                className="invoice-confirm-back"
                disabled={cancellingId !== null}
                onClick={() => setPendingCancel(null)}
              >
                Назад
              </button>
              <button
                type="button"
                className="invoice-confirm-submit"
                disabled={cancellingId !== null}
                onClick={() => void confirmCancelInvoiceRow(pendingCancel)}
              >
                {cancellingId === pendingCancel.id ? "Отменяем…" : "Отменить счёт"}
              </button>
            </div>
          </section>
        </div>
      )}
    </div>
  );
}
