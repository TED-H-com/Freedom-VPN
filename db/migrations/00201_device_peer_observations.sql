-- +goose Up
-- §15.2. One positive management observation per device, separate from grants.
CREATE TABLE device_peer_observations (
 device_id uuid PRIMARY KEY REFERENCES member_devices(id),
 last_connected_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE device_peer_observations;
