DROP INDEX IF EXISTS idx_teaching_sessions_ended_at;
DROP INDEX IF EXISTS idx_teaching_sessions_started_at;
DROP INDEX IF EXISTS idx_teaching_sessions_sub_batch;
ALTER TABLE teaching_sessions
    DROP COLUMN IF EXISTS sub_batch_id;

DROP TABLE IF EXISTS academic_sub_batch_memberships;
DROP TABLE IF EXISTS academic_sub_batches;

ALTER TABLE academic_group_memberships
    DROP CONSTRAINT IF EXISTS uq_academic_group_memberships_id_group;
DROP INDEX IF EXISTS idx_academic_group_memberships_active_group;

ALTER TABLE special_groups
    DROP COLUMN IF EXISTS closed_at;
ALTER TABLE academic_groups
    DROP COLUMN IF EXISTS closed_at;
