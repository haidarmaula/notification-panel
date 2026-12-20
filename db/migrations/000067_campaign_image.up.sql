ALTER TABLE notifications ADD COLUMN image_bytes bytea
    CHECK (image_bytes IS NULL OR octet_length(image_bytes) BETWEEN 1 AND 262144);
