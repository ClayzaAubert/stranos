-- +goose Up
CREATE TABLE users (
  id             CHAR(26)        NOT NULL,
  github_user_id BIGINT UNSIGNED NOT NULL,
  login          VARCHAR(100)    NOT NULL,
  name           VARCHAR(255)    NULL,
  email          VARCHAR(255)    NULL,
  avatar_url     VARCHAR(500)    NULL,
  role           ENUM('admin','member') NOT NULL DEFAULT 'member',
  created_at     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  last_login_at  DATETIME(3)     NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_users_github (github_user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE sessions (
  token_hash         BINARY(32)     NOT NULL,
  user_id            CHAR(26)       NOT NULL,
  gh_access_enc      VARBINARY(2048) NULL,
  gh_refresh_enc     VARBINARY(2048) NULL,
  gh_expires_at      DATETIME(3)    NULL,
  csrf_token         CHAR(43)       NOT NULL,
  user_agent         VARCHAR(255)   NULL,
  ip                 VARCHAR(45)    NULL,
  created_at         DATETIME(3)    NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  last_seen_at       DATETIME(3)    NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  expires_at         DATETIME(3)    NOT NULL,
  PRIMARY KEY (token_hash),
  KEY ix_sessions_user (user_id),
  KEY ix_sessions_expires (expires_at),
  CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE installations (
  id                      CHAR(26)        NOT NULL,
  github_installation_id  BIGINT UNSIGNED NOT NULL,
  account_id              BIGINT UNSIGNED NOT NULL,
  account_login           VARCHAR(100)    NOT NULL,
  account_type            ENUM('User','Organization') NOT NULL,
  repository_selection    ENUM('all','selected') NOT NULL DEFAULT 'selected',
  suspended_at            DATETIME(3)     NULL,
  created_at              DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_installations_gh (github_installation_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE user_installations (
  user_id         CHAR(26) NOT NULL,
  installation_id CHAR(26) NOT NULL,
  PRIMARY KEY (user_id, installation_id),
  CONSTRAINT fk_ui_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  CONSTRAINT fk_ui_inst FOREIGN KEY (installation_id) REFERENCES installations(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE projects (
  id                CHAR(26)        NOT NULL,
  owner_user_id     CHAR(26)        NOT NULL,
  installation_id   CHAR(26)        NOT NULL,
  name              VARCHAR(100)    NOT NULL,
  slug              VARCHAR(40)     NOT NULL,
  repo_id           BIGINT UNSIGNED NOT NULL,
  repo_full_name    VARCHAR(200)    NOT NULL,
  repo_private      TINYINT(1)      NOT NULL DEFAULT 0,
  default_branch    VARCHAR(255)    NOT NULL,
  production_branch VARCHAR(255)    NOT NULL,
  framework         ENUM('nextjs','nuxt','static','go') NOT NULL,
  runtime_kind      ENUM('node','binary','static') NOT NULL,
  build_config      JSON            NULL,
  port              INT UNSIGNED    NULL,
  auto_promote      TINYINT(1)      NOT NULL DEFAULT 1,
  status            ENUM('provisioning','pending_merge','active','paused','error','deleting') NOT NULL DEFAULT 'provisioning',
  active_release_id CHAR(26)        NULL,
  workflow_sha      VARCHAR(64)     NULL,
  created_at        DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at        DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_projects_slug (slug),
  UNIQUE KEY uq_projects_port (port),
  UNIQUE KEY uq_projects_repo (repo_id),
  KEY ix_projects_owner (owner_user_id),
  CONSTRAINT fk_projects_owner FOREIGN KEY (owner_user_id) REFERENCES users(id),
  CONSTRAINT fk_projects_inst  FOREIGN KEY (installation_id) REFERENCES installations(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE releases (
  id              CHAR(26)        NOT NULL,
  project_id      CHAR(26)        NOT NULL,
  number          INT UNSIGNED    NOT NULL,
  gh_run_id       BIGINT UNSIGNED NOT NULL,
  gh_run_attempt  INT UNSIGNED    NOT NULL DEFAULT 1,
  gh_run_url      VARCHAR(500)    NULL,
  commit_sha      CHAR(40)        NOT NULL,
  commit_message  VARCHAR(500)    NULL,
  commit_author   VARCHAR(255)    NULL,
  ref             VARCHAR(255)    NOT NULL,
  status          ENUM('queued','building','uploading','deploying','ready','failed','canceled') NOT NULL DEFAULT 'queued',
  failure_stage   ENUM('build','upload','validate','deploy') NULL,
  failure_reason  VARCHAR(1000)   NULL,
  artifact_size   BIGINT UNSIGNED NULL,
  artifact_sha256 CHAR(64)        NULL,
  manifest        JSON            NULL,
  purged_at       DATETIME(3)     NULL,
  created_at      DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  started_at      DATETIME(3)     NULL,
  finished_at     DATETIME(3)     NULL,
  activated_at    DATETIME(3)     NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_releases_number (project_id, number),
  UNIQUE KEY uq_releases_run (project_id, gh_run_id, gh_run_attempt),
  KEY ix_releases_project_created (project_id, created_at),
  CONSTRAINT fk_releases_project FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE projects
  ADD CONSTRAINT fk_projects_active FOREIGN KEY (active_release_id) REFERENCES releases(id) ON DELETE SET NULL;

CREATE TABLE deploy_events (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  release_id  CHAR(26)        NOT NULL,
  stage       VARCHAR(32)     NOT NULL,
  level       ENUM('info','warn','error') NOT NULL DEFAULT 'info',
  message     VARCHAR(1000)   NOT NULL,
  meta        JSON            NULL,
  created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY ix_events_release (release_id, id),
  CONSTRAINT fk_events_release FOREIGN KEY (release_id) REFERENCES releases(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE env_vars (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  project_id CHAR(26)        NOT NULL,
  key_name   VARCHAR(255)    NOT NULL,
  value_enc  VARBINARY(8192) NOT NULL,
  target     ENUM('runtime','build') NOT NULL DEFAULT 'runtime',
  updated_at DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_env (project_id, key_name, target),
  CONSTRAINT fk_env_project FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE domains (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  project_id  CHAR(26)        NOT NULL,
  host        VARCHAR(255)    NOT NULL,
  kind        ENUM('auto','custom') NOT NULL DEFAULT 'auto',
  verified_at DATETIME(3)     NULL,
  created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_domains_host (host),
  KEY ix_domains_project (project_id),
  CONSTRAINT fk_domains_project FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE webhook_deliveries (
  delivery_id  CHAR(36)     NOT NULL,
  event        VARCHAR(64)  NOT NULL,
  received_at  DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  processed_at DATETIME(3)  NULL,
  PRIMARY KEY (delivery_id),
  KEY ix_wh_received (received_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE audit_log (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id    CHAR(26)        NULL,
  project_id CHAR(26)        NULL,
  action     VARCHAR(64)     NOT NULL,
  meta       JSON            NULL,
  ip         VARCHAR(45)     NULL,
  created_at DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY ix_audit_project (project_id, id),
  KEY ix_audit_user (user_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE audit_log;
DROP TABLE webhook_deliveries;
DROP TABLE domains;
DROP TABLE env_vars;
DROP TABLE deploy_events;
ALTER TABLE projects DROP FOREIGN KEY fk_projects_active;
DROP TABLE releases;
DROP TABLE projects;
DROP TABLE user_installations;
DROP TABLE installations;
DROP TABLE sessions;
DROP TABLE users;
