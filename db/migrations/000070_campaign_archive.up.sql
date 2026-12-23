ALTER TABLE notifications
    ADD COLUMN archived_at timestamptz,
    ADD CONSTRAINT notifications_archived_status_check CHECK (
        archived_at IS NULL OR status IN ('DRAFT', 'COMPLETED', 'FAILED', 'CANCELLED')
    );
