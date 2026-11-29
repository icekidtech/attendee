-- +migrate Up
-- Create extensions
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "citext";

-- Create ENUM types
CREATE TYPE user_role AS ENUM ('SUPER_ADMIN', 'HOD', 'LECTURER', 'STUDENT');

-- Users table
CREATE TABLE users (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  role user_role NOT NULL,
  first_name TEXT NOT NULL,
  last_name TEXT NOT NULL,
  other_names TEXT,
  email CITEXT UNIQUE NOT NULL,
  password_hash TEXT NOT NULL,
  matric_no TEXT UNIQUE,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_users_email ON users(email);
CREATE INDEX idx_users_matric_no ON users(matric_no);
CREATE INDEX idx_users_role ON users(role);

-- Profiles table
CREATE TABLE profiles (
  user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  phone TEXT,
  faculty_id UUID,
  department_id UUID,
  level INT,
  picture_url TEXT,
  completed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Faculties table
CREATE TABLE faculties (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT UNIQUE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Departments table
CREATE TABLE departments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  faculty_id UUID NOT NULL REFERENCES faculties(id) ON DELETE RESTRICT,
  name TEXT NOT NULL,
  hod_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (faculty_id, name)
);

CREATE INDEX idx_departments_faculty ON departments(faculty_id);
CREATE INDEX idx_departments_hod ON departments(hod_user_id);

-- Courses table
CREATE TABLE courses (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  department_id UUID NOT NULL REFERENCES departments(id) ON DELETE RESTRICT,
  code TEXT NOT NULL,
  title TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (department_id, code)
);

CREATE INDEX idx_courses_department ON courses(department_id);

-- Venues table
CREATE TABLE venues (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  lat DOUBLE PRECISION,
  lng DOUBLE PRECISION,
  radius_m INT DEFAULT 50,
  qr_secret TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Classes table
CREATE TABLE classes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  course_id UUID NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
  lecturer_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  venue_id UUID REFERENCES venues(id) ON DELETE SET NULL,
  title TEXT,
  semester TEXT NOT NULL,
  schedule JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_classes_course ON classes(course_id);
CREATE INDEX idx_classes_lecturer ON classes(lecturer_id);
CREATE INDEX idx_classes_venue ON classes(venue_id);

-- Enrolment ledger (append-only)
CREATE TABLE enrolment_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  class_id UUID NOT NULL REFERENCES classes(id) ON DELETE RESTRICT,
  student_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  action TEXT NOT NULL CHECK (action IN ('ENROL', 'DROP')),
  actor_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_enrolment_ledger_class_student ON enrolment_ledger(class_id, student_id);
CREATE INDEX idx_enrolment_ledger_student ON enrolment_ledger(student_id);

-- Attendance sessions table
CREATE TABLE attendance_sessions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  class_id UUID NOT NULL REFERENCES classes(id) ON DELETE RESTRICT,
  opened_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  opens_at TIMESTAMPTZ NOT NULL,
  closes_at TIMESTAMPTZ NOT NULL,
  session_code_hash TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'CLOSED')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_attendance_sessions_class ON attendance_sessions(class_id);
CREATE INDEX idx_attendance_sessions_status ON attendance_sessions(status);
CREATE INDEX idx_attendance_sessions_dates ON attendance_sessions(opens_at, closes_at);

-- Attendance ledger (append-only)
CREATE TABLE attendance_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  session_id UUID NOT NULL REFERENCES attendance_sessions(id) ON DELETE RESTRICT,
  student_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  entry_type TEXT NOT NULL CHECK (entry_type IN ('CHECK_IN', 'MANUAL_MARK', 'CORRECTION', 'VOID', 'FLAG')),
  status TEXT CHECK (status IN ('PRESENT', 'LATE', 'EXCUSED', 'ABSENT')),
  corrects_id UUID REFERENCES attendance_ledger(id),
  reason TEXT,
  actor_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  actor_role user_role NOT NULL,
  source TEXT NOT NULL,
  device_id TEXT,
  lat DOUBLE PRECISION,
  lng DOUBLE PRECISION,
  prev_hash TEXT,
  row_hash TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (entry_type NOT IN ('CORRECTION', 'VOID') OR (corrects_id IS NOT NULL AND reason IS NOT NULL))
);

CREATE INDEX idx_attendance_ledger_session_student ON attendance_ledger(session_id, student_id, seq);
CREATE INDEX idx_attendance_ledger_student ON attendance_ledger(student_id);
CREATE UNIQUE INDEX idx_attendance_ledger_checkin_unique ON attendance_ledger(session_id, student_id) WHERE entry_type = 'CHECK_IN';

-- Activity ledger (append-only)
CREATE TABLE activity_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  actor_id UUID REFERENCES users(id) ON DELETE SET NULL,
  action TEXT NOT NULL,
  entity TEXT NOT NULL,
  entity_id UUID,
  before JSONB,
  after JSONB,
  reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_activity_ledger_actor ON activity_ledger(actor_id);
CREATE INDEX idx_activity_ledger_entity ON activity_ledger(entity, entity_id);
CREATE INDEX idx_activity_ledger_created ON activity_ledger(created_at);

-- Function to prevent ledger mutations
CREATE OR REPLACE FUNCTION forbid_ledger_mutation()
RETURNS TRIGGER AS $$
BEGIN
  RAISE EXCEPTION 'Ledger tables are append-only. No updates or deletes allowed.';
END;
$$ LANGUAGE plpgsql;

-- Triggers to enforce immutability
CREATE TRIGGER attendance_ledger_immutable
BEFORE UPDATE OR DELETE ON attendance_ledger
FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

CREATE TRIGGER enrolment_ledger_immutable
BEFORE UPDATE OR DELETE ON enrolment_ledger
FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

CREATE TRIGGER activity_ledger_immutable
BEFORE UPDATE OR DELETE ON activity_ledger
FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();

-- Migrations table (created last for safety)
CREATE TABLE IF NOT EXISTS schema_migrations (
  version BIGINT PRIMARY KEY,
  dirty BOOLEAN NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +migrate Down
-- Drop triggers
DROP TRIGGER IF EXISTS activity_ledger_immutable ON activity_ledger;
DROP TRIGGER IF EXISTS enrolment_ledger_immutable ON enrolment_ledger;
DROP TRIGGER IF EXISTS attendance_ledger_immutable ON attendance_ledger;

-- Drop function
DROP FUNCTION IF EXISTS forbid_ledger_mutation();

-- Drop tables in reverse order
DROP TABLE IF EXISTS activity_ledger;
DROP TABLE IF EXISTS attendance_ledger;
DROP TABLE IF EXISTS attendance_sessions;
DROP TABLE IF EXISTS enrolment_ledger;
DROP TABLE IF EXISTS classes;
DROP TABLE IF EXISTS venues;
DROP TABLE IF EXISTS courses;
DROP TABLE IF EXISTS departments;
DROP TABLE IF EXISTS faculties;
DROP TABLE IF EXISTS profiles;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS schema_migrations;

-- Drop types
DROP TYPE IF EXISTS user_role;

-- Drop extensions
DROP EXTENSION IF EXISTS citext;
DROP EXTENSION IF EXISTS "uuid-ossp";
