package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/models"
)

// ErrProlongationRequestAlreadyApplied is returned when an Apply is attempted
// against a request that already has applied_at set.
var ErrProlongationRequestAlreadyApplied = errors.New("prolongation request already applied")

func (db *DB) CreateProlongationRequest(ctx context.Context, shareID uuid.UUID, requestedMinutes int, ipHash *string) (*models.ProlongationRequest, error) {
	var ipHashArg sql.NullString
	if ipHash != nil && *ipHash != "" {
		ipHashArg = sql.NullString{String: *ipHash, Valid: true}
	}

	var req models.ProlongationRequest
	query := `
		INSERT INTO prolongation_requests (share_id, requested_minutes, requester_ip_hash)
		VALUES ($1, $2, $3)
		RETURNING id, share_id, requested_at, requested_minutes, requester_ip_hash, applied_at`

	err := db.GetContext(ctx, &req, query, shareID, requestedMinutes, ipHashArg)
	if err != nil {
		return nil, fmt.Errorf("failed to create prolongation request: %w", err)
	}
	return &req, nil
}

func (db *DB) GetPendingProlongationRequest(ctx context.Context, shareID uuid.UUID) (*models.ProlongationRequest, error) {
	var req models.ProlongationRequest
	query := `
		SELECT id, share_id, requested_at, requested_minutes, requester_ip_hash, applied_at
		FROM prolongation_requests
		WHERE share_id = $1 AND applied_at IS NULL
		LIMIT 1`

	err := db.GetContext(ctx, &req, query, shareID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get pending prolongation request: %w", err)
	}
	return &req, nil
}

func (db *DB) GetProlongationRequestByID(ctx context.Context, id uuid.UUID) (*models.ProlongationRequest, error) {
	var req models.ProlongationRequest
	query := `
		SELECT id, share_id, requested_at, requested_minutes, requester_ip_hash, applied_at
		FROM prolongation_requests
		WHERE id = $1`

	err := db.GetContext(ctx, &req, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get prolongation request: %w", err)
	}
	return &req, nil
}

func (db *DB) ListProlongationRequests(ctx context.Context, includeApplied bool) ([]models.ProlongationRequestWithShare, error) {
	var rows []models.ProlongationRequestWithShare
	query := `
		SELECT pr.id, pr.share_id, pr.requested_at, pr.requested_minutes,
		       pr.requester_ip_hash, pr.applied_at,
		       s.title AS share_title, s.public_token AS share_public_token
		FROM prolongation_requests pr
		JOIN shares s ON s.id = pr.share_id
		WHERE ($1 OR pr.applied_at IS NULL)
		ORDER BY pr.requested_at DESC`

	err := db.SelectContext(ctx, &rows, query, includeApplied)
	if err != nil {
		return nil, fmt.Errorf("failed to list prolongation requests: %w", err)
	}
	return rows, nil
}

func (db *DB) DeleteProlongationRequest(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM prolongation_requests WHERE id = $1`
	result, err := db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete prolongation request: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ApplyProlongationRequest atomically extends the associated share by the
// requested minutes (clamped to "now" so already-expired shares end up valid)
// and marks the request applied. Returns ErrProlongationRequestAlreadyApplied
// if the request was already applied, sql.ErrNoRows if it does not exist.
func (db *DB) ApplyProlongationRequest(ctx context.Context, id uuid.UUID) (*models.ProlongationRequest, error) {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback()

	var req models.ProlongationRequest
	err = tx.GetContext(ctx, &req, `
		SELECT id, share_id, requested_at, requested_minutes, requester_ip_hash, applied_at
		FROM prolongation_requests
		WHERE id = $1
		FOR UPDATE`, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, sql.ErrNoRows
		}
		return nil, fmt.Errorf("failed to lock prolongation request: %w", err)
	}

	if req.AppliedAt.Valid {
		return nil, ErrProlongationRequestAlreadyApplied
	}

	// Extend the share, clamping to NOW() so already-expired shares end valid.
	_, err = tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE shares SET expires_at = GREATEST(expires_at, NOW()) + INTERVAL '%d minutes' WHERE id = $1`,
		req.RequestedMinutes,
	), req.ShareID)
	if err != nil {
		return nil, fmt.Errorf("failed to extend share: %w", err)
	}

	err = tx.GetContext(ctx, &req, `
		UPDATE prolongation_requests SET applied_at = NOW()
		WHERE id = $1
		RETURNING id, share_id, requested_at, requested_minutes, requester_ip_hash, applied_at`, id)
	if err != nil {
		return nil, fmt.Errorf("failed to mark prolongation request applied: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit tx: %w", err)
	}
	return &req, nil
}

// ProlongShare extends a share's expires_at by `minutes`, clamping to NOW()
// so already-expired shares end with a valid future expiry. Used by the
// admin direct-prolong endpoint (no associated request row).
func (db *DB) ProlongShare(ctx context.Context, shareID uuid.UUID, minutes int) error {
	query := fmt.Sprintf(
		`UPDATE shares SET expires_at = GREATEST(expires_at, NOW()) + INTERVAL '%d minutes' WHERE id = $1`,
		minutes,
	)
	result, err := db.ExecContext(ctx, query, shareID)
	if err != nil {
		return fmt.Errorf("failed to prolong share: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}
