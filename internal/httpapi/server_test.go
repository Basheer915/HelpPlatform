package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateTicketRejectsInvalidInputBeforePersistence(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"invalid email", `{"customer_name":"Ada","email":"not-an-email","subject":"Help","description":"Details"}`},
		{"unknown field", `{"customer_name":"Ada","email":"ada@example.com","subject":"Help","description":"Details","admin":true}`},
		{"empty subject", `{"customer_name":"Ada","email":"ada@example.com","subject":" ","description":"Details"}`},
		{"multiple JSON values", `{"customer_name":"Ada","email":"ada@example.com","subject":"Help","description":"Details"} {}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/tickets", strings.NewReader(tt.body))
			response := httptest.NewRecorder()
			New(nil, nil).ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body: %s", response.Code, http.StatusBadRequest, response.Body)
			}
		})
	}
}

func TestTicketIDValidationRejectsMalformedUUID(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/tickets/not-a-uuid", nil)
	response := httptest.NewRecorder()
	New(nil, nil).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}
