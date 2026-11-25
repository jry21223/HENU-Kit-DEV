DROP INDEX IF EXISTS account_portfolio_notifications_source_event_unique_idx;

ALTER TABLE account_portfolio_notifications
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_action_href_safe,
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_source_event_id_length,
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_source_service_format,
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_source_pair_check;

ALTER TABLE account_portfolio_notifications
    DROP COLUMN IF EXISTS action_href,
    DROP COLUMN IF EXISTS source_event_id,
    DROP COLUMN IF EXISTS source_service;

-- ApplyMigrations records this version outside the business tables. A manual
-- rollback must clear the record so this additive notification boundary can be
-- reconciled safely on the next service start.
DO $$
BEGIN
    IF to_regclass('account_portfolio_schema_migrations') IS NOT NULL THEN
        DELETE FROM account_portfolio_schema_migrations
        WHERE version = '000009_service_notifications';
    END IF;
END $$;
