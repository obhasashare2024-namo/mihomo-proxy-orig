ALTER TABLE nodes ADD COLUMN source_subscription_id TEXT REFERENCES subscriptions(id);
