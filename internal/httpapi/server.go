package httpapi

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"helpplatform/internal/model"
	"helpplatform/internal/store"
)

//go:embed web/index.html
var webFiles embed.FS

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
var idPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Server struct {
	tickets  *store.Store
	cache    *redis.Client
	requests atomic.Uint64
	failures atomic.Uint64
	created  atomic.Uint64
}

func New(tickets *store.Store, cache *redis.Client) http.Handler {
	s := &Server{tickets: tickets, cache: cache}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.home)
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	mux.HandleFunc("GET /metrics", s.metrics)
	mux.HandleFunc("POST /api/v1/tickets", s.createTicket)
	mux.HandleFunc("GET /api/v1/tickets", s.listTickets)
	mux.HandleFunc("GET /api/v1/tickets/{id}", s.getTicket)
	mux.HandleFunc("PATCH /api/v1/tickets/{id}/status", s.updateStatus)
	return s.instrument(mux)
}

func (s *Server) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		if recorder.status >= http.StatusInternalServerError {
			s.failures.Add(1)
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, webFiles, "web/index.html")
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.tickets.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if err := s.cache.Ping(r.Context()).Err(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "redis unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(w, "# HELP helpplatform_http_requests_total Total HTTP requests.\n# TYPE helpplatform_http_requests_total counter\nhelpplatform_http_requests_total %d\n", s.requests.Load())
	_, _ = fmt.Fprintf(w, "# HELP helpplatform_http_failures_total HTTP 5xx responses.\n# TYPE helpplatform_http_failures_total counter\nhelpplatform_http_failures_total %d\n", s.failures.Load())
	_, _ = fmt.Fprintf(w, "# HELP helpplatform_tickets_created_total Tickets created by this API instance.\n# TYPE helpplatform_tickets_created_total counter\nhelpplatform_tickets_created_total %d\n", s.created.Load())
}

func (s *Server) createTicket(w http.ResponseWriter, r *http.Request) {
	var input model.CreateTicket
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.Email = strings.TrimSpace(input.Email)
	input.Subject = strings.TrimSpace(input.Subject)
	input.Description = strings.TrimSpace(input.Description)
	if input.CustomerName == "" || len(input.CustomerName) > 120 {
		writeError(w, http.StatusBadRequest, "customer_name must contain 1-120 characters")
		return
	}
	if !emailPattern.MatchString(input.Email) || len(input.Email) > 254 {
		writeError(w, http.StatusBadRequest, "email must be a valid email address")
		return
	}
	if input.Subject == "" || len(input.Subject) > 200 {
		writeError(w, http.StatusBadRequest, "subject must contain 1-200 characters")
		return
	}
	if input.Description == "" || len(input.Description) > 10000 {
		writeError(w, http.StatusBadRequest, "description must contain 1-10000 characters")
		return
	}

	ticket, err := s.tickets.Create(r.Context(), input)
	if err != nil {
		log.Printf("create ticket: %v", err)
		writeError(w, http.StatusInternalServerError, "could not create ticket")
		return
	}
	s.created.Add(1)
	if err := s.cache.LPush(r.Context(), "tickets:automation", ticket.ID).Err(); err != nil {
		log.Printf("enqueue ticket %s for automation; worker database reconciliation will retry: %v", ticket.ID, err)
	}
	writeJSON(w, http.StatusCreated, ticket)
}

func (s *Server) listTickets(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && !validStatus(status) {
		writeError(w, http.StatusBadRequest, "status must be open, in_progress, or resolved")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	tickets, err := s.tickets.List(r.Context(), status, limit)
	if err != nil {
		log.Printf("list tickets: %v", err)
		writeError(w, http.StatusInternalServerError, "could not list tickets")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": tickets, "count": len(tickets)})
}

func (s *Server) getTicket(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid ticket ID")
		return
	}
	ticket, err := s.tickets.Get(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "ticket not found")
		return
	}
	if err != nil {
		log.Printf("get ticket: %v", err)
		writeError(w, http.StatusInternalServerError, "could not retrieve ticket")
		return
	}
	writeJSON(w, http.StatusOK, ticket)
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid ticket ID")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validStatus(body.Status) {
		writeError(w, http.StatusBadRequest, "status must be open, in_progress, or resolved")
		return
	}
	ticket, err := s.tickets.SetStatus(r.Context(), id, body.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "ticket not found")
		return
	}
	if err != nil {
		log.Printf("update ticket status: %v", err)
		writeError(w, http.StatusInternalServerError, "could not update ticket status")
		return
	}
	writeJSON(w, http.StatusOK, ticket)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid JSON request: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("request body must contain a single JSON object")
	}
	return nil
}

func validStatus(status string) bool {
	return status == "open" || status == "in_progress" || status == "resolved"
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
