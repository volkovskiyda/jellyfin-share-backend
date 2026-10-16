package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/config"
)

func newTestRouter(limit int) http.Handler {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	cfg := &config.Config{RateLimitRequests: limit, RateLimitWindow: time.Minute}

	r := chi.NewRouter()
	r.Use(chimiddleware.RealIP)
	mountPublicRoutes(r, cfg, publicRoutes{
		GetShareInfo:         ok,
		RequestProlongation:  ok,
		ValidatePassword:     ok,
		StartPlayback:        ok,
		GetShareEpisodes:     ok,
		StartEpisodePlayback: ok,
		ServeImage:           ok,
		Heartbeat:            ok,
		FinishPlayback:       ok,
		ServeStream:          ok,
	})
	return r
}

func burst(t *testing.T, h http.Handler, method, path string, n int) (okCount, limited int) {
	t.Helper()
	for i := 0; i < n; i++ {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = "203.0.113.7:4444"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		switch rec.Code {
		case http.StatusOK:
			okCount++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("%s %s: unexpected status %d", method, path, rec.Code)
		}
	}
	return okCount, limited
}

// A player fetching HLS segments must never be throttled: a seek or a cold
// start requests dozens of segments within a second or two.
func TestStreamAndSessionRoutesAreNotRateLimited(t *testing.T) {
	const limit = 20
	h := newTestRouter(limit)
	const session = "c2fcef1a-5e8e-4498-b362-497919ca3dc2"

	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/public/stream/" + session + "/master.m3u8"},
		{http.MethodGet, "/api/public/stream/" + session + "/hls1/main/109.ts?x=1"},
		{http.MethodPost, "/api/public/sessions/" + session + "/heartbeat"},
		{http.MethodPost, "/api/public/sessions/" + session + "/finish"},
	}
	for _, c := range cases {
		okCount, limited := burst(t, h, c.method, c.path, limit*5)
		if limited != 0 || okCount != limit*5 {
			t.Errorf("%s %s: got %d ok / %d throttled, want all %d ok", c.method, c.path, okCount, limited, limit*5)
		}
	}
}

// Share-token endpoints stay rate limited per IP.
func TestShareRoutesAreRateLimited(t *testing.T) {
	const limit = 20
	h := newTestRouter(limit)

	okCount, limited := burst(t, h, http.MethodGet, "/api/public/shares/7abcfa1ffafd3c4553b4a95e", limit*2)
	if okCount != limit || limited != limit {
		t.Fatalf("got %d ok / %d throttled, want %d / %d", okCount, limited, limit, limit)
	}

	// The limit is shared across the guessable endpoints for the same IP.
	_, limited = burst(t, h, http.MethodPost, "/api/public/shares/7abcfa1ffafd3c4553b4a95e/password", 1)
	if limited != 1 {
		t.Fatalf("password endpoint not throttled after share lookups exhausted the budget")
	}
}
