package httpadapter_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	h "github.com/sweetlemon356/lab5-rsoi/internal/loyalty/adapters/http"
	a "github.com/sweetlemon356/lab5-rsoi/internal/loyalty/application"
	d "github.com/sweetlemon356/lab5-rsoi/internal/loyalty/domain"
	"github.com/sweetlemon356/lab5-rsoi/internal/platform/auth"
)

const id = "9b4ba1f7-e5ac-465b-ace4-7b54dec20f9a"

type repository struct {
	user, uid, action string
	err               error
}

func TestLoyaltyReceivesEncodedSlashAndUnicodeAsOneUsername(t *testing.T) {
	user := "Test Max/Иван"
	path := "/internal/v1/loyalty/" + url.PathEscape(user)
	s := &repository{}
	w := call(s, "GET", path, user)
	if w.Code != 200 || s.user != user {
		t.Fatalf("status=%d,user=%q", w.Code, s.user)
	}
	s = &repository{}
	w = call(s, "PUT", path+"/reservations/"+id, user)
	if w.Code != 204 || s.user != user || s.uid != id {
		t.Fatalf("status=%d,case=%+v", w.Code, s)
	}
}

func (s *repository) Get(_ context.Context, u string) (d.Account, error) {
	s.user = u
	if s.err != nil {
		return d.Account{}, s.err
	}
	return d.NewAccount(u, 25)
}

func (s *repository) ApplyBooking(_ context.Context, user, uid string, action d.Action) (d.Account, error) {
	s.user = user
	s.uid = uid
	switch action {
	case d.AddBooking:
		s.action = "add"
	case d.CancelBooking:
		s.action = "remove"
	}
	return d.Account{}, s.err
}

func call(s *repository, method, path, subject string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, nil)
	r = r.WithContext(auth.WithSubject(r.Context(), subject))
	h.NewHandler(a.NewService(s), func(context.Context) error { return nil }, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).ServeHTTP(w, r)
	return w
}

func TestLoyaltyHTTPContractAndEncodedIdentity(t *testing.T) {
	s := &repository{}
	w := call(s, "GET", "/internal/v1/loyalty/Test%20Max", "Test Max")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"status":"GOLD","discount":10,"reservationCount":25}` || s.user != "Test Max" {
		t.Fatalf("status=%d,body=%s,user=%s", w.Code, w.Body.String(), s.user)
	}
	for _, tc := range []struct{ method, path, user, action string }{{"PUT", "/internal/v1/loyalty/Test%20Max/reservations/" + id, "Test Max", "add"}, {"DELETE", "/internal/v1/loyalty/%2E%2E/reservations/" + id, "..", "remove"}} {
		s := &repository{}
		w := call(s, tc.method, tc.path, tc.user)
		if w.Code != 204 || s.user != tc.user || s.uid != id || s.action != tc.action || w.Body.Len() != 0 {
			t.Fatalf("status=%d,usecase=%+v", w.Code, s)
		}
	}
	for _, tc := range []struct{ path, subject string }{{"/internal/v1/loyalty/%20/reservations/" + id, " "}, {"/internal/v1/loyalty/user/reservations/bad", "user"}} {
		s := &repository{}
		w := call(s, "PUT", tc.path, tc.subject)
		if w.Code != 400 || s.action != "" {
			t.Fatalf("status=%d", w.Code)
		}
	}
}

func TestLoyaltyConflictAndFailureMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{{d.ErrConflict, 409}, {d.ErrCanceled, 409}, {d.ErrInvalid, 400}, {errors.New("secret"), 500}} {
		w := call(&repository{err: tc.err}, "PUT", "/internal/v1/loyalty/user/reservations/"+id, "user")
		if w.Code != tc.status || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("status=%d,body=%s", w.Code, w.Body.String())
		}
	}
}
