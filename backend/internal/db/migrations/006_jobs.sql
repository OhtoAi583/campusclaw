-- 迭代 5：数据库消息队列与可查询审计。
-- jobs：dedupe_key 唯一约束支撑幂等入队（同一提交不重复入队）。
-- audit_logs：旁路证据，不掺业务事务；索引按班级 + 动作。

CREATE TABLE IF NOT EXISTS jobs (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  type         VARCHAR(64)     NOT NULL,
  payload_json MEDIUMTEXT      NOT NULL,
  status       ENUM('pending','running','succeeded','failed') NOT NULL DEFAULT 'pending',
  attempts     INT UNSIGNED    NOT NULL DEFAULT 0,
  error        TEXT            NULL,
  dedupe_key   VARCHAR(128)    NULL,
  leased_at    DATETIME        NULL,
  created_at   DATETIME        NOT NULL DEFAULT (UTC_TIMESTAMP()),
  updated_at   DATETIME        NOT NULL DEFAULT (UTC_TIMESTAMP()),
  PRIMARY KEY (id),
  UNIQUE KEY uk_jobs_dedupe (dedupe_key),
  KEY idx_jobs_poll (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS audit_logs (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  actor_id    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  role        VARCHAR(16)     NOT NULL DEFAULT '',
  class_id    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  action      VARCHAR(64)     NOT NULL,
  resource    VARCHAR(128)    NOT NULL DEFAULT '',
  result      VARCHAR(16)     NOT NULL,
  detail_json MEDIUMTEXT      NULL,
  ip          VARCHAR(64)     NOT NULL DEFAULT '',
  created_at  DATETIME        NOT NULL DEFAULT (UTC_TIMESTAMP()),
  PRIMARY KEY (id),
  KEY idx_audit_class (class_id, created_at),
  KEY idx_audit_action (action, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
