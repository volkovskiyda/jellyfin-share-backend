package models

import (
	"database/sql"
	"testing"
	"time"
)

func TestShareIsExpired(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name      string
		expiresAt time.Time
		want      bool
	}{
		{"future expiry", now.Add(1 * time.Hour), false},
		{"past expiry", now.Add(-1 * time.Hour), true},
		{"just expired", now.Add(-1 * time.Second), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Share{ExpiresAt: c.expiresAt}
			if got := s.IsExpired(); got != c.want {
				t.Errorf("IsExpired() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestShareIsRevoked(t *testing.T) {
	cases := []struct {
		name      string
		revokedAt sql.NullTime
		want      bool
	}{
		{"not revoked", sql.NullTime{Valid: false}, false},
		{"revoked", sql.NullTime{Valid: true, Time: time.Now()}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Share{RevokedAt: c.revokedAt}
			if got := s.IsRevoked(); got != c.want {
				t.Errorf("IsRevoked() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestShareIsValid(t *testing.T) {
	future := time.Now().Add(1 * time.Hour)
	past := time.Now().Add(-1 * time.Hour)
	revoked := sql.NullTime{Valid: true, Time: time.Now()}

	cases := []struct {
		name string
		s    Share
		want bool
	}{
		{"active", Share{ExpiresAt: future}, true},
		{"expired", Share{ExpiresAt: past}, false},
		{"revoked", Share{ExpiresAt: future, RevokedAt: revoked}, false},
		{"expired and revoked", Share{ExpiresAt: past, RevokedAt: revoked}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.s.IsValid(); got != c.want {
				t.Errorf("IsValid() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestShareRequiresPassword(t *testing.T) {
	cases := []struct {
		name string
		hash sql.NullString
		want bool
	}{
		{"no hash", sql.NullString{Valid: false}, false},
		{"empty hash", sql.NullString{Valid: true, String: ""}, false},
		{"set hash", sql.NullString{Valid: true, String: "bcrypt-hash"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Share{PasswordHash: c.hash}
			if got := s.RequiresPassword(); got != c.want {
				t.Errorf("RequiresPassword() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestShareCanStartNewPlay(t *testing.T) {
	future := time.Now().Add(1 * time.Hour)
	past := time.Now().Add(-1 * time.Hour)
	maxPlays := sql.NullInt64{Valid: true, Int64: 5}
	maxConcurrent := sql.NullInt64{Valid: true, Int64: 2}

	cases := []struct {
		name string
		s    Share
		want bool
	}{
		{"unlimited active", Share{ExpiresAt: future}, true},
		{"expired", Share{ExpiresAt: past}, false},
		{"under play limit", Share{ExpiresAt: future, MaxTotalPlays: maxPlays, TotalPlays: 4}, true},
		{"at play limit", Share{ExpiresAt: future, MaxTotalPlays: maxPlays, TotalPlays: 5}, false},
		{"over play limit", Share{ExpiresAt: future, MaxTotalPlays: maxPlays, TotalPlays: 6}, false},
		{"under concurrent limit", Share{ExpiresAt: future, MaxConcurrentViewers: maxConcurrent, CurrentConcurrentViewers: 1}, true},
		{"at concurrent limit", Share{ExpiresAt: future, MaxConcurrentViewers: maxConcurrent, CurrentConcurrentViewers: 2}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.s.CanStartNewPlay(); got != c.want {
				t.Errorf("CanStartNewPlay() = %v, want %v", got, c.want)
			}
		})
	}
}
