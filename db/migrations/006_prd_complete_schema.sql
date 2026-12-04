-- Complete PRD Schema: refresh token rotation, invites, role ledger, device binding,
-- school settings, domain events, attendance views, idempotency, and profile/course/session extensions.

-- Refresh tokens with rotation and reuse detection
CREATE TABLE refresh_tokens (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT UNIQUE NOT NULL,
  family_id UUID NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ,
  replaced_by_id UUID REFERENCES refresh_tokens(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_refresh_tokens_user ON refresh_tokens(user_id);
CREATE INDEX idx_refresh_tokens_family ON refresh_tokens(family_id);
CREATE INDEX idx_refresh_tokens_expires ON refresh_tokens(expires_at);

-- Invitations for HOD and Lecturer onboarding
CREATE TABLE invites (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email CITEXT NOT NULL,
  role user_role NOT NULL CHECK (role IN ('HOD', 'LECTURER')),
  department_id UUID REFERENCES departments(id) ON DELETE CASCADE,
  token_hash TEXT UNIQUE NOT NULL,
  invited_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  expires_at TIMESTAMPTZ NOT NULL,
  accepted_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_invites_email ON invites(email);
CREATE INDEX idx_invites_department ON invites(department_id);

-- Role and permission change ledger (append-only)
CREATE TABLE role_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  action TEXT NOT NULL CHECK (action IN (
    'ASSIGN_ROLE', 'REVOKE_ROLE', 'ASSIGN_HOD', 'REVOKE_HOD',
    'ACTIVATE', 'DEACTIVATE', 'GRANT_PERMISSION', 'REVOKE_PERMISSION'
  )),
  role user_role,
  department_id UUID REFERENCES departments(id) ON DELETE SET NULL,
  permission_name TEXT,
  actor_id UUID REFERENCES users(id) ON DELETE SET NULL,
  reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_role_ledger_user ON role_ledger(user_id, seq);

CREATE TRIGGER role_ledger_immutable
BEFORE UPDATE OR DELETE ON role_ledger
FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

-- Student registered devices (one active device per student)
CREATE TABLE user_devices (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id TEXT NOT NULL,
  device_name TEXT,
  platform TEXT,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  registered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX idx_user_devices_active_user ON user_devices(user_id) WHERE is_active = TRUE;
CREATE INDEX idx_user_devices_device_id ON user_devices(device_id) WHERE is_active = TRUE;

-- School-wide configurable settings (singleton row id = 1)
CREATE TABLE school_settings (
  id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  attendance_threshold_pct INT NOT NULL DEFAULT 75 CHECK (attendance_threshold_pct BETWEEN 0 AND 100),
  count_late_as_present BOOLEAN NOT NULL DEFAULT TRUE,
  count_excused_as_present BOOLEAN NOT NULL DEFAULT TRUE,
  lecturer_correction_window_days INT NOT NULL DEFAULT 7 CHECK (lecturer_correction_window_days >= 0),
  default_session_duration_mins INT NOT NULL DEFAULT 10 CHECK (default_session_duration_mins > 0),
  gps_leniency_m INT NOT NULL DEFAULT 25 CHECK (gps_leniency_m >= 0),
  location_retention_days INT NOT NULL DEFAULT 90 CHECK (location_retention_days >= 0),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO school_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

-- Domain events ledger (append-only outbox for notifications such as corrections/voids)
CREATE TABLE domain_events (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  event_type TEXT NOT NULL,
  recipient_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_domain_events_recipient ON domain_events(recipient_user_id, seq);
CREATE INDEX idx_domain_events_type ON domain_events(event_type, created_at);

CREATE TRIGGER domain_events_immutable
BEFORE UPDATE OR DELETE ON domain_events
FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

-- Profile foreign keys and indexes
ALTER TABLE profiles
  ADD CONSTRAINT fk_profiles_faculty FOREIGN KEY (faculty_id) REFERENCES faculties(id) ON DELETE SET NULL,
  ADD CONSTRAINT fk_profiles_department FOREIGN KEY (department_id) REFERENCES departments(id) ON DELETE SET NULL;

CREATE INDEX idx_profiles_faculty ON profiles(faculty_id);
CREATE INDEX idx_profiles_department ON profiles(department_id);

-- Course-level attendance policy overrides (nullable = inherit school_settings)
ALTER TABLE courses
  ADD COLUMN attendance_threshold_pct INT CHECK (attendance_threshold_pct IS NULL OR (attendance_threshold_pct BETWEEN 0 AND 100)),
  ADD COLUMN count_late_as_present BOOLEAN,
  ADD COLUMN count_excused_as_present BOOLEAN;

-- Attendance session closing & late-threshold fields
ALTER TABLE attendance_sessions
  ADD COLUMN closed_at TIMESTAMPTZ,
  ADD COLUMN closed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN late_after_mins INT CHECK (late_after_mins IS NULL OR late_after_mins >= 0),
  ADD COLUMN scheduled_for TIMESTAMPTZ;

-- Attendance ledger idempotency, client-side timestamp, and device check index
ALTER TABLE attendance_ledger
  ADD COLUMN client_timestamp TIMESTAMPTZ,
  ADD COLUMN idempotency_key TEXT;

CREATE UNIQUE INDEX idx_attendance_ledger_idempotency
  ON attendance_ledger(session_id, actor_id, idempotency_key)
  WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_attendance_ledger_session_device
  ON attendance_ledger(session_id, device_id)
  WHERE entry_type = 'CHECK_IN' AND device_id IS NOT NULL;

-- Derived current enrolments view from enrolment_ledger
CREATE OR REPLACE VIEW current_enrolments AS
SELECT class_id, student_id, seq, actor_id, created_at
FROM (
  SELECT DISTINCT ON (class_id, student_id)
    class_id, student_id, seq, action, actor_id, created_at
  FROM enrolment_ledger
  ORDER BY class_id, student_id, seq DESC
) latest
WHERE action = 'ENROL';

-- Derived current attendance status view from attendance_ledger
CREATE OR REPLACE VIEW current_attendance_status AS
SELECT DISTINCT ON (al.session_id, al.student_id)
  al.session_id,
  al.student_id,
  al.id AS ledger_entry_id,
  al.seq,
  al.entry_type,
  al.status,
  al.actor_id,
  al.actor_role,
  al.created_at
FROM attendance_ledger al
WHERE al.status IS NOT NULL
  AND al.entry_type IN ('CHECK_IN', 'MANUAL_MARK', 'CORRECTION')
  AND NOT EXISTS (
    SELECT 1
    FROM attendance_ledger v
    WHERE v.corrects_id = al.id
      AND v.entry_type = 'VOID'
  )
ORDER BY al.session_id, al.student_id, al.seq DESC;
