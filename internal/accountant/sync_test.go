package accountant

import (
	"context"
	"errors"
	"testing"
	"time"

	"PaymentsBot/internal/mail"
)

type draftFunc func(string, []mail.DraftAttachment, string) error

func (f draftFunc) SaveDraftPDFsWithKey(subject string, files []mail.DraftAttachment, key string) error {
	return f(subject, files, key)
}

func TestDraftRetriesUntilSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	attempts := 0
	files := []mail.DraftAttachment{{FileName: "1010.pdf", PDF: []byte("pdf")}}
	im := Importer{Drafts: draftFunc(func(subject string, got []mail.DraftAttachment, key string) error {
		attempts++
		if key != "INBOX:62796" || subject != "1010" || len(got) != 1 || string(got[0].PDF) != "pdf" {
			t.Fatal("draft changed")
		}
		if attempts <= 5 {
			return errors.New("connection reset")
		}
		return nil
	})}
	if err := im.saveDraftUntilSuccess(ctx, "INBOX:62796", "1010", files, 0); err != nil || attempts != 6 {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}
}

func TestDraftCancellationStopsRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	im := Importer{Drafts: draftFunc(func(string, []mail.DraftAttachment, string) error {
		cancel()
		return errors.New("timeout")
	})}
	if err := im.saveDraftUntilSuccess(ctx, "INBOX:62796", "1010", nil, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
