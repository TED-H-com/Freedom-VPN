-- +goose Up
-- §5.1, AT07: desired and update generations belong to the stable node.
-- The applied acknowledgement belongs only to the installation that sent it.
DROP TRIGGER nodes_generations ON nodes;
CREATE TRIGGER nodes_generations BEFORE UPDATE ON nodes FOR EACH ROW
 EXECUTE FUNCTION monotonic_fields('desired_config_generation','update_generation');

-- +goose StatementBegin
CREATE FUNCTION guard_applied_generation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.applied_config_generation=0
    AND NEW.lifecycle_state='registered' AND NEW.provisioning_state='applying'
    AND OLD.current_incarnation_id<>NEW.current_incarnation_id
    AND EXISTS (SELECT FROM node_incarnations WHERE id=OLD.current_incarnation_id AND revoked_at IS NOT NULL)
    AND EXISTS (SELECT FROM node_incarnations i JOIN node_enrollments e ON e.incarnation_id=i.id
                WHERE i.node_id=NEW.id AND i.id=NEW.current_incarnation_id AND i.revoked_at IS NULL
                  AND e.state='consumed' AND e.consumed_at>=transaction_timestamp()) THEN
  RETURN NEW;
 END IF;
 RAISE EXCEPTION 'version regression: applied_config_generation' USING ERRCODE='23514';
END $$;
-- +goose StatementEnd
CREATE TRIGGER nodes_applied_generation BEFORE UPDATE ON nodes FOR EACH ROW
 WHEN (NEW.applied_config_generation < OLD.applied_config_generation)
 EXECUTE FUNCTION guard_applied_generation();

-- +goose Down
DROP TRIGGER nodes_applied_generation ON nodes;
DROP FUNCTION guard_applied_generation();
DROP TRIGGER nodes_generations ON nodes;
CREATE TRIGGER nodes_generations BEFORE UPDATE ON nodes FOR EACH ROW
 EXECUTE FUNCTION monotonic_fields('desired_config_generation','applied_config_generation','update_generation');
