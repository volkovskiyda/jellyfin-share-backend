-- Remember which Jellyfin item a share session plays. Movie/episode shares
-- play the share's own item; season/series shares play the chosen episode,
-- which until now was only known from the stream URL.
ALTER TABLE share_sessions ADD COLUMN jellyfin_item_id VARCHAR(64);
