-- Migration 017 moved tasks out of the old columns and deleted them. That
-- cannot be undone safely: the boards keep the development workflow, and
-- each moved task's activity records where it came from
-- (reason "workflow_migrated").
SELECT 1;
