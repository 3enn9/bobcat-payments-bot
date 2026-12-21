package max

import (
	"PaymentsBot/internal/codexagent"
	"PaymentsBot/internal/db"
	"PaymentsBot/internal/mail"
	"PaymentsBot/internal/payments"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	maxbot "github.com/max-messenger/max-bot-api-client-go"
	"github.com/max-messenger/max-bot-api-client-go/schemes"
)

type MaxService struct {
	Agent                *codexagent.Service
	Bot                  *maxbot.Api
	Chats                map[string]int64
	payments             *payments.PaymentsService
	db                   *db.Database
	mail                 *mail.Service
	serviceRequestDrafts sync.Map
}

const bunkerHaulsChatID int64 = -72500542391615
const bunkerHaulReportsChatID int64 = -81463756864224
const bunkerHaulReportDeletePayload = "bunker_report:delete"
const serviceRequestChatID int64 = -75696219962080
const serviceRequestAuthorID int64 = 242575328
const serviceRequestDraftRecipient = "ratavina@mail.ru"
const serviceRequestDraftPayload = "service_request:draft"
const serviceRequestDeletePayload = "service_request:delete"

func NewMaxService(token string, payments *payments.PaymentsService, database *db.Database, mailService *mail.Service) (*MaxService, error) {
	api, err := maxbot.New(token)
	if err != nil {
		return nil, err
	}
	chats := map[string]int64{
		"Payments":      -77028763384544,
		"Fuels":         -77028768299744,
		"Cash":          -77028778785504,
		"Rogatka":       -71392114984255,
		"DriverRequest": -78173743561440,
		"WorkerDone":    -78179579607776,
		"Invoices":      -78218659838688,
		"DaysOff":       -78302034737888,
		"Garage":        -78319159032544,
		"Office":        -72499768411455,
	}
	return &MaxService{Bot: api, Chats: chats, payments: payments, db: database, mail: mailService}, nil
}

type PhotoUpload struct {
	Name   string
	Reader io.Reader
}

func (m *MaxService) SendMessageWithPhotos(groupName, text string, photos []PhotoUpload) error {
	chatID, ok := m.Chats[groupName]
	if !ok {
		return fmt.Errorf("group name does not exist: %s", groupName)
	}
	return m.SendPhotosToChat(chatID, text, photos)
}

func (m *MaxService) SendPhotosToChat(chatID int64, text string, photos []PhotoUpload) error {
	return m.sendPhotosToChat(chatID, text, photos, nil)
}

func (m *MaxService) SendBunkerHaulReport(caption string, photos []PhotoUpload) error {
	return m.sendPhotosToChat(bunkerHaulReportsChatID, caption, photos, m.bunkerHaulReportKeyboard())
}

func (m *MaxService) SendBunkerHaulReportToChat(chatID int64, caption string, photos []PhotoUpload) error {
	return m.sendPhotosToChat(chatID, caption, photos, m.bunkerHaulReportKeyboard())
}

func (m *MaxService) bunkerHaulReportKeyboard() *maxbot.Keyboard {
	keyboard := m.Bot.Messages.NewKeyboardBuilder()
	keyboard.AddRow().AddCallback("Удалить", schemes.NEGATIVE, bunkerHaulReportDeletePayload)
	return keyboard
}

func (m *MaxService) sendPhotosToChat(chatID int64, text string, photos []PhotoUpload, keyboard *maxbot.Keyboard) error {
	ctx := context.Background()
	msg := maxbot.NewMessage().SetChat(chatID).SetText(text)

	for _, photo := range photos {
		tokens, err := m.Bot.Uploads.UploadPhotoFromReaderWithName(ctx, photo.Reader, photo.Name)
		if err != nil {
			return fmt.Errorf("upload photo %s: %w", photo.Name, err)
		}
		msg.AddPhoto(tokens)
	}
	if keyboard != nil {
		msg.AddKeyboard(keyboard)
	}

	if err := m.Bot.Messages.Send(ctx, msg); err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	return nil
}

func (m *MaxService) SendFileToGroup(groupName, fileName string, reader io.Reader) error {
	chatID, ok := m.Chats[groupName]
	if !ok {
		return fmt.Errorf("group name does not exist: %s", groupName)
	}
	return m.SendFileToChat(chatID, fileName, reader)
}

func (m *MaxService) SendFileToChat(chatID int64, fileName string, reader io.Reader) error {
	ctx := context.Background()
	info, err := m.Bot.Uploads.UploadMediaFromReaderWithName(ctx, schemes.FILE, reader, fileName)
	if err != nil {
		return fmt.Errorf("upload file: %w", err)
	}

	msg := maxbot.NewMessage().SetChat(chatID).AddFile(info)
	if err := m.Bot.Messages.Send(ctx, msg); err != nil {
		return fmt.Errorf("send file message: %w", err)
	}
	return nil
}

// SendFileAndPhotosToGroup отправляет PDF и фото отдельными сообщениями (MAX — один файл на сообщение).
func (m *MaxService) SendFileAndPhotosToGroup(groupName, fileName string, reader io.Reader, photos []PhotoUpload) error {
	if err := m.SendFileToGroup(groupName, fileName, reader); err != nil {
		return err
	}
	if len(photos) == 0 {
		return nil
	}
	return m.SendMessageWithPhotos(groupName, "", photos)
}

// SendDirectMessage addresses a private dialog by user ID, including updates without chat_id.
func (m *MaxService) SendDirectMessage(userID int64, text string) error {
	return m.Bot.Messages.Send(context.Background(), maxbot.NewMessage().SetUser(userID).SetText(text))
}

func (m *MaxService) SendDirectPNG(userID int64, caption string, png []byte) error {
	ctx := context.Background()
	tokens, err := m.Bot.Uploads.UploadPhotoFromReaderWithName(ctx, bytes.NewReader(png), "table.png")
	if err != nil {
		return fmt.Errorf("upload PNG: %w", err)
	}
	msg := maxbot.NewMessage().SetUser(userID).SetText(caption).AddPhoto(tokens)
	if err := m.Bot.Messages.Send(ctx, msg); err != nil {
		return fmt.Errorf("send PNG: %w", err)
	}
	return nil
}

func (m *MaxService) SendMessageInGroupID(chatID int64, message string) error {
	msg := maxbot.NewMessage().SetChat(chatID).SetText(message)
	err := m.Bot.Messages.Send(context.Background(), msg)
	if err != nil {
		log.Printf("error send message chatID=%d: %v", chatID, err)
	}
	return err
}
func (m *MaxService) SendMessageInGroupName(nameGroup string, message string) error {
	chatID, ok := m.Chats[nameGroup]
	if !ok {
		log.Println("group name does not exists")
		return fmt.Errorf("group name does not exist: %s", nameGroup)
	}

	msg := maxbot.NewMessage().SetChat(chatID).SetText(message)
	err := m.Bot.Messages.Send(context.Background(), msg)
	if err != nil {
		log.Printf("error send message %v", err)
		return err
	}
	return nil
}

func (m *MaxService) Updates(update schemes.UpdateInterface) error {
	switch upd := update.(type) {

	case *schemes.MessageCreatedUpdate:
		if upd.GetChatID() == serviceRequestChatID && upd.Message.Sender.UserId == serviceRequestAuthorID && !upd.Message.Sender.IsBot && isServiceRequest(upd.GetText()) {
			if err := m.sendServiceRequestForAction(upd.GetText()); err != nil {
				return err
			}
		}
		if upd.GetChatID() == bunkerHaulsChatID {
			if err := m.saveBunkerHaulMessage(upd); err != nil {
				return err
			}
		}
		if m.Agent != nil && upd.Message.Recipient.ChatType == schemes.DIALOG && upd.GetUserID() == m.Agent.Owner && !upd.Message.Sender.IsBot {
			text := strings.TrimSpace(upd.GetText())
			if text != "" && (!strings.HasPrefix(text, "/") || text == "/new") {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return m.Agent.Enqueue(ctx, upd.Message.Body.Mid, upd.GetUserID(), text)
			}
		}
		m.handleMessage(upd)

	case *schemes.MessageCallbackUpdate:
		if strings.TrimSpace(upd.Callback.Payload) == bunkerHaulReportDeletePayload {
			m.handleBunkerHaulReportDeleteCallback(upd)
		} else if strings.TrimSpace(upd.Callback.Payload) == serviceRequestDraftPayload {
			m.handleServiceRequestDraftCallback(upd)
		} else if strings.TrimSpace(upd.Callback.Payload) == serviceRequestDeletePayload {
			m.handleServiceRequestDeleteCallback(upd)
		} else {
			m.handleDaysOffCallback(upd)
		}

	case *schemes.MessageEditedUpdate:
		if upd.GetChatID() == bunkerHaulsChatID {
			if err := m.updateBunkerHaulMessage(upd); err != nil {
				return err
			}
		}

	case *schemes.BotStartedUpdate:
		m.handleBotStarted(upd)

	default:
		log.Printf("unknown update %T", upd)
	}

	return nil
}

func (m *MaxService) handleMessage(upd *schemes.MessageCreatedUpdate) {
	text := strings.TrimSpace(upd.GetText())
	if text == "" {
		return
	}

	fields := strings.Fields(text)
	cmd := strings.Split(fields[0], "@")[0]

	switch cmd {
	case "/group":
		m.handleGroupCommand(upd)
		return
	case "/zavtra":
		if !upd.Message.Sender.IsBot {
			m.handleDaysOffTomorrow(upd.GetChatID())
		}
		return
	case "/invoices", "/invoice":
		if !upd.Message.Sender.IsBot {
			m.handleInvoicesCommand(upd)
		}
		return
	}

	if strings.HasPrefix(cmd, "/") {
		log.Println("max: unknown command received")
		return
	}
}

func (m *MaxService) handleBotStarted(upd *schemes.BotStartedUpdate) {
	name := strings.TrimSpace(upd.User.Name)
	username := strings.TrimSpace(upd.User.Username)
	log.Println("bot open: source=max")
	if err := m.db.SaveBotUserIfNew(upd.User.UserId, name, username); err != nil {
		log.Printf("bot user save: %v", err)
	}
}

func (m *MaxService) handleGroupCommand(upd *schemes.MessageCreatedUpdate) {
	chatID := upd.GetChatID()
	ctx := context.Background()
	_ = m.SendMessageInGroupID(chatID, fmt.Sprintf("ID этой группы: %d", chatID))

	_, err := m.Bot.Chats.GetChat(ctx, chatID)
	if err != nil {
		log.Printf("max /group: GetChat error chatID=%d: %v", chatID, err)
		return
	}

	_, err = m.Bot.Chats.GetChatMembership(ctx, chatID)
	if err != nil {
		log.Printf("max /group: GetChatMembership error chatID=%d: %v", chatID, err)
	}

	_, err = m.Bot.Chats.GetChatAdmins(ctx, chatID)
	if err != nil {
		log.Printf("max /group: GetChatAdmins error chatID=%d: %v", chatID, err)
	}
}
