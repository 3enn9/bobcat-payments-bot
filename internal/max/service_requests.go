package max

import (
	"PaymentsBot/internal/mail"
	"context"
	"errors"
	"log"
	"strings"
	"time"

	maxbot "github.com/max-messenger/max-bot-api-client-go"
	"github.com/max-messenger/max-bot-api-client-go/schemes"
)

func isServiceRequest(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	firstLine, _, _ := strings.Cut(text, "\n")
	return strings.Contains(firstLine, ":") && strings.Contains(strings.ToLower(text), "услуг")
}

func (m *MaxService) sendServiceRequestForAction(text string) error {
	keyboard := m.Bot.Messages.NewKeyboardBuilder()
	keyboard.AddRow().
		AddCallback("Отправить", schemes.POSITIVE, serviceRequestSendPayload).
		AddCallback("Удалить", schemes.NEGATIVE, serviceRequestDeletePayload)
	message := maxbot.NewMessage().
		SetChat(serviceRequestChatID).
		SetText(text).
		AddKeyboard(keyboard)
	if err := m.Bot.Messages.Send(context.Background(), message); err != nil {
		return err
	}
	return nil
}

func (m *MaxService) handleServiceRequestSendCallback(upd *schemes.MessageCallbackUpdate) {
	if upd.Message == nil || upd.GetChatID() != serviceRequestChatID {
		m.answerCallback(upd, "Заявка доступна только в нужной группе")
		return
	}
	if m.mail == nil {
		m.answerCallback(upd, "Отправка почты не настроена")
		return
	}
	subject, body, ok := serviceRequestEmailParts(upd.Message.Body.Text)
	if !ok {
		m.answerCallback(upd, "Не удалось разобрать заявку")
		return
	}
	if err := m.mail.SendText(serviceRequestEmail, subject, body); err != nil {
		log.Printf("send service request email: %v", err)
		var sentCopyErr *mail.SentCopyError
		if errors.As(err, &sentCopyErr) {
			m.setServiceRequestSavingCopy(upd.Message)
			m.retryServiceRequestSaveCopy(*upd.Message, subject, body)
			m.answerCallback(upd, "Письмо отправлено. Бот продолжит сохранять копию автоматически")
			return
		}
		m.answerCallback(upd, "Не удалось отправить письмо")
		return
	}
	m.markServiceRequestSent(upd.Message)
	m.answerCallback(upd, "Письмо отправлено на "+serviceRequestEmail)
}

func serviceRequestEmailParts(text string) (string, string, bool) {
	subject, body, ok := strings.Cut(text, ":")
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	return subject, body, ok && subject != "" && body != ""
}

func (m *MaxService) markServiceRequestSent(message *schemes.Message) {
	messageID := strings.TrimSpace(message.Body.Mid)
	if messageID != "" {
		updatedText := strings.TrimSpace(message.Body.Text) + "\n\n✅ Отправлено"
		if err := m.Bot.Messages.EditMessage(context.Background(), messageID, maxbot.NewMessage().SetText(updatedText)); err != nil {
			log.Printf("mark service request sent message id=%s: %v", messageID, err)
		}
	}
}

func (m *MaxService) setServiceRequestSavingCopy(message *schemes.Message) {
	messageID := strings.TrimSpace(message.Body.Mid)
	if messageID == "" {
		return
	}
	text := strings.TrimSpace(message.Body.Text) + "\n\n📨 Письмо отправлено. Сохраняю копию в «Отправленные»…"
	edit := maxbot.NewMessage().SetText(text)
	if err := m.Bot.Messages.EditMessage(context.Background(), messageID, edit); err != nil {
		log.Printf("show service request saving status message id=%s: %v", messageID, err)
	}
}

func (m *MaxService) retryServiceRequestSaveCopy(message schemes.Message, subject, body string) {
	go func() {
		delay := 10 * time.Second
		for {
			time.Sleep(delay)
			if err := m.mail.SaveSentText(serviceRequestEmail, subject, body); err == nil {
				m.markServiceRequestSent(&message)
				log.Printf("service request email copy saved message id=%s", message.Body.Mid)
				return
			} else {
				log.Printf("retry saving service request email copy message id=%s: %v", message.Body.Mid, err)
			}
			if delay < 15*time.Minute {
				delay *= 2
				if delay > 15*time.Minute {
					delay = 15 * time.Minute
				}
			}
		}
	}()
}

func (m *MaxService) handleServiceRequestDeleteCallback(upd *schemes.MessageCallbackUpdate) {
	if upd.Message == nil || upd.GetChatID() != serviceRequestChatID || strings.TrimSpace(upd.Message.Body.Mid) == "" {
		m.answerCallback(upd, "Не удалось определить сообщение заявки")
		return
	}
	messageID := strings.TrimSpace(upd.Message.Body.Mid)
	result, err := m.Bot.Messages.DeleteMessage(context.Background(), messageID)
	if err != nil {
		log.Printf("delete service request message id=%s: %v", messageID, err)
		m.answerCallback(upd, "Не удалось удалить заявку")
		return
	}
	if result != nil && !result.Success {
		log.Printf("delete service request message id=%s: %s", messageID, result.Message)
		m.answerCallback(upd, "Не удалось удалить заявку")
		return
	}
	m.answerCallback(upd, "Заявка удалена")
}
