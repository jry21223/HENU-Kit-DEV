-- PostgreSQL refuses this rollback if QQ distributions exist, preserving their history.
ALTER TABLE notice_distributions
    DROP CONSTRAINT IF EXISTS notice_distributions_channel_check,
    ADD CONSTRAINT notice_distributions_channel_check
        CHECK (channel IN ('in_app', 'email'));
