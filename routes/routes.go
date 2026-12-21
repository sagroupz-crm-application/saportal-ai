// Package routes — routes.go: ai service endpoint registrations.
package routes

import (
	"net/http"

	"ai/handler"
	"ai/services"
)

// New builds the HTTP mux with all ai routes wired.
func New(h *handler.Handler, jwtm *services.Manager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", Health("ai"))
	mux.HandleFunc("GET /openapi.yaml", OpenAPI)

	authed := func(next http.Handler) http.Handler {
		return Authn(jwtm)(RequireFeature(h.DB, "ai")(next))
	}
	mux.Handle("GET /api/v1/ai/opportunities/{id}/score", authed(http.HandlerFunc(h.ScoreOpportunity)))
	mux.Handle("GET /api/v1/ai/opportunity-insights", authed(http.HandlerFunc(h.OpportunityInsights)))
	mux.Handle("GET /api/v1/ai/weekly-summary", authed(http.HandlerFunc(h.WeeklySummary)))
	mux.Handle("GET /api/v1/ai/attendance-insights", authed(http.HandlerFunc(h.AttendanceInsights)))
	mux.Handle("GET /api/v1/ai/opportunities/{id}/brief", authed(http.HandlerFunc(h.DealBrief)))
	mux.Handle("GET /api/v1/ai/quota-forecast", authed(http.HandlerFunc(h.QuotaForecast)))
	mux.Handle("GET /api/v1/ai/duplicates", authed(http.HandlerFunc(h.Duplicates)))
	mux.Handle("POST /api/v1/ai/ask", authed(http.HandlerFunc(h.Ask)))
	mux.Handle("POST /api/v1/ai/dashboards/generate", authed(http.HandlerFunc(h.GenerateDashboard)))
	mux.Handle("POST /api/v1/ai/master-imports/extract", authed(http.HandlerFunc(h.ExtractMasterImport)))
	mux.Handle("POST /api/v1/ai/expenses/receipt-extract", authed(http.HandlerFunc(h.ExtractExpenseReceipt)))
	mux.Handle("POST /api/v1/ai/leads/visiting-card-extract", authed(http.HandlerFunc(h.ExtractVisitingCard)))
	mux.Handle("GET /api/v1/ai/provider", authed(
		RequireRole(services.RoleHRAdmin)(http.HandlerFunc(h.GetAIProvider))))
	mux.Handle("PUT /api/v1/ai/provider", authed(
		RequireRole(services.RoleHRAdmin)(http.HandlerFunc(h.SaveAIProvider))))
	mux.Handle("POST /api/v1/ai/notification-templates/chat", authed(
		RequireRole(services.RoleHRAdmin)(http.HandlerFunc(h.ChatNotificationTemplate))))
	mux.Handle("POST /api/v1/ai/quotation-templates/generate", authed(
		RequireRole(services.RoleHRAdmin)(http.HandlerFunc(h.GenerateQuotationTemplate))))
	mux.Handle("POST /api/v1/ai/quotation-templates/chat", authed(
		RequireRole(services.RoleHRAdmin)(http.HandlerFunc(h.ChatQuotationTemplate))))
	mux.Handle("POST /api/v1/ai/quotation-templates/documents/extract", authed(
		RequireRole(services.RoleHRAdmin)(http.HandlerFunc(h.ExtractQuotationTemplateDocuments))))

	return Chain(mux, Logger, CORS)
}
