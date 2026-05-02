package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminAuth(t *testing.T) {
	apiKey := "secret-key-12345"
	handler := AdminAuth(apiKey)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name       string
		setup      func(r *http.Request)
		wantStatus int
	}{
		{
			name:       "missing header",
			setup:      func(r *http.Request) {},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "wrong X-Backend-Key",
			setup:      func(r *http.Request) { r.Header.Set("X-Backend-Key", "nope") },
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "correct X-Backend-Key",
			setup:      func(r *http.Request) { r.Header.Set("X-Backend-Key", apiKey) },
			wantStatus: http.StatusOK,
		},
		{
			name:       "correct Authorization Bearer",
			setup:      func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+apiKey) },
			wantStatus: http.StatusOK,
		},
		{
			name:       "Authorization without Bearer prefix is treated as raw key",
			setup:      func(r *http.Request) { r.Header.Set("Authorization", apiKey) },
			wantStatus: http.StatusOK,
		},
		{
			name:       "empty key with empty config still requires header (rejected)",
			setup:      func(r *http.Request) { r.Header.Set("X-Backend-Key", "") },
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/admin/shares", nil)
			c.setup(req)

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != c.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, c.wantStatus)
			}
		})
	}
}
