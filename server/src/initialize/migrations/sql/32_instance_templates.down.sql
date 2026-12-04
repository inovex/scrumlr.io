-- Every template must have a creator again, so all instance templates (seeded and created by
-- administrators) are removed together with their columns.
DELETE FROM board_templates WHERE creator IS NULL;

ALTER TABLE board_templates ALTER COLUMN creator SET NOT NULL;
