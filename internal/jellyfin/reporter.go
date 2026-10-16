package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// ClientName and ClientVersion identify the share backend to Jellyfin in
	// the MediaBrowser Authorization header of every session report.
	ClientName    = "Jellyfin Share"
	ClientVersion = "1.1"

	ticksPerSecond = int64(10_000_000)

	defaultProgressInterval = 10 * time.Second
	defaultSweepInterval    = 30 * time.Second
	reportTimeout           = 10 * time.Second
)

// ReporterConfig controls how share playback is mirrored into Jellyfin's
// session list.
type ReporterConfig struct {
	// Username / Password of a dedicated Jellyfin user. When set, every share
	// session logs in as that user (one token per viewer, DeviceId = session
	// UUID) so dashboards attribute the stream to it. When empty, reports are
	// sent with the API key and Jellyfin lists the session without a user.
	Username string
	Password string

	// ForwardViewerIP sends the viewer's address in X-Forwarded-For so
	// Jellyfin records it as the session's remote endpoint. Jellyfin only
	// honours the header from addresses listed in its KnownProxies.
	ForwardViewerIP bool

	// IdleStop is how long a session may go without any activity before the
	// reporter sends PlaybackStopped on its behalf. Later activity reports a
	// fresh PlaybackStart.
	IdleStop time.Duration

	// ProgressInterval throttles PlaybackProgress reports per session.
	// Zero selects the default of 10 s.
	ProgressInterval time.Duration

	// SweepInterval is how often idle sessions are checked. Zero selects 30 s.
	SweepInterval time.Duration
}

// Activity describes one observation of a share session: a playlist or
// segment fetch, or an explicit heartbeat. Only SessionID is required;
// fields left empty keep their previously known value.
type Activity struct {
	SessionID  uuid.UUID
	ShareID    uuid.UUID
	ShareToken string
	// ItemID is the Jellyfin item being played. Needed for the first report
	// of a session; later activities may omit it.
	ItemID    string
	UserAgent string
	ViewerIP  string
	// PositionSeconds / IsPaused come from the player heartbeat. Segment
	// fetches do not know either and leave them nil.
	PositionSeconds *int64
	IsPaused        *bool
}

// Reporter mirrors share playback into Jellyfin sessions by calling the
// /Sessions/Playing* endpoints, the same way a regular Jellyfin client does.
// All methods are safe to call from HTTP handlers: they never block on
// Jellyfin and never return errors to the caller; failures are logged.
// A nil *Reporter is a valid no-op.
type Reporter struct {
	client *Client
	cfg    ReporterConfig
	now    func() time.Time

	mu       sync.Mutex
	sessions map[uuid.UUID]*reportedSession
}

type reportedSession struct {
	// ioMu serialises HTTP calls for this session so a Progress can never
	// overtake its Start, or a Start arrive after its Stop.
	ioMu sync.Mutex

	id         uuid.UUID
	shareID    uuid.UUID
	shareToken string
	userAgent  string
	deviceName string
	itemID     string
	viewerIP   string

	positionTicks int64
	isPaused      bool

	// playing is true while Jellyfin has been told the session is active.
	playing  bool
	lastSeen time.Time
	lastSent time.Time

	// token is the per-session user access token (user mode only).
	token       string
	loginFailed bool
}

type sessionSnapshot struct {
	id            uuid.UUID
	deviceName    string
	itemID        string
	viewerIP      string
	positionTicks int64
	isPaused      bool
}

func NewReporter(client *Client, cfg ReporterConfig) *Reporter {
	if cfg.ProgressInterval <= 0 {
		cfg.ProgressInterval = defaultProgressInterval
	}
	if cfg.SweepInterval <= 0 {
		cfg.SweepInterval = defaultSweepInterval
	}
	return &Reporter{
		client:   client,
		cfg:      cfg,
		now:      time.Now,
		sessions: make(map[uuid.UUID]*reportedSession),
	}
}

// Playing records activity for a session. The first call with a known item
// sends PlaybackStart; subsequent calls send PlaybackProgress at most every
// ProgressInterval, or immediately when the paused state changes.
func (r *Reporter) Playing(a Activity) {
	if r == nil {
		return
	}

	r.mu.Lock()
	s, ok := r.sessions[a.SessionID]
	if !ok {
		s = &reportedSession{id: a.SessionID}
		r.sessions[a.SessionID] = s
	}
	if a.ShareID != uuid.Nil {
		s.shareID = a.ShareID
	}
	if a.ItemID != "" {
		s.itemID = a.ItemID
	}
	if a.ViewerIP != "" {
		s.viewerIP = a.ViewerIP
	}
	if a.UserAgent != "" {
		s.userAgent = a.UserAgent
	}
	if a.ShareToken != "" {
		s.shareToken = a.ShareToken
	}
	if a.PositionSeconds != nil && *a.PositionSeconds >= 0 {
		s.positionTicks = *a.PositionSeconds * ticksPerSecond
	}
	pauseChanged := false
	if a.IsPaused != nil && *a.IsPaused != s.isPaused {
		s.isPaused = *a.IsPaused
		pauseChanged = true
	}
	now := r.now()
	s.lastSeen = now

	var start bool
	switch {
	case !s.playing:
		if s.itemID == "" {
			// Nothing to report yet; wait for an activity that names the item.
			r.mu.Unlock()
			return
		}
		// The device name is fixed for the lifetime of a Jellyfin session,
		// so derive it from the best information known at start time.
		s.deviceName = deviceName(s.userAgent, s.shareToken, s.id)
		s.playing = true
		s.lastSent = now
		start = true
	case pauseChanged || now.Sub(s.lastSent) >= r.cfg.ProgressInterval:
		s.lastSent = now
	default:
		r.mu.Unlock()
		return
	}
	snap := s.snapshot()
	r.mu.Unlock()

	go r.send(s, snap, start)
}

// Stop sends PlaybackStopped for a session that has finished for good and
// forgets it. position, when non-nil, is the final player position.
func (r *Reporter) Stop(sessionID uuid.UUID, positionSeconds *int64) {
	if r == nil {
		return
	}

	r.mu.Lock()
	s, ok := r.sessions[sessionID]
	if !ok {
		r.mu.Unlock()
		return
	}
	delete(r.sessions, sessionID)
	if positionSeconds != nil && *positionSeconds >= 0 {
		s.positionTicks = *positionSeconds * ticksPerSecond
	}
	needStop := s.playing || s.token != ""
	s.playing = false
	snap := s.snapshot()
	r.mu.Unlock()

	if needStop {
		go r.sendStop(s, snap)
	}
}

// StopShare stops every session that belongs to a share (used on revoke).
func (r *Reporter) StopShare(shareID uuid.UUID) {
	if r == nil {
		return
	}

	r.mu.Lock()
	var ids []uuid.UUID
	for id, s := range r.sessions {
		if s.shareID == shareID {
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()

	for _, id := range ids {
		r.Stop(id, nil)
	}
}

// StopAll stops every known session and waits up to timeout for the reports
// to go out. Used on shutdown so Jellyfin is not left with ghost sessions.
func (r *Reporter) StopAll(timeout time.Duration) {
	if r == nil {
		return
	}

	r.mu.Lock()
	all := make([]*reportedSession, 0, len(r.sessions))
	for _, s := range r.sessions {
		all = append(all, s)
	}
	r.sessions = make(map[uuid.UUID]*reportedSession)
	r.mu.Unlock()

	var wg sync.WaitGroup
	for _, s := range all {
		r.mu.Lock()
		needStop := s.playing || s.token != ""
		s.playing = false
		snap := s.snapshot()
		r.mu.Unlock()
		if !needStop {
			continue
		}
		wg.Add(1)
		go func(s *reportedSession, snap sessionSnapshot) {
			defer wg.Done()
			r.sendStop(s, snap)
		}(s, snap)
	}

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		slog.Warn("timed out stopping jellyfin sessions on shutdown")
	}
}

// Run sweeps idle sessions until ctx is cancelled.
func (r *Reporter) Run(ctx context.Context) {
	if r == nil {
		return
	}
	ticker := time.NewTicker(r.cfg.SweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.sweep()
		}
	}
}

// sweep sends PlaybackStopped for sessions silent longer than IdleStop and
// forgets sessions that have been silent much longer than that. A stopped
// but remembered session starts again on its next activity.
func (r *Reporter) sweep() {
	now := r.now()
	purgeAfter := r.cfg.IdleStop + 10*time.Minute

	type pending struct {
		s    *reportedSession
		snap sessionSnapshot
	}
	var stops []pending

	r.mu.Lock()
	for id, s := range r.sessions {
		idle := now.Sub(s.lastSeen)
		switch {
		case s.playing && idle >= r.cfg.IdleStop:
			s.playing = false
			stops = append(stops, pending{s, s.snapshot()})
		case !s.playing && idle >= purgeAfter:
			delete(r.sessions, id)
			if s.token != "" {
				stops = append(stops, pending{s, s.snapshot()})
			}
		}
	}
	r.mu.Unlock()

	for _, p := range stops {
		go r.sendStop(p.s, p.snap)
	}
}

// Active reports whether Jellyfin currently considers the session playing.
func (r *Reporter) Active(sessionID uuid.UUID) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[sessionID]
	return ok && s.playing
}

func (s *reportedSession) snapshot() sessionSnapshot {
	return sessionSnapshot{
		id:            s.id,
		deviceName:    s.deviceName,
		itemID:        s.itemID,
		viewerIP:      s.viewerIP,
		positionTicks: s.positionTicks,
		isPaused:      s.isPaused,
	}
}

func deviceName(userAgent, shareToken string, sessionID uuid.UUID) string {
	suffix := shareToken
	if suffix == "" {
		suffix = sessionID.String()
	}
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return sanitizeHeaderValue(fmt.Sprintf("%s (%s)", DescribeUserAgent(userAgent), suffix))
}

// ---------------------------------------------------------------------------
// HTTP
// ---------------------------------------------------------------------------

type playbackInfo struct {
	ItemID        string `json:"ItemId"`
	MediaSourceID string `json:"MediaSourceId"`
	PlaySessionID string `json:"PlaySessionId"`
	PositionTicks int64  `json:"PositionTicks"`
	IsPaused      bool   `json:"IsPaused"`
	IsMuted       bool   `json:"IsMuted"`
	CanSeek       bool   `json:"CanSeek"`
	PlayMethod    string `json:"PlayMethod,omitempty"`
}

func (snap sessionSnapshot) body() playbackInfo {
	return playbackInfo{
		ItemID:        snap.itemID,
		MediaSourceID: snap.itemID,
		PlaySessionID: snap.id.String(),
		PositionTicks: snap.positionTicks,
		IsPaused:      snap.isPaused,
		CanSeek:       true,
		// Every share stream is an ffmpeg job on Jellyfin's side (a remux at
		// worst), so it is always a Transcode. Jellyfin validates the claim
		// against the transcoding job registered for PlaySessionId and
		// downgrades it to DirectPlay when none exists yet, which is why the
		// first report must come after the variant playlist started the job.
		// Claiming anything but Transcode makes Jellyfin drop the
		// TranscodingInfo on every progress report.
		PlayMethod: "Transcode",
	}
}

func (r *Reporter) send(s *reportedSession, snap sessionSnapshot, start bool) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()

	path := "/Sessions/Playing/Progress"
	if start {
		path = "/Sessions/Playing"
		r.ensureToken(ctx, s, snap)
	}

	if err := r.post(ctx, s, snap, path, snap.body()); err != nil {
		slog.Warn("jellyfin session report failed", "sessionID", snap.id, "path", path, "err", err)
		if start {
			// Let the next activity retry the start.
			r.mu.Lock()
			s.playing = false
			r.mu.Unlock()
		}
		return
	}
	if start {
		slog.Info("reported playback start to jellyfin", "sessionID", snap.id, "itemID", snap.itemID, "device", snap.deviceName, "user", r.identity())
	}
}

func (r *Reporter) sendStop(s *reportedSession, snap sessionSnapshot) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()

	if err := r.post(ctx, s, snap, "/Sessions/Playing/Stopped", snap.body()); err != nil {
		slog.Warn("jellyfin session stop failed", "sessionID", snap.id, "err", err)
	} else {
		slog.Info("reported playback stop to jellyfin", "sessionID", snap.id)
	}

	if s.token != "" {
		if err := r.post(ctx, s, snap, "/Sessions/Logout", nil); err != nil {
			slog.Warn("jellyfin logout failed", "sessionID", snap.id, "err", err)
		}
		r.mu.Lock()
		s.token = ""
		r.mu.Unlock()
	}
}

func (r *Reporter) identity() string {
	if r.cfg.Username != "" {
		return r.cfg.Username
	}
	return "api-key"
}

func (r *Reporter) userMode() bool {
	return r.cfg.Username != "" && r.cfg.Password != ""
}

// ensureToken logs the dedicated user in for this session (user mode). On
// failure the session falls back to the API key and is not retried.
func (r *Reporter) ensureToken(ctx context.Context, s *reportedSession, snap sessionSnapshot) {
	if !r.userMode() || s.token != "" || s.loginFailed {
		return
	}

	token, err := r.authenticate(ctx, snap)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		s.loginFailed = true
		slog.Warn("jellyfin login for session reporting failed, falling back to api key", "sessionID", snap.id, "user", r.cfg.Username, "err", err)
		return
	}
	s.token = token
}

type authenticateResponse struct {
	AccessToken string `json:"AccessToken"`
}

func (r *Reporter) authenticate(ctx context.Context, snap sessionSnapshot) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"Username": r.cfg.Username,
		"Pw":       r.cfg.Password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.client.baseURL+"/Users/AuthenticateByName", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", r.authHeader(snap, ""))
	r.forwardIP(req, snap)

	resp, err := r.client.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("status %d: %s", resp.StatusCode, bytes.TrimSpace(body))
	}

	var ar authenticateResponse
	if err := json.NewDecoder(resp.Body).Decode(&ar); err != nil {
		return "", fmt.Errorf("decode: %w", err)
	}
	if ar.AccessToken == "" {
		return "", fmt.Errorf("empty access token")
	}
	return ar.AccessToken, nil
}

func (r *Reporter) post(ctx context.Context, s *reportedSession, snap sessionSnapshot, path string, body any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.client.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	r.mu.Lock()
	token := s.token
	r.mu.Unlock()
	if token == "" {
		token = r.client.apiKey
	}
	req.Header.Set("Authorization", r.authHeader(snap, token))
	r.forwardIP(req, snap)

	resp, err := r.client.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func (r *Reporter) authHeader(snap sessionSnapshot, token string) string {
	h := fmt.Sprintf(`MediaBrowser Client="%s", Device="%s", DeviceId="%s", Version="%s"`,
		ClientName, snap.deviceName, snap.id.String(), ClientVersion)
	if token != "" {
		h += fmt.Sprintf(`, Token="%s"`, token)
	}
	return h
}

func (r *Reporter) forwardIP(req *http.Request, snap sessionSnapshot) {
	if r.cfg.ForwardViewerIP && snap.viewerIP != "" {
		req.Header.Set("X-Forwarded-For", snap.viewerIP)
	}
}
