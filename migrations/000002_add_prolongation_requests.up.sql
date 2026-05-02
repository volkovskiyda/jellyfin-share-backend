-- Prolongation requests: visitors of expired share links can request a +1 day extension
-- which an admin then applies (or declines) from the dashboard.

CREATE TABLE prolongation_requests (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    share_id UUID NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
    requested_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    requested_minutes INTEGER NOT NULL DEFAULT 1440,
    requester_ip_hash VARCHAR(64),
    applied_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_prolongation_requests_share_id ON prolongation_requests(share_id);
CREATE INDEX idx_prolongation_requests_applied_at ON prolongation_requests(applied_at);

-- At most one pending request per share
CREATE UNIQUE INDEX idx_prolongation_requests_one_pending
    ON prolongation_requests(share_id)
    WHERE applied_at IS NULL;
