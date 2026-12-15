package max

import (
	"context"
	"log"
	"strings"

	"github.com/max-messenger/max-bot-api-client-go/schemes"
)

func (m *MaxService) handleBunkerHaulReportDeleteCallback(upd *schemes.MessageCallbackUpdate) {
	if upd.Message == nil || strings.TrimSpace(upd.Message.Body.Mid) == "" {
		m.answerCallback(upd, "Не удалось определить сообщение отчёта")
		return
	}

	messageID := strings.TrimSpace(upd.Message.Body.Mid)
	result, err := m.Bot.Messages.DeleteMessage(context.Background(), messageID)
	if err != nil {
		log.Printf("delete bunker haul report message id=%s: %v", messageID, err)
		m.answerCallback(upd, "Не удалось удалить отчёт")
		return
	}
	if result != nil && !result.Success {
		log.Printf("delete bunker haul report message id=%s: %s", messageID, result.Message)
		m.answerCallback(upd, "Не удалось удалить отчёт")
		return
	}

	m.answerCallback(upd, "Отчёт удалён")
}
