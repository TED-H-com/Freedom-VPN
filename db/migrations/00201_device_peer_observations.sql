-- +goose Up
-- §15.2. One positive management observation per device, separate from grants.
CREATE TABLE device_peer_observations (
 device_id uuid PRIMARY KEY REFERENCES member_devices(id),
 last_connected_at timestamptz NOT NULL
);

COMMENT ON TABLE device_peer_observations IS 'Project Spec §15.2. Last verified positive NetBird management observation per member device, independent of authorization and metering.';

-- +goose Down
DROP TABLE device_peer_observations;
