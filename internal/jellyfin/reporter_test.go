package jellyfin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type recordedCall struct {
	path   string
	auth   string
	xff    string
	body   map[string]any
	method string
}

type fakeJellyfin struct {
	mu    sync.Mutex
	calls []recordedCall
	srv   *httptest.Server
}

func newFakeJellyfin(t *testing.T) *fakeJellyfin {
	f := &fakeJellyfin{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		f.mu.Lock()
		f.calls = append(f.calls, recordedCall{
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			xff:    r.Header.Get("X-Forwarded-For"),
			body:   body,
			method: r.Method,
		})
		f.mu.Unlock()

		switch r.URL.Path {
		case "/Users/AuthenticateByName":
			if body["Username"] != "jfshare" || body["Pw"] != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"AccessToken":"tok-` + extractDeviceID(r.Header.Get("Authorization")) + `","User":{"Id":"u1"}}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func extractDeviceID(auth string) string {
	const key = `DeviceId="`
	i := strings.Index(auth, key)
	if i < 0 {
		return ""
	}
	rest := auth[i+len(key):]
	return rest[:strings.Index(rest, `"`)]
}

// waitFor polls until the fake has at least n calls or the deadline passes.
func (f *fakeJellyfin) waitFor(t *testing.T, n int) []recordedCall {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		if len(f.calls) >= n {
			out := append([]recordedCall(nil), f.calls...)
			f.mu.Unlock()
			return out
		}
		f.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.Fatalf("expected at least %d calls, got %d: %+v", n, len(f.calls), f.calls)
	return nil
}

func paths(calls []recordedCall) []string {
	out := make([]string, len(calls))
	for i, c := range calls {
		out[i] = c.path
	}
	return out
}

func newTestReporter(f *fakeJellyfin, cfg ReporterConfig, clock *time.Time) *Reporter {
	r := NewReporter(NewClient(f.srv.URL, "apikey"), cfg)
	r.now = func() time.Time { return *clock }
	return r
}

func i64(v int64) *int64 { return &v }
func b(v bool) *bool     { return &v }

func TestStartProgressStopWithApiKey(t *testing.T) {
	f := newFakeJellyfin(t)
	clock := time.Date(2026, 10, 16, 19, 0, 0, 0, time.UTC)
	r := newTestReporter(f, ReporterConfig{ForwardViewerIP: true, IdleStop: time.Minute}, &clock)
	id := uuid.New()

	// Segment fetches without an item are ignored until the item is known.
	r.Playing(Activity{SessionID: id})
	r.Playing(Activity{SessionID: id, ItemID: "item1", ShareToken: "7abcfa1ffafd", UserAgent: "VLC/3.0.20 LibVLC/3.0.20", ViewerIP: "198.51.100.9", DirectStream: true})
	calls := f.waitFor(t, 1)
	if calls[0].path != "/Sessions/Playing" {
		t.Fatalf("first call = %s, want /Sessions/Playing", calls[0].path)
	}
	if !strings.Contains(calls[0].auth, `Token="apikey"`) || !strings.Contains(calls[0].auth, `DeviceId="`+id.String()+`"`) || !strings.Contains(calls[0].auth, `Device="VLC (7abcfa1f)"`) {
		t.Fatalf("auth header = %q", calls[0].auth)
	}
	if calls[0].xff != "198.51.100.9" {
		t.Fatalf("X-Forwarded-For = %q", calls[0].xff)
	}
	if calls[0].body["ItemId"] != "item1" || calls[0].body["PlaySessionId"] != id.String() || calls[0].body["PlayMethod"] != "DirectStream" {
		t.Fatalf("start body = %+v", calls[0].body)
	}

	// Progress is throttled: 3 s later nothing is sent, 10 s later it is.
	clock = clock.Add(3 * time.Second)
	r.Playing(Activity{SessionID: id, PositionSeconds: i64(3)})
	time.Sleep(20 * time.Millisecond)
	if got := f.waitFor(t, 1); len(got) != 1 {
		t.Fatalf("progress sent too early: %v", paths(got))
	}
	clock = clock.Add(8 * time.Second)
	r.Playing(Activity{SessionID: id, PositionSeconds: i64(11)})
	calls = f.waitFor(t, 2)
	if calls[1].path != "/Sessions/Playing/Progress" || calls[1].body["PositionTicks"] != float64(11*ticksPerSecond) || calls[1].body["IsPaused"] != false {
		t.Fatalf("progress call = %+v", calls[1])
	}

	// A pause change is reported immediately regardless of throttle.
	clock = clock.Add(time.Second)
	r.Playing(Activity{SessionID: id, IsPaused: b(true)})
	calls = f.waitFor(t, 3)
	if calls[2].path != "/Sessions/Playing/Progress" || calls[2].body["IsPaused"] != true {
		t.Fatalf("pause call = %+v", calls[2])
	}

	// Stop sends Stopped with the final position and no Logout (api key mode).
	r.Stop(id, i64(42))
	calls = f.waitFor(t, 4)
	if calls[3].path != "/Sessions/Playing/Stopped" || calls[3].body["PositionTicks"] != float64(42*ticksPerSecond) {
		t.Fatalf("stop call = %+v", calls[3])
	}
	time.Sleep(20 * time.Millisecond)
	if got := f.waitFor(t, 4); len(got) != 4 {
		t.Fatalf("unexpected extra calls: %v", paths(got))
	}
	if r.Active(id) {
		t.Fatal("session still active after Stop")
	}
}

func TestUserModeLogsInPerSessionAndLogsOut(t *testing.T) {
	f := newFakeJellyfin(t)
	clock := time.Now()
	r := newTestReporter(f, ReporterConfig{Username: "jfshare", Password: "secret", IdleStop: time.Minute}, &clock)
	id := uuid.New()

	r.Playing(Activity{SessionID: id, ItemID: "item1", UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/145.0.0.0 Safari/537.36"})
	calls := f.waitFor(t, 2)
	if got := paths(calls); got[0] != "/Users/AuthenticateByName" || got[1] != "/Sessions/Playing" {
		t.Fatalf("calls = %v", got)
	}
	if strings.Contains(calls[0].auth, "Token=") {
		t.Fatalf("login must not carry a token: %q", calls[0].auth)
	}
	wantToken := `Token="tok-` + id.String() + `"`
	if !strings.Contains(calls[1].auth, wantToken) {
		t.Fatalf("start auth = %q, want %s", calls[1].auth, wantToken)
	}

	r.Stop(id, nil)
	calls = f.waitFor(t, 4)
	if got := paths(calls); got[2] != "/Sessions/Playing/Stopped" || got[3] != "/Sessions/Logout" {
		t.Fatalf("calls = %v", got)
	}
	if !strings.Contains(calls[3].auth, wantToken) {
		t.Fatalf("logout auth = %q", calls[3].auth)
	}
}

func TestUserModeFallsBackToApiKeyWhenLoginFails(t *testing.T) {
	f := newFakeJellyfin(t)
	clock := time.Now()
	r := newTestReporter(f, ReporterConfig{Username: "jfshare", Password: "wrong", IdleStop: time.Minute}, &clock)
	id := uuid.New()

	r.Playing(Activity{SessionID: id, ItemID: "item1"})
	calls := f.waitFor(t, 2)
	if calls[1].path != "/Sessions/Playing" || !strings.Contains(calls[1].auth, `Token="apikey"`) {
		t.Fatalf("expected api-key start after failed login, got %+v", calls[1])
	}
}

func TestSweeperStopsIdleSessionsAndRestartsOnActivity(t *testing.T) {
	f := newFakeJellyfin(t)
	clock := time.Now()
	r := newTestReporter(f, ReporterConfig{IdleStop: time.Minute}, &clock)
	id := uuid.New()

	r.Playing(Activity{SessionID: id, ItemID: "item1"})
	f.waitFor(t, 1)

	clock = clock.Add(30 * time.Second)
	r.sweep()
	time.Sleep(20 * time.Millisecond)
	if got := f.waitFor(t, 1); len(got) != 1 {
		t.Fatalf("stopped too early: %v", paths(got))
	}

	clock = clock.Add(31 * time.Second)
	r.sweep()
	calls := f.waitFor(t, 2)
	if calls[1].path != "/Sessions/Playing/Stopped" {
		t.Fatalf("calls = %v", paths(calls))
	}
	if r.Active(id) {
		t.Fatal("session should be inactive after idle stop")
	}

	// Activity after an idle stop registers a fresh start (same item remembered).
	clock = clock.Add(time.Second)
	r.Playing(Activity{SessionID: id})
	calls = f.waitFor(t, 3)
	if calls[2].path != "/Sessions/Playing" || calls[2].body["ItemId"] != "item1" {
		t.Fatalf("restart call = %+v", calls[2])
	}

	// Long-idle sessions are forgotten entirely.
	clock = clock.Add(time.Minute)
	r.sweep() // idle stop
	f.waitFor(t, 4)
	clock = clock.Add(11 * time.Minute)
	r.sweep() // purge
	r.mu.Lock()
	_, known := r.sessions[id]
	r.mu.Unlock()
	if known {
		t.Fatal("session should have been purged")
	}
}

func TestStopShareStopsOnlyThatShare(t *testing.T) {
	f := newFakeJellyfin(t)
	clock := time.Now()
	r := newTestReporter(f, ReporterConfig{IdleStop: time.Minute}, &clock)
	shareA, shareB := uuid.New(), uuid.New()
	a1, a2, b1 := uuid.New(), uuid.New(), uuid.New()

	r.Playing(Activity{SessionID: a1, ShareID: shareA, ItemID: "x"})
	r.Playing(Activity{SessionID: a2, ShareID: shareA, ItemID: "x"})
	r.Playing(Activity{SessionID: b1, ShareID: shareB, ItemID: "y"})
	f.waitFor(t, 3)

	r.StopShare(shareA)
	calls := f.waitFor(t, 5)
	stopped := map[string]bool{}
	for _, c := range calls[3:] {
		if c.path != "/Sessions/Playing/Stopped" {
			t.Fatalf("unexpected call %+v", c)
		}
		stopped[extractDeviceID(c.auth)] = true
	}
	if !stopped[a1.String()] || !stopped[a2.String()] || stopped[b1.String()] {
		t.Fatalf("stopped = %v", stopped)
	}
	if !r.Active(b1) {
		t.Fatal("share B session should still be active")
	}
}

func TestNilReporterIsNoop(t *testing.T) {
	var r *Reporter
	r.Playing(Activity{SessionID: uuid.New(), ItemID: "x"})
	r.Stop(uuid.New(), nil)
	r.StopShare(uuid.New())
	r.StopAll(time.Second)
	if r.Active(uuid.New()) {
		t.Fatal("nil reporter reported active")
	}
}

func TestStartFailureIsRetriedOnNextActivity(t *testing.T) {
	var fail = true
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		shouldFail := fail
		mu.Unlock()
		if shouldFail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	clock := time.Now()
	r := NewReporter(NewClient(srv.URL, "apikey"), ReporterConfig{IdleStop: time.Minute})
	r.now = func() time.Time { return clock }
	id := uuid.New()

	r.Playing(Activity{SessionID: id, ItemID: "item1"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(calls)
		mu.Unlock()
		if n == 1 && !r.Active(id) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if r.Active(id) {
		t.Fatal("session should not be active after a failed start")
	}

	mu.Lock()
	fail = false
	mu.Unlock()
	r.Playing(Activity{SessionID: id})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(calls)
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 || calls[1] != "/Sessions/Playing" {
		t.Fatalf("calls = %v", calls)
	}
}
