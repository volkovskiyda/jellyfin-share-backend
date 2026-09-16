package jellyfin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthHeader(t *testing.T) {
	c := NewClient("http://jellyfin:8096/", "abc123")

	got := c.AuthHeader()
	if !strings.HasPrefix(got, "MediaBrowser ") {
		t.Fatalf("AuthHeader() = %q, want MediaBrowser scheme", got)
	}
	if !strings.Contains(got, `Token="abc123"`) {
		t.Fatalf("AuthHeader() = %q, want Token=\"abc123\"", got)
	}
}

func TestDoRequestUsesAuthorizationHeader(t *testing.T) {
	var gotAuth, gotEmby, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotEmby = r.Header.Get("X-Emby-Token")
		gotQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "abc123")
	resp, err := c.doRequest(context.Background(), http.MethodGet, "/Users", nil)
	if err != nil {
		t.Fatalf("doRequest: %v", err)
	}
	resp.Body.Close()

	if gotAuth != c.AuthHeader() {
		t.Errorf("Authorization = %q, want %q", gotAuth, c.AuthHeader())
	}
	if gotEmby != "" {
		t.Errorf("legacy X-Emby-Token header sent: %q", gotEmby)
	}
	if strings.Contains(gotQuery, "api_key") {
		t.Errorf("legacy api_key query param sent: %q", gotQuery)
	}
}
