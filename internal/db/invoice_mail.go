package db

import "database/sql"

const invoiceMailMailbox = "INBOX"

type InvoiceMailCursor struct {
	LastUID    uint32
	PendingUID sql.NullInt64
}

func (d *Database) GetInvoiceMailCursor(mailbox string) (InvoiceMailCursor, error) {
	if mailbox == "" {
		mailbox = invoiceMailMailbox
	}
	var cursor InvoiceMailCursor
	err := d.DB.QueryRow(`
		SELECT last_uid, pending_uid FROM invoice_mail_cursor WHERE mailbox = ?
	`, mailbox).Scan(&cursor.LastUID, &cursor.PendingUID)
	if err == sql.ErrNoRows {
		return InvoiceMailCursor{}, nil
	}
	return cursor, err
}

func (d *Database) GetInvoiceMailUID(mailbox string) (uint32, error) {
	if mailbox == "" {
		mailbox = invoiceMailMailbox
	}
	var uid uint32
	err := d.DB.QueryRow(`
		SELECT last_uid FROM invoice_mail_cursor WHERE mailbox = ?
	`, mailbox).Scan(&uid)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return uid, err
}

func (d *Database) SetInvoiceMailUID(mailbox string, uid uint32) error {
	if mailbox == "" {
		mailbox = invoiceMailMailbox
	}
	_, err := d.DB.Exec(`
		INSERT INTO invoice_mail_cursor (mailbox, last_uid, pending_uid)
		VALUES (?, ?, NULL)
		ON DUPLICATE KEY UPDATE last_uid = GREATEST(last_uid, VALUES(last_uid)), pending_uid = NULL
	`, mailbox, uid)
	return err
}

func (d *Database) SetPendingInvoiceMailUID(mailbox string, uid uint32) error {
	if mailbox == "" {
		mailbox = invoiceMailMailbox
	}
	_, err := d.DB.Exec(`
		INSERT INTO invoice_mail_cursor (mailbox, last_uid, pending_uid)
		VALUES (?, 0, ?)
		ON DUPLICATE KEY UPDATE pending_uid = VALUES(pending_uid)
	`, mailbox, uid)
	return err
}

func (d *Database) CommitInvoiceMailUID(mailbox string, uid uint32) error {
	return d.SetInvoiceMailUID(mailbox, uid)
}
