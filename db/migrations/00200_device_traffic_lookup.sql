-- +goose Up
-- §15.4. One indexed lookup per device, without scanning idle intervals.
CREATE INDEX usage_samples_device_traffic_idx ON usage_samples(device_id, interval_end DESC, id DESC)
 INCLUDE (event_id) WHERE upload_bytes > 0 OR download_bytes > 0;

-- +goose Down
DROP INDEX usage_samples_device_traffic_idx;
