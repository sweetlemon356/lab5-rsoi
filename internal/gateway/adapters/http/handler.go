package httpadapter

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/sweetlemon356/lab5-rsoi/internal/gateway/application"
	"github.com/sweetlemon356/lab5-rsoi/internal/platform/httpapi"
)

type endpoint func(http.ResponseWriter, *http.Request) error

// Handler translates public HTTP requests into application service calls.
type Handler struct {
	service *application.Service
}

func NewHandler(service *application.Service, timeout time.Duration, logger *slog.Logger) http.Handler {
	h := &Handler{service: service}
	mux := http.NewServeMux()
	registerSwagger(mux)
	handle := func(pattern string, handler endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r); err != nil {
				logger.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
				if !w.(*responseWriter).written {
					writeError(w, err)
				}
			}
		})
	}
	handle("GET /api/v1/hotels", h.listHotels)
	handle("GET /api/v1/me", h.getMe)
	handle("GET /api/v1/loyalty", h.getLoyalty)
	handle("GET /api/v1/reservations", h.listReservations)
	handle("GET /api/v1/reservations/{reservationUid}", h.getReservation)
	handle("POST /api/v1/reservations", h.createReservation)
	handle("DELETE /api/v1/reservations/{reservationUid}", h.cancelReservation)
	handle("GET /manage/health", func(w http.ResponseWriter, _ *http.Request) error {
		return writeJSON(w, 200, struct {
			Status string `json:"status"`
		}{"UP"})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writer := &responseWriter{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("panic in request handler", "panic", recovered)
				if !writer.written {
					writeError(writer, errors.New("handler panic"))
				}
			}
		}()
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		mux.ServeHTTP(writer, r.WithContext(ctx))
	})
}

type responseWriter struct {
	http.ResponseWriter
	written bool
}

func (w *responseWriter) WriteHeader(status int) {
	w.written = true
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseWriter) Write(data []byte) (int, error) {
	if !w.written {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, err = w.Write(append(data, '\n'))
	return err
}

type fieldErrorResponse struct {
	Field string `json:"field"`
	Error string `json:"error"`
}
type errorResponse struct {
	Message string               `json:"message"`
	Errors  []fieldErrorResponse `json:"errors,omitempty"`
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	response := errorResponse{Message: "internal server error"}
	var validation *application.ValidationError
	var dependency *application.DependencyError
	var transport *httpapi.Error
	switch {
	case errors.As(err, &transport):
		status, response.Message = transport.Status, transport.Message
	case errors.Is(err, application.ErrUnauthorized):
		w.Header().Set("WWW-Authenticate", "Bearer")
		status, response.Message = http.StatusUnauthorized, application.ErrUnauthorized.Error()
	case errors.Is(err, application.ErrForbidden):
		status, response.Message = http.StatusForbidden, application.ErrForbidden.Error()
	case errors.As(err, &validation):
		status = 400
		response.Message = "invalid request"
		for _, field := range validation.Fields {
			response.Errors = append(response.Errors, fieldErrorResponse{Field: field.Field, Error: field.Error})
		}
	case errors.As(err, &dependency):
		status = 500
		if dependency.Service == "loyalty" {
			status = 503
		}
		response.Message = map[string]string{
			"reservation": "Reservation Service unavailable",
			"payment":     "Payment Service unavailable",
			"loyalty":     "Loyalty Service unavailable",
		}[dependency.Service]
		if response.Message == "" {
			response.Message = "dependent service unavailable"
		}
	case errors.Is(err, context.DeadlineExceeded):
		status = 504
		response.Message = "request deadline exceeded"
	case errors.Is(err, context.Canceled):
		status = 408
		response.Message = "request canceled"
	case errors.Is(err, application.ErrNotFound):
		status = 404
		response.Message = "resource not found"
	}
	_ = writeJSON(w, status, response)
}
