/* instance wide settings that can be changed at runtime by administrators.
    every row holds the JSON value of a single setting; settings without a row use their built-in default. */
CREATE TABLE IF NOT EXISTS instance_settings (
    "key" TEXT PRIMARY KEY,
    "value" JSONB NOT NULL,
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT now()
);
