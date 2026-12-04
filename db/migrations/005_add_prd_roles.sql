-- Add PRD roles (HOD and LECTURER) to user_role enum.
-- Must be in its own migration so PostgreSQL commits enum values before subsequent DDL/DML uses them.
ALTER TYPE user_role ADD VALUE IF NOT EXISTS 'HOD';
ALTER TYPE user_role ADD VALUE IF NOT EXISTS 'LECTURER';
