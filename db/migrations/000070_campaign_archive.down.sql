ALTER TABLE notifications
    DROP CONSTRAINT notifications_archived_status_check,
    DROP COLUMN archived_at;
