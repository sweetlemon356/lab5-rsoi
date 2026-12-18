package httpadapter

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/sweetlemon356/lab5-rsoi/internal/platform/auth"
	"github.com/sweetlemon356/lab5-rsoi/internal/platform/httpapi"
	"github.com/sweetlemon356/lab5-rsoi/internal/reservation/application"
	"github.com/sweetlemon356/lab5-rsoi/internal/reservation/domain"
)

func (h *Handler) hotels(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Integer(r, "page", 1, 0, math.MaxInt)
	if err != nil {
		return err
	}
	size, err := httpapi.Integer(r, "size", 10, 1, 100)
	if err != nil {
		return err
	}
	result, err := h.service.ListHotels(r.Context(), application.PageQuery{Page: page, Size: size})
	if err != nil {
		return err
	}
	items := make([]hotelResponse, 0, len(result.Items))
	for _, hotel := range result.Items {
		items = append(items, hotelResponse{UID: hotel.UID, Name: hotel.Name, Country: hotel.Country, City: hotel.City, Address: hotel.Address, Stars: hotel.Stars, Price: hotel.Price})
	}
	return httpapi.JSON(w, 200, struct {
		Page  int             `json:"page"`
		Size  int             `json:"pageSize"`
		Total int             `json:"totalElements"`
		Items []hotelResponse `json:"items"`
	}{result.Page, result.PageSize, result.TotalElements, items})
}

func (h *Handler) quote(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		HotelUID  string `json:"hotelUid"`
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
		Discount  *int   `json:"discount"`
	}
	if err := httpapi.Decode(w, r, &body); err != nil {
		return err
	}
	if body.Discount == nil {
		return httpapi.BadRequest("discount is required")
	}
	hotel, err := httpapi.UUID(body.HotelUID)
	if err != nil {
		return err
	}
	start, err := httpapi.Date(body.StartDate)
	if err != nil {
		return err
	}
	end, err := httpapi.Date(body.EndDate)
	if err != nil {
		return err
	}
	result, err := h.service.Quote(r.Context(), hotel, start, end, *body.Discount)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, 200, struct {
		HotelUID  string `json:"hotelUid"`
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
		Price     int64  `json:"price"`
	}{result.HotelUID, result.Stay.StartDate.Format(time.DateOnly), result.Stay.EndDate.Format(time.DateOnly), result.Price})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	user, err := authenticatedUser(r)
	if err != nil {
		return err
	}
	rows, err := h.service.ListReservations(r.Context(), user)
	if err != nil {
		return err
	}
	results := make([]reservationResponse, 0, len(rows))
	for _, row := range rows {
		results = append(results, reservationJSON(row))
	}
	return httpapi.JSON(w, 200, results)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	user, err := authenticatedUser(r)
	if err != nil {
		return err
	}
	id, err := httpapi.UUID(r.PathValue("uid"))
	if err != nil {
		return err
	}
	result, err := h.service.GetReservation(r.Context(), user, id)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, 200, reservationJSON(result))
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	id, err := httpapi.UUID(r.PathValue("uid"))
	if err != nil {
		return err
	}
	var body struct {
		PaymentUID string `json:"paymentUid"`
		HotelUID   string `json:"hotelUid"`
		StartDate  string `json:"startDate"`
		EndDate    string `json:"endDate"`
	}
	if err := httpapi.Decode(w, r, &body); err != nil {
		return err
	}
	user, err := authenticatedUser(r)
	if err != nil {
		return err
	}
	payment, err := httpapi.UUID(body.PaymentUID)
	if err != nil {
		return err
	}
	hotel, err := httpapi.UUID(body.HotelUID)
	if err != nil {
		return err
	}
	start, err := httpapi.Date(body.StartDate)
	if err != nil {
		return err
	}
	end, err := httpapi.Date(body.EndDate)
	if err != nil {
		return err
	}
	if err := h.service.Create(r.Context(), application.CreateCommand{UID: id, Username: user, PaymentUID: payment, HotelUID: hotel, StartDate: start, EndDate: end}); err != nil {
		return err
	}
	w.WriteHeader(201)
	return nil
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) error {
	id, err := httpapi.UUID(r.PathValue("uid"))
	if err != nil {
		return err
	}
	var body struct {
		Username string `json:"username"`
	}
	if err := httpapi.Decode(w, r, &body); err != nil {
		return err
	}
	user, err := httpapi.User(auth.Owner(r.Context(), body.Username))
	if err != nil {
		return err
	}
	if err := h.service.Cancel(r.Context(), user, id); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func authenticatedUser(r *http.Request) (string, error) {
	subject := auth.Subject(r.Context())
	if !auth.ValidSubject(subject) {
		return "", &httpapi.Error{Status: http.StatusUnauthorized, Message: "invalid or missing access token"}
	}
	return subject, nil
}

func classify(err error) (int, string) {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		return 400, "invalid reservation"
	case errors.Is(err, domain.ErrNotFound):
		return 404, "hotel or reservation not found"
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrCanceled):
		return 409, "reservation conflicts with existing operation"
	default:
		return 500, "internal server error"
	}
}
