# 04. Database (MariaDB)

## 1. Ketentuan umum

- MariaDB 10.11+, database `stranos`, charset `utf8mb4`, collation `utf8mb4_unicode_ci`, engine InnoDB.
- User DB `stranos` hanya punya hak pada database `stranos`. Akses lewat unix socket atau `127.0.0.1`. Matikan TCP bila memungkinkan (`skip-networking`), karena app user berjalan di host yang sama.
- ID publik: **ULID** `CHAR(26)`. Tabel log/event memakai `BIGINT UNSIGNED AUTO_INCREMENT`.
- Waktu: `DATETIME(3)` dalam UTC. DSN memakai `parseTime=true&loc=UTC`.
- DSN contoh: `stranos:PASS@unix(/run/mysqld/mysqld.sock)/stranos?parseTime=true&loc=UTC&charset=utf8mb4&timeout=5s`
- Migrasi `goose` otomatis saat start, dilindungi `GET_LOCK('stranos:migrate', 30)`.
- Pool: `SetMaxOpenConns(20)`, `SetMaxIdleConns(5)`, `SetConnMaxLifetime(5m)`.

## 2. ERD

```mermaid
erDiagram
  users ||--o{ sessions : has
  users ||--o{ user_installations : has
  installations ||--o{ user_installations : has
  installations ||--o{ projects : serves
  users ||--o{ projects : owns
  projects ||--o{ releases : has
  releases ||--o{ deploy_events : logs
  projects ||--o{ env_vars : has
  projects ||--o{ domains : has
  users ||--o{ audit_log : acts
```

## 3. Skema

```sql
-- 0001_init.sql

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
  token_hash         BINARY(32)     NOT NULL,           -- SHA-256 dari token cookie
  user_id            CHAR(26)       NOT NULL,
  gh_access_enc      VARBINARY(2048) NULL,              -- token user-to-server (AES-GCM)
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
  build_config      JSON            NULL,   -- {install_command, build_command, output_dir, node_version, root_directory}
  port              INT UNSIGNED    NULL,   -- NULL untuk static
  auto_promote      TINYINT(1)      NOT NULL DEFAULT 1,
  status            ENUM('provisioning','pending_merge','active','paused','error','deleting') NOT NULL DEFAULT 'provisioning',
  active_release_id CHAR(26)        NULL,
  workflow_sha      VARCHAR(64)     NULL,   -- sha file workflow yang di-commit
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
  number          INT UNSIGNED    NOT NULL,            -- urutan per project, 1,2,3...
  gh_run_id       BIGINT UNSIGNED NOT NULL,
  gh_run_attempt  INT UNSIGNED    NOT NULL DEFAULT 1,
  gh_run_url      VARCHAR(500)    NULL,
  commit_sha      CHAR(40)        NOT NULL,
  commit_message  VARCHAR(500)    NULL,
  commit_author   VARCHAR(255)    NULL,
  ref             VARCHAR(255)    NOT NULL,            -- refs/heads/main
  status          ENUM('queued','building','uploading','deploying','ready','failed','canceled') NOT NULL DEFAULT 'queued',
  failure_stage   ENUM('build','upload','validate','deploy') NULL,
  failure_reason  VARCHAR(1000)   NULL,
  artifact_size   BIGINT UNSIGNED NULL,
  artifact_sha256 CHAR(64)        NULL,
  manifest        JSON            NULL,
  purged_at       DATETIME(3)     NULL,                -- artefak sudah dihapus (retensi)
  created_at      DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  started_at      DATETIME(3)     NULL,
  finished_at     DATETIME(3)     NULL,
  activated_at    DATETIME(3)     NULL,                -- terakhir kali dijadikan live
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
  stage       VARCHAR(32)     NOT NULL,                -- queued|build|upload|validate|deploy|activate|system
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
  value_enc  VARBINARY(8192) NOT NULL,                 -- nonce(12) || ciphertext || tag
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
  delivery_id  CHAR(36)     NOT NULL,                  -- X-GitHub-Delivery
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

-- 0002_settings.sql
-- Konfigurasi runtime dari wizard /setup. Nilai sudah dienkripsi aplikasi
-- (AES-256-GCM, AAD `setting:<name>`) sebelum masuk tabel ini.
CREATE TABLE settings (
  name       VARCHAR(64)  NOT NULL,
  value_enc  MEDIUMBLOB   NOT NULL,
  updated_at DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
```

Catatan: `audit_log` sengaja tanpa foreign key agar riwayat bertahan saat project dihapus.

`settings` menyimpan kredensial GitHub App hasil manifest flow (`github.app_id`, `github.slug`, `github.client_id`, `github.client_secret`, `github.webhook_secret`, `github.private_key`). Nilai environment dengan nama yang sama menang atas nilai tersimpan. Baris di tabel ini tidak boleh ditulis plaintext dan tidak ikut log.

## 4. State machine release

```mermaid
stateDiagram-v2
  [*] --> queued: webhook / CI register
  queued --> building: CI event building
  building --> uploading: artefak mulai dikirim
  uploading --> ready: hash valid + tersimpan (staged)
  uploading --> deploying: auto_promote
  ready --> deploying: promote
  deploying --> ready: aktif (project.active_release_id = id)
  deploying --> failed: health check gagal (stage=deploy)
  queued --> canceled
  building --> canceled
  building --> failed
  uploading --> failed
  failed --> deploying: promote ulang (jika artefak ada dan stage=deploy)
```

Aturan:
- `status` tidak pernah mundur kecuali transisi di atas. Semua perubahan lewat `releases.Transition(ctx, id, from, to, opts)` yang memakai `UPDATE ... WHERE id=? AND status=?` dan memeriksa `RowsAffected`.
- **Live** bukan sebuah status, melainkan `projects.active_release_id = releases.id`. Release live berstatus `ready`.
- **Staged** = `ready` dan bukan live.
- Promote hanya boleh bila `purged_at IS NULL` dan status `ready`, atau `failed` dengan `failure_stage='deploy'`.
- Mengganti `active_release_id` dilakukan dalam satu transaksi dengan update `activated_at`.

State project: `provisioning` → `pending_merge` (PR workflow belum di-merge) → `active`; `error` bila provisioning gagal; `paused` oleh user (service di-stop); `deleting` saat teardown.

## 5. Enkripsi

- Env var user: AES-256-GCM, kunci dari `ENCRYPTION_KEY` (32 byte, base64). `value_enc = nonce(12) || ciphertext || tag`. AAD = `project_id || 0x00 || key_name || 0x00 || target`.
- Token GitHub di sesi: AES-256-GCM, AAD = hash token sesi.
- Rotasi kunci: simpan `ENCRYPTION_KEY_PREV` opsional; dekripsi mencoba kunci utama lalu sebelumnya; perintah `stranos rotate-keys` mengenkripsi ulang.
- Token sesi: 32 byte acak, cookie `stranos_session` (base64url); di DB hanya `SHA-256`.

## 6. Retensi dan pembersihan

| Data | Aturan |
|---|---|
| `sessions` | Hapus yang `expires_at` lewat (job tiap jam) |
| `webhook_deliveries` | Hapus > 14 hari |
| `deploy_events` | Ikuti release (CASCADE); release lama dipurge artefaknya, barisnya tetap |
| Artefak release | Simpan N terakhir per project (`RELEASES_TO_KEEP`, default 5) + release live; sisanya hapus disk dan set `purged_at` |
| Log build file | Gzip setelah selesai; hapus bersama artefak |
| `audit_log` | Simpan 365 hari |

## 7. Tuning MariaDB hemat RAM

`/etc/mysql/mariadb.conf.d/99-stranos.cnf`:

```ini
[mysqld]
skip-networking
skip-name-resolve
performance_schema      = OFF
innodb_buffer_pool_size = 64M
innodb_log_file_size    = 32M
innodb_flush_log_at_trx_commit = 2
key_buffer_size         = 8M
max_connections         = 40
tmp_table_size          = 16M
max_heap_table_size     = 16M
table_open_cache        = 200
thread_cache_size       = 8
character-set-server    = utf8mb4
collation-server        = utf8mb4_unicode_ci
```

Dengan `skip-networking`, hanya unix socket yang aktif; set izin socket agar hanya user `stranos` yang dapat mengaksesnya. Jika server berspesifikasi besar, naikkan `innodb_buffer_pool_size`.

## 8. Backup dan restore

- Harian via systemd timer: `mariadb-dump --single-transaction --routines stranos | gzip > /var/backups/stranos/stranos-$(date +%F).sql.gz`, simpan 7 hari.
- Restore: hentikan `stranos`, `gunzip -c file | mariadb stranos`, jalankan `stranos migrate`, mulai ulang.
- Data penting lain: `/etc/stranos/stranos.env` (termasuk `ENCRYPTION_KEY`) dan tabel `settings` (kredensial GitHub App terenkripsi). Tanpa `ENCRYPTION_KEY`, env var user **dan** kredensial GitHub App tidak dapat dipulihkan; simpan salinan kunci di tempat aman terpisah dari backup DB.
