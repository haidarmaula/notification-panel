ALTER TABLE notifications
    DROP CONSTRAINT notifications_image_bytes_check,
    ADD CONSTRAINT notifications_image_bytes_check
        CHECK (image_bytes IS NULL OR octet_length(image_bytes) BETWEEN 1 AND 1048576);
