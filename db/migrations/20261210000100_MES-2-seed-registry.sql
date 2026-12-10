-- +goose Up
-- The event-type registry and the system actor are reference data: they live
-- in migrations, not in application start-up code.
INSERT INTO event (id, name, created_by)
SELECT 'et_' || name, name, 'system'
FROM unnest(ARRAY[
    'job_created', 'tool_ready', 'job_started', 'cycle_start', 'cycle_completed',
    'inspection_passed', 'inspection_failed', 'job_blocked', 'job_unblocked',
    'job_hold', 'job_completed', 'shift_handoff', 'maintenance_ping',
    'sensor_glitch', 'material_lot_scan'
]) AS name
ON CONFLICT (name) DO NOTHING;

INSERT INTO actor (id, source_id, username, created_by)
VALUES ('actor_admin', 'admin', 'admin', 'system')
ON CONFLICT (source_id) DO NOTHING;
