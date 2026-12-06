-- +goose Up
-- Runtime configuration written by the dashboard setup wizard. Values are
-- encrypted by the application with ENCRYPTION_KEY before they reach this
-- table, so a database dump does not expose GitHub App credentials.
CREATE TABLE settings (
  name       VARCHAR(64)  NOT NULL,
  value_enc  MEDIUMBLOB   NOT NULL,
  updated_at DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE settings;
