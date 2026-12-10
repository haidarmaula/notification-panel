DROP FUNCTION provision_kaiapps_identity(bigint,text,text,text,timestamptz);
DROP INDEX idx_kaiapps_inbox_owner;
DROP TRIGGER approve_kaiapps_staging_binding ON installation_bindings;
DROP FUNCTION approve_kaiapps_staging_binding();
DROP FUNCTION approve_kaiapps_staging_route(bigint,bigint);
DROP TABLE kaiapps_staging_push;
