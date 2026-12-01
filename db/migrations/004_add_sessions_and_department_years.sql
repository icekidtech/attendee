-- +migrate Up
-- Add sessions table for academic session tracking
CREATE TABLE sessions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  year INT NOT NULL,
  semester INT NOT NULL,
  start_date TIMESTAMPTZ NOT NULL,
  end_date TIMESTAMPTZ NOT NULL,
  is_active BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (year, semester),
  CONSTRAINT valid_semester CHECK (semester IN (1, 2)),
  CONSTRAINT valid_dates CHECK (start_date < end_date)
);

CREATE INDEX idx_sessions_active ON sessions(is_active);
CREATE INDEX idx_sessions_year ON sessions(year);

-- Add enrollment_year to users table to track when student enrolled
ALTER TABLE users ADD COLUMN enrollment_year INT;

-- Add years_of_study to departments table
ALTER TABLE departments ADD COLUMN years_of_study INT NOT NULL DEFAULT 4;
