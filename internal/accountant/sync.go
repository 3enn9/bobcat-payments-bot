package accountant

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"PaymentsBot/internal/db"
	"PaymentsBot/internal/invoice"
	"PaymentsBot/internal/mail"
	"PaymentsBot/internal/max"
)

type Notifier interface {
	SendFileToGroup(groupName, fileName string, reader io.Reader) error
	SendMessageWithPhotos(groupName, text string, photos []max.PhotoUpload) error
	SendReconciliationFile(fileName string, reader io.Reader) error
	SendReconciliationPhotos(fileName, text string, photos []max.PhotoUpload) error
	SendMessageInGroupName(nameGroup, message string) error
}

type TelegramInvoiceNotifier interface {
	SendInvoicePages(filename, caption string, pages [][]byte) error
}

type DraftWriter interface {
	SaveDraftPDFsWithKey(subject string, attachments []mail.DraftAttachment, key string) error
}

type Importer struct {
	DB            *db.Database
	IMAP          mail.IMAPConfig
	Max           Notifier
	Telegram      TelegramInvoiceNotifier
	Drafts        DraftWriter
	BackfillSince time.Time // если задано — один тихий прогон с этой даты при старте
}

func (im *Importer) Run(ctx context.Context) {
	if im == nil || im.DB == nil || !im.IMAP.Enabled() {
		return
	}

	log.Println("accountant imap importer started")

	if !im.BackfillSince.IsZero() {
		if err := im.backfillQuiet(im.BackfillSince); err != nil {
			log.Printf("accountant backfill: %v", err)
		}
	}

	im.tick(ctx)
	ticker := time.NewTicker(45 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("accountant imap importer stopped")
			return
		case <-ticker.C:
			im.tick(ctx)
		}
	}
}

func (im *Importer) tick(ctx context.Context) {
	if err := ctx.Err(); err != nil {
		return
	}
	if err := im.poll(ctx); err != nil {
		log.Printf("accountant imap: %v", err)
	}
}

func (im *Importer) poll(ctx context.Context) error {
	mailbox := im.mailbox()

	cursor, err := im.DB.GetInvoiceMailCursor(mailbox)
	if err != nil {
		return fmt.Errorf("cursor: %w", err)
	}
	lastUID := cursor.LastUID

	messages := make([]mail.Message, 0)
	if cursor.PendingUID.Valid {
		pendingUID := uint32(cursor.PendingUID.Int64)
		pendingMessages, err := mail.FetchPDFByUID(im.IMAP, pendingUID)
		if err != nil {
			return fmt.Errorf("fetch pending draft UID %d: %w", pendingUID, err)
		}
		if len(pendingMessages) == 0 {
			return fmt.Errorf("pending draft UID %d was not found in IMAP", pendingUID)
		}
		messages = append(messages, pendingMessages...)
	}
	maxUID := lastUID
	if !cursor.PendingUID.Valid {
		messages, maxUID, err = mail.FetchNewPDF(im.IMAP, lastUID)
		if err != nil {
			return err
		}
	}

	for _, msg := range messages {
		retryPending := cursor.PendingUID.Valid && cursor.PendingUID.Int64 == int64(msg.UID)
		if cursor.PendingUID.Valid && !retryPending {
			return fmt.Errorf("pending draft UID %d was not returned before UID %d", cursor.PendingUID.Int64, msg.UID)
		}
		if im.Drafts != nil && !retryPending {
			if err := im.DB.SetPendingInvoiceMailUID(mailbox, msg.UID); err != nil {
				return fmt.Errorf("save pending draft UID %d: %w", msg.UID, err)
			}
			cursor.PendingUID.Valid = true
			cursor.PendingUID.Int64 = int64(msg.UID)
		}

		draftAttachments := make([]mail.DraftAttachment, 0, len(msg.Attachments))
		draftSubject := ""
		for _, att := range msg.Attachments {
			err := im.importAttachment(att, true, false)
			if err != nil {
				log.Printf("accountant uid=%d file=%s: %v", msg.UID, att.Filename, err)
			}
			canDraft := err == nil || errors.Is(err, errInvoiceUpdated) || (retryPending && errors.Is(err, db.ErrInvoiceExists))
			if im.Drafts == nil || !canDraft {
				continue
			}

			name := strings.TrimSpace(att.Filename)
			var stampedPDF []byte
			switch {
			case invoice.IsInvoiceFilename(name):
				data, parseErr := invoice.ParsePDF(att.Bytes)
				if parseErr != nil {
					continue
				}
				stampedPDF, err = invoice.StampSupplierPDF(att.Bytes, data)
				draftSubject = name
			case invoice.IsSupplierUPD(att.Bytes):
				stampedPDF, err = invoice.StampSupplierUPD(att.Bytes)
				if draftSubject == "" {
					draftSubject = name
				}
			default:
				continue
			}
			if err != nil {
				log.Printf("accountant draft stamp file=%s: %v", name, err)
				continue
			}
			draftAttachments = append(draftAttachments, mail.DraftAttachment{FileName: name, PDF: stampedPDF})
		}
		if len(draftAttachments) > 0 {
			key := fmt.Sprintf("%s:%d", mailbox, msg.UID)
			if err := im.saveDraftUntilSuccess(ctx, key, draftSubject, draftAttachments, 45*time.Second); err != nil {
				return err
			}
		}
		if im.Drafts != nil {
			if err := im.DB.CommitInvoiceMailUID(mailbox, msg.UID); err != nil {
				return fmt.Errorf("commit cursor %d: %w", msg.UID, err)
			}
			if msg.UID > lastUID {
				lastUID = msg.UID
			}
			cursor.LastUID = lastUID
			cursor.PendingUID.Valid = false
		}
	}

	if maxUID > lastUID {
		if err := im.DB.SetInvoiceMailUID(mailbox, maxUID); err != nil {
			return fmt.Errorf("save cursor %d: %w", maxUID, err)
		}
	}
	return nil
}

// Keep the prepared PDFs across retries. The pending UID survives a restart.
func (im *Importer) saveDraftUntilSuccess(ctx context.Context, key, subject string, attachments []mail.DraftAttachment, delay time.Duration) error {
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := im.Drafts.SaveDraftPDFsWithKey(subject, attachments, key)
		if err == nil {
			log.Printf("accountant draft saved key=%s attempt=%d", key, attempt)
			return nil
		}
		log.Printf("accountant draft save key=%s attempt=%d retry in %s: %v", key, attempt, delay, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

// backfillQuiet тянет счета с почты с даты since без уведомлений в группу.
// После прогона ставит курсор на конец ящика, чтобы обычный poll не повторил всё.
func (im *Importer) backfillQuiet(since time.Time) error {
	mailbox := im.mailbox()
	cursor, err := im.DB.GetInvoiceMailCursor(mailbox)
	if err != nil {
		return err
	}
	if cursor.PendingUID.Valid {
		return fmt.Errorf("skipping backfill for pending draft UID %d", cursor.PendingUID.Int64)
	}
	log.Printf("accountant backfill quiet since %s ...", since.Format("2006-01-02"))

	messages, maxUID, err := mail.FetchPDFSince(im.IMAP, since)
	if err != nil {
		return err
	}

	var imported, updated, skipped, failed, acts int
	for _, msg := range messages {
		for _, att := range msg.Attachments {
			name := strings.TrimSpace(att.Filename)
			if invoice.IsReconciliationFilename(name) {
				acts++
				continue
			}
			if !invoice.IsInvoiceFilename(name) {
				continue
			}
			// replace=true: последний файл по номеру счёта побеждает (в т.ч. без «изм» в имени)
			err := im.importAttachment(att, false, true)
			switch {
			case err == nil:
				imported++
			case errors.Is(err, errInvoiceUpdated):
				updated++
			case errors.Is(err, db.ErrInvoiceExists):
				skipped++
			default:
				failed++
				log.Printf("accountant backfill uid=%d file=%s: %v", msg.UID, name, err)
			}
		}
	}

	if maxUID > 0 {
		if err := im.DB.SetInvoiceMailUID(mailbox, maxUID); err != nil {
			return fmt.Errorf("save cursor %d: %w", maxUID, err)
		}
	}

	log.Printf(
		"accountant backfill done: messages=%d imported=%d updated=%d skipped=%d failed=%d acts_skipped=%d cursor_uid=%d",
		len(messages), imported, updated, skipped, failed, acts, maxUID,
	)
	log.Println("accountant backfill: уберите IMAP_BACKFILL_SINCE из .env после успешного прогона")
	return nil
}

func (im *Importer) mailbox() string {
	if im.IMAP.Mailbox == "" {
		return "INBOX"
	}
	return im.IMAP.Mailbox
}

var errInvoiceUpdated = errors.New("invoice_updated")

// importAttachment: notify — слать в MAX; replace — перезаписывать существующий счёт.
func (im *Importer) importAttachment(att mail.Attachment, notify, replace bool) error {
	name := strings.TrimSpace(att.Filename)
	if invoice.IsReconciliationFilename(name) {
		if notify {
			caption := name
			text, err := invoice.ExtractPDFText(att.Bytes)
			if err != nil {
				log.Printf("accountant reconciliation text: %v", err)
				caption += "\nОткрытые счета: сумма не определена"
			} else if innA, innB, ok := invoice.ReconciliationINNs(text); !ok {
				caption += "\nОткрытые счета: не удалось определить ИНН сторон"
			} else if im.DB == nil {
				caption += "\nОткрытые счета: сумму не удалось рассчитать"
			} else if balance, err := im.DB.OpenInvoiceBalanceBetween(innA, innB); err != nil {
				log.Printf("accountant reconciliation open balance %s/%s: %v", innA, innB, err)
				caption += "\nОткрытые счета: сумму не удалось рассчитать"
			} else {
				caption += fmt.Sprintf("\nОстаток открытых счетов за вычетом нераспределённых входящих платежей: %s ₽", formatReconciliationAmount(balance))
			}

			pages, err := invoice.PDFToImages(att.Bytes, 150)
			if err != nil {
				log.Printf("accountant reconciliation pdf->png: %v", err)
				im.notifyText(caption)
				if im.Max != nil {
					if sendErr := im.Max.SendReconciliationFile(name, bytes.NewReader(att.Bytes)); sendErr != nil {
						log.Printf("accountant reconciliation max file fallback: %v", sendErr)
					}
				}
				im.sendTelegramPages(name, caption, att.Bytes)
				return nil
			}

			if im.Max != nil {
				photos := make([]max.PhotoUpload, 0, len(pages))
				for i, page := range pages {
					photos = append(photos, max.PhotoUpload{
						Name:   fmt.Sprintf("reconciliation_%d.png", i+1),
						Reader: bytes.NewReader(page),
					})
				}
				if sendErr := im.Max.SendReconciliationPhotos(name, caption, photos); sendErr != nil {
					log.Printf("accountant reconciliation max photos: %v", sendErr)
				}
			}
			im.sendTelegramPageBytes(name, caption, pages)
		}
		return nil
	}
	if invoice.IsSupplierUPD(att.Bytes) {
		return nil
	}
	if !invoice.IsInvoiceFilename(name) {
		return nil
	}

	data, err := invoice.ParsePDF(att.Bytes)
	if err != nil {
		if notify {
			im.notifyText(fmt.Sprintf("Не удалось разобрать %s: %v", name, err))
		}
		return err
	}

	replace = replace || invoice.IsRevisedFilename(name)
	created, err := im.DB.CreateInvoice(toInput(data, replace))
	if errors.Is(err, db.ErrInvoiceExists) {
		log.Printf("accountant skip existing invoice number=%d date=%s", data.Number, data.Date.Format("2006-01-02"))
		return db.ErrInvoiceExists
	}
	if err != nil {
		return err
	}
	if notify {
		caption := fmt.Sprintf("%s\n%s", name, data.BuyerName)
		pages, err := invoice.PDFToImages(att.Bytes, 150)
		if err != nil {
			log.Printf("accountant pdf->png: %v", err)
			if im.Max != nil {
				if sendErr := im.Max.SendFileToGroup("Invoices", name, bytes.NewReader(att.Bytes)); sendErr != nil {
					log.Printf("accountant max file fallback: %v", sendErr)
				}
				im.notifyText(caption)
			}
			im.sendTelegramPages(name, caption, att.Bytes)
		} else {
			if im.Max != nil {
				photos := make([]max.PhotoUpload, 0, len(pages))
				for i, p := range pages {
					photos = append(photos, max.PhotoUpload{Name: fmt.Sprintf("page_%d.png", i+1), Reader: bytes.NewReader(p)})
				}
				if sendErr := im.Max.SendMessageWithPhotos("Invoices", caption, photos); sendErr != nil {
					log.Printf("accountant max photos: %v", sendErr)
				}
			}
			im.sendTelegramPageBytes(name, caption, pages)
		}
	}
	if created != nil && created.Replaced {
		log.Printf("accountant updated invoice number=%d", data.Number)
		return errInvoiceUpdated
	}
	log.Printf("accountant imported invoice number=%d", data.Number)
	return nil
}

func (im *Importer) sendTelegramPages(filename, caption string, pdf []byte) {
	if im == nil || im.Telegram == nil {
		return
	}
	pages, err := invoice.PDFToImages(pdf, 150)
	if err != nil {
		log.Printf("accountant telegram pdf->png: %v", err)
		return
	}
	im.sendTelegramPageBytes(filename, caption, pages)
}

func (im *Importer) sendTelegramPageBytes(filename, caption string, pages [][]byte) {
	if im == nil || im.Telegram == nil {
		return
	}
	if err := im.Telegram.SendInvoicePages(filename, caption, pages); err != nil {
		log.Printf("accountant telegram photos: %v", err)
	}
}

func (im *Importer) notifyText(text string) {
	if im == nil || im.Max == nil || strings.TrimSpace(text) == "" {
		return
	}
	if err := im.Max.SendMessageInGroupName("Invoices", text); err != nil {
		log.Printf("accountant max text: %v", err)
	}
}

func formatReconciliationAmount(amount float64) string {
	return strings.ReplaceAll(fmt.Sprintf("%.2f", amount), ".", ",")
}

func toInput(data *invoice.PDFData, replace bool) db.CreateInvoiceInput {
	items := make([]db.InvoiceItemInput, 0, len(data.Items))
	for _, item := range data.Items {
		items = append(items, db.InvoiceItemInput{
			Position: item.Position,
			Title:    item.Title,
			Quantity: item.Quantity,
			Unit:     item.Unit,
			Price:    item.Price,
			Amount:   item.Amount,
		})
	}
	return db.CreateInvoiceInput{
		Number:          data.Number,
		ReplaceExisting: replace,
		InvoiceDate:     data.Date,
		Basis:           data.Basis,
		SupplierName:    data.SupplierName,
		SupplierINN:     data.SupplierINN,
		SupplierKPP:     data.SupplierKPP,
		SupplierAddress: data.SupplierAddress,
		BankName:        data.BankName,
		BankBIK:         data.BankBIK,
		BankAccount:     data.BankAccount,
		BankCorrAccount: data.BankCorrAccount,
		BuyerName:       data.BuyerName,
		BuyerINN:        data.BuyerINN,
		BuyerKPP:        data.BuyerKPP,
		BuyerAddress:    data.BuyerAddress,
		Total:           data.Total,
		VatAmount:       data.VatAmount,
		Items:           items,
	}
}
