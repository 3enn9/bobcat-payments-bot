---
name: register-incoming-payment
description: Register a user-provided bank payment order in bobcat.incoming_payments after the user asks to add it. Use for manual entry of incoming Russian bank payments.
---

# Register an incoming payment

Use this skill when the user supplies a bank payment document and explicitly asks to add it to incoming payments.

## Extract fields

Read the document and map its details to `bobcat.incoming_payments`:

- `executed_at`: payment date.
- `amount` and `currency`: payment amount and currency; default to `RUB` when the document is in rubles.
- `account`: beneficiary's receiving account.
- `recipient_name`: beneficiary name.
- `payer_name` and `payer_inn`: payer name and INN.
- `purpose`: full payment purpose, including VAT wording.
- `raw_doc_number`: payment order number.
- `source`: receiving bank source supported by the schema (`modulbank`, `tochka`, `tbank`, or `ozon`).
- `external_id`: use the payment order number, paired with `source` for the table's unique key.
- `match_status`: `open` for a new incoming payment.

If a required value is absent or ambiguous, ask only for that value before writing. Do not infer the payer from the beneficiary or confuse sender and recipient accounts.

## Write and verify

1. Confirm the current request explicitly asks to add/register the payment. Earlier authorization does not cover a later payment.
2. Target only database `bobcat`, table `incoming_payments`. Never read or modify the Vnutri database or its tables. If the only available route would operate on Vnutri data, stop and ask for a Bobcat-only route.
3. Check for an existing row with the same `source` and `external_id`. If it exists, report it and do not insert a duplicate.
4. Insert one row with `match_status='open'`, using a parameterized query where available. If SQL CLI input may not preserve Cyrillic, submit UTF-8 safely (for example, encoded UTF-8 hex values converted with `CONVERT(... USING utf8mb4)`). Never accept `?` replacement characters as successful text.
5. Verify the inserted row by its unique key. Confirm the date, amount, account, names, payer INN, purpose, and document number. Keep credentials out of command output and logs.
6. Report the resulting row ID and the key payment details. Do not assign the payment to invoices or change unrelated records.
