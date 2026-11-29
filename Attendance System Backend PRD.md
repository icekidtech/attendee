# Attendance System: Backend PRD

*Scope: backend only. Stack: Go, Fiber, PostgreSQL, SQLC. Draft v1.*

Items marked **(Suggested)** are my additions or defaults for the team to confirm. Everything else comes from the original sketch and your decisions in conversation.

## 1. Purpose and Scope

This document defines the backend for the school-wide attendance platform: a REST API and database that support the roles in the sketch (Super Admin, HOD, Lecturer, Student), classes and schedules, attendance capture, and statistics.

**In scope:** authentication and roles, user and profile management, departments, courses, classes and schedules, enrolment, attendance sessions and check-ins, the ledger, corrections, reports and stats, audit.

**Out of scope:** web and mobile front ends, push/SMS delivery providers (the backend only emits events), biometrics, LMS integrations.

## 2. Tech Stack and Conventions

| Concern | Decision |
| --- | --- |
| Language | Go |
| HTTP framework | Fiber |
| Database | PostgreSQL |
| Data access | SQLC, with hand-written SQL files and generated typed Go code. No ORM. |
| Migrations | Versioned SQL migration files, with a migrations table in the database tracking what has run |
| Config | Environment variables |

**(Suggested)** Conventions:

- **Migration tool:** golang-migrate, goose or atlas all fit; pick one and keep the migrations table it manages. Migrations are forward-only in production; each file is one change.
- **Layout:** `cmd/api`, `internal/{auth,users,orgs,courses,classes,attendance,ledger,reports}`, `db/migrations`, `db/queries` (SQLC input), `db/sqlc` (generated, committed).
- **Layers:** Fiber handler → service (business rules, transactions) → SQLC queries. Handlers never touch SQL directly.
- **IDs:** UUIDs for entities. The ledger also carries a monotonically increasing `seq` (bigint identity) for ordering.
- **Time:** all timestamps stored as `timestamptz` in UTC; the API returns RFC 3339.
- **Errors:** one JSON error shape with a stable machine-readable `code`.
- **Pagination:** cursor-based for ledger and attendance lists.

## 3. Roles and Permissions

Hierarchy from the sketch: **Super Admin → HOD → Lecturer → Classes → Students**.

| Role | Capabilities |
| --- | --- |
| Super Admin | Manage the platform; create and manage faculties, departments and HODs; view school-wide stats; perform and approve ledger corrections at any level. |
| HOD | Manage courses and lecturers in their department; view department stats. |
| Lecturer | Create and manage attendance sessions; view attendance stats for their courses; manage class schedules. |
| Student | Sign up, log in, manage own details, take attendance, view own attendance. |

Rules:

- Every request is authorised by role **and** scope: an HOD only sees their department, a lecturer only their own classes, a student only their own records.
- HOD and lecturer accounts are not created through open signup. **(Suggested)** The Super Admin invites HODs, and HODs invite lecturers; invitees complete signup through a one-time link.
- Students sign up themselves with the signup form below and are tied to a department by the bio form.

## 4. Core Business Model

### 4.1 Entities

- **User:** one account type with a role. Students additionally have a matric number.
- **Profile (bio):** phone, faculty, department, level, picture.
- **Faculty and Department:** the organisational tree. A department has one HOD.
- **Course:** belongs to a department; has a code and title.
- **Class:** from the sketch, a class links **students, lecturer, course/title, attendances and location**. **(Suggested)** Model it as a recurring class (course + lecturer + venue + schedule) that produces dated **sessions**.
- **Enrolment:** which students are in which class.
- **Attendance session:** one occurrence of a class with an open/close window in which check-ins are accepted.
- **Check-in / attendance record:** a student's presence for a session, held in the ledger.

### 4.2 Signup and Profile (from the sketch)

**Signup:** first name, last name, other names, email, password, matric number.

**Bio form:** phone, faculty, department, level, picture.

Signup creates the account; the bio form is completed afterwards. **(Suggested)** A student cannot check in until the bio form is complete, because the picture is used for lecturer spot-checks.

## 5. The Ledger Model

This is the central design decision. Attendance is stored as a **ledger**: an append-only history of events. Nothing is updated or deleted. If something was wrong, a new entry corrects it, and that entry names who made the correction and why.

### 5.1 Principles

1. **Append-only.** Rows in ledger tables are never `UPDATE`d or `DELETE`d.
2. **Explicit corrections only.** A change is a new entry that references the entry it corrects (`corrects_id`). It requires a reason.
3. **Every entry is attributed.** Each row records `actor_id` (who did it), `actor_role`, and `source` (student check-in, lecturer manual, system, correction).
4. **Current state is derived.** The current attendance status of a student in a session is computed from the ledger (latest non-voided effective entry), not stored by overwriting.
5. **Enforced in the database, not just in code.** Triggers and permissions stop modification even if the application has a bug.
6. **Tamper-evident (Suggested).** Each row stores a hash of its content plus the previous row's hash for that session, so any edit to history can be detected.

### 5.2 Entry types

| Type | Meaning | Who |
| --- | --- | --- |
| `CHECK_IN` | Student marks presence during an open window. | Student |
| `MANUAL_MARK` | Lecturer marks a student present, late or excused (for example dead phone). | Lecturer |
| `CORRECTION` | Replaces the effective status of an earlier entry. Must reference it and give a reason. | Lecturer (own sessions), HOD, Super Admin |
| `VOID` | Cancels an earlier entry (for example a proven proxy sign-in). Must reference it and give a reason. | Lecturer, HOD, Super Admin |
| `FLAG` | System or lecturer annotation, such as a suspected proxy or failed spot-check. Does not change status by itself. | System, Lecturer |

Statuses carried by entries: `PRESENT`, `LATE`, `EXCUSED`, `ABSENT`. A student with no entry for a closed session is treated as `ABSENT` in reports. **(Suggested)** On close, the system writes explicit `ABSENT` entries so the record is complete.

### 5.3 Who may correct what **(Suggested)**

- A lecturer may correct entries in their own sessions within a configurable window (default 7 days).
- After the window, only the HOD or Super Admin may correct, and the reason is mandatory.
- Nobody may correct their own check-in entry as a student.
- Every correction triggers a notification event to the affected student.

### 5.4 Wider activity ledger

You asked that each activity in the database be append-only. Two tiers, so day-to-day data stays manageable:

- **Fully append-only ledgers:** attendance entries, enrolment changes, and role/permission changes.
- **Activity ledger for everything else:** entities such as users, courses and schedules are editable tables, but every change writes a row to `activity_ledger` in the **same transaction**, storing actor, action, entity, and before/after values. Edits are therefore possible but never silent.

If the team prefers every table to be strictly append-only (versioned rows), that is possible but adds query complexity; I'd start with the two tiers above.

## 6. Database Design

A schema sketch to start from. SQLC reads queries from `.sql` files; these tables are the migration targets.

```sql
-- identity and org
CREATE TYPE user_role AS ENUM ('SUPER_ADMIN','HOD','LECTURER','STUDENT');

CREATE TABLE users (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  role user_role NOT NULL,
  first_name TEXT NOT NULL,
  last_name TEXT NOT NULL,
  other_names TEXT,
  email CITEXT UNIQUE NOT NULL,
  password_hash TEXT NOT NULL,
  matric_no TEXT UNIQUE,            -- students only
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE profiles (
  user_id UUID PRIMARY KEY REFERENCES users(id),
  phone TEXT, faculty_id UUID, department_id UUID,
  level INT, picture_url TEXT,
  completed_at TIMESTAMPTZ
);

CREATE TABLE faculties   (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), name TEXT UNIQUE NOT NULL);
CREATE TABLE departments (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), faculty_id UUID NOT NULL REFERENCES faculties(id),
  name TEXT NOT NULL, hod_user_id UUID REFERENCES users(id));

-- academics
CREATE TABLE courses (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), department_id UUID NOT NULL REFERENCES departments(id),
  code TEXT NOT NULL, title TEXT NOT NULL, UNIQUE (department_id, code));

CREATE TABLE venues (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), name TEXT NOT NULL,
  lat DOUBLE PRECISION, lng DOUBLE PRECISION, radius_m INT, qr_secret TEXT NOT NULL);

CREATE TABLE classes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  course_id UUID NOT NULL REFERENCES courses(id),
  lecturer_id UUID NOT NULL REFERENCES users(id),
  venue_id UUID REFERENCES venues(id),
  title TEXT, semester TEXT NOT NULL,
  schedule JSONB NOT NULL          -- weekday, start, end; or a separate table
);

-- enrolment is itself a ledger (append-only)
CREATE TABLE enrolment_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  class_id UUID NOT NULL REFERENCES classes(id),
  student_id UUID NOT NULL REFERENCES users(id),
  action TEXT NOT NULL CHECK (action IN ('ENROL','DROP')),
  actor_id UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- sessions
CREATE TABLE attendance_sessions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  class_id UUID NOT NULL REFERENCES classes(id),
  opened_by UUID NOT NULL REFERENCES users(id),
  opens_at TIMESTAMPTZ NOT NULL, closes_at TIMESTAMPTZ NOT NULL,
  session_code_hash TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN','CLOSED'))
);

-- THE ATTENDANCE LEDGER
CREATE TABLE attendance_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  session_id UUID NOT NULL REFERENCES attendance_sessions(id),
  student_id UUID NOT NULL REFERENCES users(id),
  entry_type TEXT NOT NULL CHECK (entry_type IN ('CHECK_IN','MANUAL_MARK','CORRECTION','VOID','FLAG')),
  status TEXT CHECK (status IN ('PRESENT','LATE','EXCUSED','ABSENT')),
  corrects_id UUID REFERENCES attendance_ledger(id),
  reason TEXT,
  actor_id UUID NOT NULL REFERENCES users(id),
  actor_role user_role NOT NULL,
  source TEXT NOT NULL,
  device_id TEXT, lat DOUBLE PRECISION, lng DOUBLE PRECISION,
  prev_hash TEXT, row_hash TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (entry_type NOT IN ('CORRECTION','VOID') OR (corrects_id IS NOT NULL AND reason IS NOT NULL))
);
CREATE INDEX ON attendance_ledger (session_id, student_id, seq);

-- general activity ledger
CREATE TABLE activity_ledger (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  actor_id UUID REFERENCES users(id),
  action TEXT NOT NULL, entity TEXT NOT NULL, entity_id UUID,
  before JSONB, after JSONB, reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- block UPDATE/DELETE on all ledger tables
CREATE FUNCTION forbid_ledger_mutation() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 'ledger tables are append-only'; END; $$ LANGUAGE plpgsql;

CREATE TRIGGER attendance_ledger_immutable BEFORE UPDATE OR DELETE ON attendance_ledger
  FOR EACH ROW EXECUTE FUNCTION forbid_ledger_mutation();
-- repeat for enrolment_ledger and activity_ledger
```

**Current-status view:** a SQL view (or query) that, for each `(session_id, student_id)`, takes the latest entry that is not voided and carries a status, so reports always read the corrected truth while the full history stays intact.

**Database permissions (Suggested):** the application's database role is granted `INSERT` and `SELECT` only on ledger tables. `UPDATE`/`DELETE` are never granted, as a second layer behind the triggers.

**Concurrency:** a unique rule prevents duplicate `CHECK_IN` entries for the same student and session (partial unique index on `(session_id, student_id)` where `entry_type='CHECK_IN'`).

## 7. Attendance Flow (Backend Behaviour)

The design assumes most lecturers have no projector and will not move around the room. Lecturer effort is one tap; students do the work on their own phones.

1. **Open session.** The lecturer calls start. The backend checks they own the class, creates the session with a window (default 10 minutes, configurable) and generates a short **session code** (4 to 6 digits), stored hashed and returned once to the lecturer to say aloud or write on the board.
2. **Student check-in.** The student's app submits: session id, the session code, the venue QR payload scanned from the room's wall poster, device id, and coordinates. The backend validates, then appends a `CHECK_IN` entry:
   - session is `OPEN` and within its window;
   - student is enrolled in the class (from the enrolment ledger);
   - session code matches;
   - venue QR payload is valid for this venue **(Suggested: HMAC-signed, so it cannot be forged)**;
   - location is within the venue radius (configurable, with leniency for weak GPS);
   - the device is the student's registered device, and the same device has not checked in another student in this session;
   - the student has not already checked in.
3. **Rejections are returned with a clear code** and an attempt is logged as a `FLAG` where it looks like fraud (for example repeated wrong codes, one device for several students).
4. **Live count.** The lecturer can fetch or subscribe to the number checked in, to compare with the people in the room.
5. **Spot-check.** After the window, the lecturer can request N random checked-in students (profile pictures and names). Marking one as "not present" writes a `VOID` plus a `FLAG`, attributed to the lecturer.
6. **Manual mark.** The lecturer can add `MANUAL_MARK` entries for students without a working phone, including after the window.
7. **Close session.** Manually or automatically at `closes_at`. The backend writes `ABSENT` entries for enrolled students with no effective entry.
8. **Optional re-confirmation (Suggested, later phase).** A second short check near the end of class, to catch students who sign in and leave.

Bluetooth beacon proximity can replace or supplement the wall poster later, without changing the ledger model.

## 8. API Surface

REST, JSON, versioned under `/api/v1`. Auth by bearer access token. All routes below are role-restricted as in Section 3.

**Auth and accounts**

- `POST /auth/signup` student signup
- `POST /auth/login`, `POST /auth/refresh`, `POST /auth/logout`
- `POST /auth/forgot-password`, `POST /auth/reset-password`
- `POST /invites` (Super Admin, HOD), `POST /auth/accept-invite`
- `GET/PUT /me`, `PUT /me/bio`, `POST /me/picture`, `POST /me/device` (register phone)

**Organisation**

- `GET/POST /faculties`, `GET/POST /departments`, `PUT /departments/:id/hod`
- `GET/POST /courses`, `GET/PUT /courses/:id` (HOD)
- `GET /lecturers`, `POST /lecturers` (HOD)
- `GET/POST /venues` (HOD, Super Admin)

**Classes**

- `GET/POST /classes`, `GET/PUT /classes/:id` (schedule, venue, lecturer)
- `POST /classes/:id/enrolments`, `DELETE /classes/:id/enrolments/:student` (writes ledger entries), `POST /classes/:id/enrolments/import` (CSV)

**Attendance**

- `POST /classes/:id/sessions` open a session
- `POST /sessions/:id/close`, `GET /sessions/:id`, `GET /sessions/:id/live`
- `POST /sessions/:id/check-in` student check-in
- `POST /sessions/:id/manual-marks` lecturer
- `POST /sessions/:id/spot-check` get random students; `POST /sessions/:id/spot-check/result`
- `POST /ledger/:entry_id/correct`, `POST /ledger/:entry_id/void`
- `GET /sessions/:id/ledger` full history including corrections and actors
- `GET /me/attendance` student's own records and percentages

**Reports**

- `GET /reports/classes/:id` lecturer course stats
- `GET /reports/departments/:id` HOD stats (by course and lecturer)
- `GET /reports/school` Super Admin overview
- `GET /reports/classes/:id/eligibility` students against the attendance threshold
- `GET /reports/.../export?format=csv|pdf`
- `GET /audit/activity` Super Admin and HOD, filterable by actor, entity and date

## 9. Stats and Rules

- **Attendance percentage** per student per class: sessions with effective status `PRESENT` or `LATE` (and `EXCUSED` per configured policy) divided by total closed sessions.
- **Threshold:** configurable per school and per course, default 75%, reflecting the NUC exam-eligibility rule noted in the research. **(Suggested)** Policy for whether `LATE` and `EXCUSED` count is configurable.
- **Lecturer delivery stats:** scheduled sessions versus sessions actually opened, visible to the HOD.
- Stats read from the current-status view, so corrections are reflected immediately. Heavy reports can use materialised views refreshed on session close.

## 10. Security and Privacy

- Passwords hashed with Argon2id or bcrypt; short-lived access tokens plus refresh tokens with rotation; rate limiting on login and check-in endpoints.
- HTTPS only; secrets from environment; signed venue QR payloads; session codes stored hashed.
- Location is checked at check-in only, not tracked continuously. Store the coordinates on the ledger entry for audit and apply a retention period.
- Profile pictures in object storage with signed URLs, not public.
- The Nigeria Data Protection Act 2023 applies to student data. Record a lawful basis and retention period, and run a data protection impact assessment before adding anything biometric. Confirm with the school who is the data controller.
- Soft-disable users (`is_active`) rather than deleting them, so the ledger never references missing people.

## 11. Non-Functional Requirements

- **Check-in latency:** p95 under 500 ms; check-in is the hot path when a whole class submits within a minute or two.
- **Scale:** design for school-wide use: thousands of concurrent users and tens of thousands of check-ins per day. One Postgres instance with indexes on the ledger is enough to start.
- **Poor connectivity:** accept check-ins with a client-side timestamp and reconcile if they arrive after a brief reconnect, as long as they fall inside the window. **(Suggested)** Reject anything outside the window rather than guessing.
- **Idempotency:** check-in and manual-mark endpoints accept an idempotency key so retries do not create duplicate entries.
- **Observability:** structured logs, request IDs, health and readiness endpoints, metrics.
- **Backups:** daily database backups with tested restore; the ledger is the most important data in the system.

## 12. Migration and SQLC Workflow

1. Each schema change is a numbered SQL migration file; the tool records applied versions in the migrations table.
2. Queries live in `db/queries/*.sql` with SQLC annotations (`-- name: GetSession :one`).
3. Run `sqlc generate` after changing queries or the schema; commit the generated code.
4. CI runs migrations on a clean database, runs `sqlc generate` and fails on a diff, then runs tests.
5. Ledger tables get their immutability triggers in the same migration that creates them, with a test proving that `UPDATE` and `DELETE` fail.

## 13. Delivery Milestones **(Suggested)**

| Milestone | Deliverables |
| --- | --- |
| M1: Foundations | Project layout, config, migrations and SQLC pipeline, health endpoint, user/auth, roles and invites |
| M2: Organisation | Faculties, departments, courses, venues, classes and schedules, enrolment ledger, CSV import |
| M3: Attendance core | Sessions, session code, check-in validation, attendance ledger with triggers, manual marks, close/auto-close, live count |
| M4: Integrity | Corrections and voids with permissions, spot-checks, flags, hash chain, device binding, audit endpoints |
| M5: Reporting | Current-status view, percentages, eligibility lists, department and school stats, CSV/PDF export |
| M6: Hardening | Rate limiting, idempotency, load test of check-in, backups, NDPA review |

## 14. Open Questions

1. Should every table be strictly append-only, or is the two-tier ledger in Section 5.4 acceptable?
2. Which migration tool will the team use?
3. Where will pictures be stored (object storage versus the VPS filesystem)?
4. Who sets the attendance threshold: the school, the department or the lecturer?
5. How long may a lecturer correct their own sessions before it needs HOD approval?
6. Is a push-notification provider planned, or email only at first?
7. Will there be a separate web admin for the Super Admin and HOD, or one client for all roles?
