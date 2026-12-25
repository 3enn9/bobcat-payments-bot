package transport

import (
	"PaymentsBot/transport/http/handlers"
	"net/http"

	"github.com/gorilla/mux"
)

func NewRouter(
	banks *handlers.BanksHandler,
	telegram *handlers.TelegramHandler,
	max *handlers.MaxHandler,
	miniApp *handlers.MiniAppHandler,
) *mux.Router {
	router := mux.NewRouter().StrictSlash(true)
	router.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}).Methods(http.MethodGet)

	router.HandleFunc(
		"/telegram/webhook",
		telegram.TelegramUpdates,
	)

	router.HandleFunc(
		"/max/webhook",
		max.MaxUpdates,
	)

	router.HandleFunc(
		"/webhook",
		banks.TochkaBankHandler,
	)

	router.HandleFunc(
		"/modulbank",
		banks.ModuleBankHandler,
	)

	router.HandleFunc(
		"/tbank",
		banks.TBankHandler,
	)

	router.HandleFunc(
		"/api/miniapp/open",
		miniApp.LogBotOpen,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/requests",
		miniApp.CreateRequest,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/rogatka-requests",
		miniApp.ListRogatkaRequests,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/rogatka-requests/{id}/assign",
		miniApp.AssignRogatkaDriver,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/rogatka-requests/{id}/complete",
		miniApp.CompleteRogatkaRequest,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/rogatka-requests/{id}",
		miniApp.DeleteRogatkaRequest,
	).Methods(http.MethodDelete, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/suppliers",
		miniApp.SearchInvoiceSuppliers,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/buyers",
		miniApp.SearchInvoiceBuyers,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/banks",
		miniApp.SearchInvoiceBanks,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices",
		miniApp.CreateInvoice,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/unpaid/firms",
		miniApp.ListUnpaidInvoiceFirms,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/email/firms",
		miniApp.ListUnpaidInvoiceEmailFirms,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/buyers/{buyerId}/emails",
		miniApp.ListInvoiceBuyerEmails,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/buyers/{buyerId}/emails",
		miniApp.AddInvoiceBuyerEmail,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/buyers/{buyerId}/emails/{emailId}",
		miniApp.DeleteInvoiceBuyerEmail,
	).Methods(http.MethodDelete, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/unpaid",
		miniApp.ListUnpaidInvoices,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/{id}/cancel",
		miniApp.CancelInvoice,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/{id}/hide",
		miniApp.SetInvoiceHidden(true),
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/{id}/unhide",
		miniApp.SetInvoiceHidden(false),
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/{id}/send",
		miniApp.SendOpenInvoiceEmail,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/invoices/{id}/items",
		miniApp.ListInvoiceItems,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/payments/match/firms",
		miniApp.ListMatchFirms,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/payments/match",
		miniApp.ListMatchData,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/payments/match",
		miniApp.MatchPayment,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/garage-work",
		miniApp.CreateGarageWork,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/equipment",
		miniApp.ListEquipment,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/bunker-hauls/surnames",
		miniApp.SuggestBunkerHaulSurnames,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/bunker-hauls",
		miniApp.ListBunkerHaulMessages,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/bunker-hauls/comment",
		miniApp.GetBunkerHaulReportComment,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/bunker-hauls/comment",
		miniApp.SaveBunkerHaulReportComment,
	).Methods(http.MethodPut, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/bunker-hauls/send",
		miniApp.SendBunkerHaulReport,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/bunker-hauls/{id}/annotation",
		miniApp.SaveBunkerHaulAnnotation,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/fuels",
		miniApp.ListFuelEntries,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/fuels/holders",
		miniApp.SuggestFuelHolders,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/fuels/{id}/split",
		miniApp.SplitFuelEntry,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/fuels/{id}",
		miniApp.UpdateFuelEquipment,
	).Methods(http.MethodPut, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/days-off/upcoming",
		miniApp.ListUpcomingDaysOff,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/days-off",
		miniApp.CreateDaysOff,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/days-off",
		miniApp.ListDaysOff,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/cash/workers",
		miniApp.ListCashWorkers,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/cash",
		miniApp.ListWorkerCash,
	).Methods(http.MethodGet, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/cash",
		miniApp.CreateWorkerCashEntry,
	).Methods(http.MethodPost, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/cash/{id}",
		miniApp.UpdateWorkerCashEntry,
	).Methods(http.MethodPut, http.MethodOptions)

	router.HandleFunc(
		"/api/miniapp/cash/{id}",
		miniApp.DeleteWorkerCashEntry,
	).Methods(http.MethodDelete, http.MethodOptions)

	router.HandleFunc("/api/miniapp/bunker-hauls/{id:[0-9]+}", miniApp.ChangeBunkerHaulMessage).Methods(http.MethodPut, http.MethodDelete, http.MethodOptions)
	return router
}
