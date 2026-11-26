-- 迭代 4：作业主线。作业归属班级只在 assignments.class_id 一条边界上；
-- 提交以 (assignment_id, student_id) 唯一约束支撑覆盖重交。

CREATE TABLE IF NOT EXISTS assignments (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  class_id    BIGINT UNSIGNED NOT NULL,
  title       VARCHAR(255)    NOT NULL,
  prompt      MEDIUMTEXT      NOT NULL,
  deadline    DATETIME        NOT NULL,
  created_by  BIGINT UNSIGNED NOT NULL,
  created_at  DATETIME        NOT NULL DEFAULT (UTC_TIMESTAMP()),
  PRIMARY KEY (id),
  KEY idx_assignments_class_id (class_id),
  CONSTRAINT fk_assignments_class FOREIGN KEY (class_id) REFERENCES classes (id),
  CONSTRAINT fk_assignments_creator FOREIGN KEY (created_by) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS submissions (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  assignment_id BIGINT UNSIGNED NOT NULL,
  student_id    BIGINT UNSIGNED NOT NULL,
  content       MEDIUMTEXT      NOT NULL,
  status        ENUM('submitted','grading','graded','grading_failed') NOT NULL DEFAULT 'submitted',
  score         INT             NULL,
  graded_by     BIGINT UNSIGNED NULL,
  graded_at     DATETIME        NULL,
  ai_score      INT             NULL,
  ai_feedback   MEDIUMTEXT      NULL,
  explanation   MEDIUMTEXT      NULL,
  submitted_at  DATETIME        NOT NULL DEFAULT (UTC_TIMESTAMP()),
  updated_at    DATETIME        NOT NULL DEFAULT (UTC_TIMESTAMP()),
  PRIMARY KEY (id),
  UNIQUE KEY uk_submission (assignment_id, student_id),
  KEY idx_submissions_student (student_id),
  CONSTRAINT fk_submissions_assignment FOREIGN KEY (assignment_id) REFERENCES assignments (id) ON DELETE CASCADE,
  CONSTRAINT fk_submissions_student FOREIGN KEY (student_id) REFERENCES users (id),
  CONSTRAINT fk_submissions_grader FOREIGN KEY (graded_by) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
