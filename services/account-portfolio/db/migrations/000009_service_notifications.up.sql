ALTER TABLE account_portfolio_notifications
    ADD COLUMN IF NOT EXISTS source_service TEXT,
    ADD COLUMN IF NOT EXISTS source_event_id TEXT,
    ADD COLUMN IF NOT EXISTS action_href TEXT;

ALTER TABLE account_portfolio_notifications
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_source_pair_check;
ALTER TABLE account_portfolio_notifications
    ADD CONSTRAINT account_portfolio_notifications_source_pair_check CHECK (
        (source_service IS NULL) = (source_event_id IS NULL)
    );

ALTER TABLE account_portfolio_notifications
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_source_service_format;
ALTER TABLE account_portfolio_notifications
    ADD CONSTRAINT account_portfolio_notifications_source_service_format CHECK (
        source_service IS NULL OR source_service ~ '^[a-z][a-z0-9_-]{1,63}$'
    );

ALTER TABLE account_portfolio_notifications
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_source_event_id_length;
ALTER TABLE account_portfolio_notifications
    ADD CONSTRAINT account_portfolio_notifications_source_event_id_length CHECK (
        source_event_id IS NULL OR char_length(source_event_id) BETWEEN 1 AND 200
    );

ALTER TABLE account_portfolio_notifications
    DROP CONSTRAINT IF EXISTS account_portfolio_notifications_action_href_safe;
ALTER TABLE account_portfolio_notifications
    ADD CONSTRAINT account_portfolio_notifications_action_href_safe CHECK (
        action_href IS NULL OR (
            char_length(action_href) BETWEEN 1 AND 512
            AND left(action_href, 1) = '/'
            AND left(action_href, 2) <> '//'
            AND strpos(action_href, chr(92)) = 0
            AND action_href !~ ('[' || chr(1) || '-' || chr(31) || chr(127) || ']')
        )
    );

CREATE UNIQUE INDEX IF NOT EXISTS account_portfolio_notifications_source_event_unique_idx
    ON account_portfolio_notifications (source_service, source_event_id)
    WHERE source_service IS NOT NULL AND source_event_id IS NOT NULL;
