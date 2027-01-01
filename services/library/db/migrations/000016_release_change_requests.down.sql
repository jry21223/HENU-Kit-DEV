DROP TRIGGER IF EXISTS library_release_change_request_audit_append_only ON library_release_change_request_audit_events;
DROP FUNCTION IF EXISTS library_complete_release_change_request(uuid, text, text);
DROP FUNCTION IF EXISTS library_claim_next_release_change_request();
DROP FUNCTION IF EXISTS library_claim_release_change_request(uuid);
DROP FUNCTION IF EXISTS library_release_change_request_audit_append_only();
DROP TABLE IF EXISTS library_release_change_request_audit_events;
DROP TABLE IF EXISTS library_release_change_requests;
