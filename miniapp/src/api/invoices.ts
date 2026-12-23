export type InvoiceParty = {
  id?: number | null;
  name: string;
  inn: string;
  kpp: string;
  addressText: string;
  email: string;
};

export type InvoiceBank = {
  id?: number | null;
  supplierId?: number | null;
  name: string;
  bik: string;
  account: string;
  corrAccount: string;
};

export type InvoiceSupplier = InvoiceParty & {
  lastInvoiceNumber?: number;
};

export type InvoiceItem = {
  position: number;
  title: string;
  quantity: number;
  unit: string;
  price: number;
  amount: number;
};

type ListResponse<T> = {
  success: boolean;
  items?: T[];
  error?: string;
};

type CreateInvoiceResponse = {
  success: boolean;
  id?: number;
  number?: number;
  replaced?: boolean;
  code?: string;
  error?: string;
};

export class InvoiceApiError extends Error {
  code?: string;

  constructor(message: string, code?: string) {
    super(message);
    this.name = "InvoiceApiError";
    this.code = code;
  }
}

export type CreateInvoicePayload = {
  number: number;
  invoiceDate: string;
  basis: string;
  supplier: InvoiceParty;
  buyer: InvoiceParty;
  bank: InvoiceBank;
  items: InvoiceItem[];
  sendToEmail: boolean;
  replaceExisting?: boolean;
};

async function search<T>(
  path: string,
  q: string,
  extra?: Record<string, string>,
): Promise<T[]> {
  const params = new URLSearchParams();
  if (q) {
    params.set("q", q);
  }
  if (extra) {
    for (const [key, value] of Object.entries(extra)) {
      if (value) {
        params.set(key, value);
      }
    }
  }
  const response = await fetch(`${path}?${params.toString()}`);
  const data = (await response.json()) as ListResponse<T>;
  if (!response.ok || !data.success) {
    throw new Error(data.error || "Ошибка поиска");
  }
  return data.items ?? [];
}

export function searchSuppliers(q: string) {
  return search<InvoiceSupplier>("/api/miniapp/invoices/suppliers", q);
}

export function searchBuyers(q: string) {
  return search<InvoiceParty>("/api/miniapp/invoices/buyers", q);
}

export function searchBanks(q: string, supplierId?: number | null) {
  if (!supplierId) {
    return Promise.resolve([] as InvoiceBank[]);
  }
  return search<InvoiceBank>("/api/miniapp/invoices/banks", q, {
    supplierId: String(supplierId),
  });
}

export type UnpaidFirm = {
  id: number;
  name: string;
  inn: string;
  unpaidInvoiceCount: number;
};

export type UnpaidInvoice = {
  id: number;
  number: number;
  invoiceDate: string;
  buyerName: string;
  buyerInn: string;
  total: number;
  paidAmount: number;
  remainingAmount: number;
  status: "open" | "hide";
};

export type UnpaidBuyerFirm = {
  id: number;
  name: string;
  inn: string;
  unpaidInvoiceCount: number;
};

export type InvoiceBuyerEmail = {
  id: number;
  email: string;
};

type UnpaidFirmsResponse = {
  success: boolean;
  items?: UnpaidFirm[];
  error?: string;
};

type UnpaidInvoicesResponse = {
  success: boolean;
  invoices?: UnpaidInvoice[];
  error?: string;
};

type CancelInvoiceResponse = {
  success: boolean;
  error?: string;
};

export async function listUnpaidFirms(): Promise<UnpaidFirm[]> {
  const response = await fetch("/api/miniapp/invoices/unpaid/firms");
  const data = (await response.json()) as UnpaidFirmsResponse;
  if (!response.ok || !data.success) {
    throw new Error(data.error || "Не удалось загрузить фирмы");
  }
  return data.items ?? [];
}

async function invoiceEmailRequest<T>(
  path: string,
  init?: RequestInit,
): Promise<T> {
  const response = await fetch(path, init);
  const data = (await response.json()) as { success: boolean; error?: string } & T;
  if (!response.ok || !data.success) {
    throw new Error(data.error || "Ошибка работы с почтой счёта");
  }
  return data;
}

export async function listUnpaidBuyerFirms(): Promise<UnpaidBuyerFirm[]> {
  const data = await invoiceEmailRequest<{ items?: UnpaidBuyerFirm[] }>(
    "/api/miniapp/invoices/email/firms",
  );
  return data.items ?? [];
}

export async function listBuyerEmails(buyerId: number): Promise<InvoiceBuyerEmail[]> {
  const data = await invoiceEmailRequest<{ items?: InvoiceBuyerEmail[] }>(
    `/api/miniapp/invoices/buyers/${buyerId}/emails`,
  );
  return data.items ?? [];
}

export async function addBuyerEmail(buyerId: number, email: string): Promise<void> {
  await invoiceEmailRequest(`/api/miniapp/invoices/buyers/${buyerId}/emails`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email }),
  });
}

export async function deleteBuyerEmail(
  buyerId: number,
  emailId: number,
): Promise<void> {
  await invoiceEmailRequest(
    `/api/miniapp/invoices/buyers/${buyerId}/emails/${emailId}`,
    { method: "DELETE" },
  );
}

export async function sendInvoiceByEmail(
  invoiceId: number,
): Promise<{ sent: number; sentCopyWarning: boolean }> {
  const data = await invoiceEmailRequest<{
    sent: number;
    sentCopyWarning: boolean;
  }>(
    `/api/miniapp/invoices/${invoiceId}/send`,
    { method: "POST" },
  );
  return { sent: data.sent, sentCopyWarning: data.sentCopyWarning };
}

export async function listUnpaidInvoices(
  supplierId: number,
  showHidden = false,
): Promise<UnpaidInvoice[]> {
  const params = new URLSearchParams({ supplierId: String(supplierId) });
  if (showHidden) params.set("showHidden", "1");
  const response = await fetch(`/api/miniapp/invoices/unpaid?${params}`);
  const data = (await response.json()) as UnpaidInvoicesResponse;
  if (!response.ok || !data.success) {
    throw new Error(data.error || "Не удалось загрузить счета");
  }
  return data.invoices ?? [];
}

export async function setInvoiceHidden(invoiceId: number, hidden: boolean): Promise<void> {
  const response = await fetch(`/api/miniapp/invoices/${invoiceId}/${hidden ? "hide" : "unhide"}`, { method: "POST" });
  const data = (await response.json()) as CancelInvoiceResponse;
  if (!response.ok || !data.success) throw new Error(data.error || "Не удалось изменить видимость счёта");
}

export async function cancelInvoice(invoiceId: number): Promise<void> {
  const response = await fetch(`/api/miniapp/invoices/${invoiceId}/cancel`, {
    method: "POST",
  });
  const data = (await response.json()) as CancelInvoiceResponse;
  if (!response.ok || !data.success) {
    throw new Error(data.error || "Не удалось отменить счёт");
  }
}

export type InvoiceLine = {
  position: number;
  title: string;
  quantity: number;
  unit: string;
  price: number;
  amount: number;
};

type InvoiceLinesResponse = {
  success: boolean;
  items?: InvoiceLine[];
  error?: string;
};

export async function listInvoiceItems(invoiceId: number): Promise<InvoiceLine[]> {
  const response = await fetch(`/api/miniapp/invoices/${invoiceId}/items`);
  const data = (await response.json()) as InvoiceLinesResponse;
  if (!response.ok || !data.success) {
    throw new Error(data.error || "Не удалось загрузить позиции");
  }
  return data.items ?? [];
}

export async function createInvoice(
  payload: CreateInvoicePayload,
  photos: File[] = [],
): Promise<{ id: number; number: number; replaced: boolean }> {
  const formData = new FormData();
  formData.append("payload", JSON.stringify(payload));
  for (const photo of photos) {
    formData.append("photos", photo);
  }

  const response = await fetch("/api/miniapp/invoices", {
    method: "POST",
    body: formData,
  });
  const data = (await response.json()) as CreateInvoiceResponse;
  if (!response.ok || !data.success || !data.id || !data.number) {
    throw new InvoiceApiError(
      data.error || "Не удалось создать счёт",
      data.code,
    );
  }
  return { id: data.id, number: data.number, replaced: data.replaced ?? false };
}
