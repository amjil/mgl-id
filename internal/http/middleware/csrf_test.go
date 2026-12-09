package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProtectCSRF_RejectsMissingToken(t *testing.T) {
	h := ProtectCSRF(false, "http://localhost:4004")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("username=a"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got %d want 403", rec.Code)
	}
}

func TestProtectCSRF_AcceptsMatchingToken(t *testing.T) {
	var sawOK bool
	h := ProtectCSRF(false, "http://localhost:4004")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawOK = true
		w.WriteHeader(http.StatusOK)
	}))

	// Seed cookie via GET.
	getReq := httptest.NewRequest(http.MethodGet, "/login", nil)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	cookie := getRec.Result().Cookies()
	var token string
	for _, c := range cookie {
		if c.Name == CSRFCookieName {
			token = c.Value
		}
	}
	if token == "" {
		t.Fatal("missing csrf cookie")
	}

	body := CSRFFormField + "=" + token + "&username=a"
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: token})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !sawOK {
		t.Fatalf("got %d ok=%v", rec.Code, sawOK)
	}
}

func TestProtectCSRF_SkipsTokenEndpoint(t *testing.T) {
	h := ProtectCSRF(false, "http://localhost:4004")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d want 200", rec.Code)
	}
}
