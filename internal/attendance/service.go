package attendance

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/ledger"
	"github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/models"
	"github.com/icekidtech/attendee/internal/orgs"
	"github.com/icekidtech/attendee/internal/users"
)

type Service struct {
	database           *db.DB
	queries            *sqlc.Queries
	ledgerSvc          *ledger.Service
	picStorage         *users.PictureStorage
	signingSecret      string
	reconnectGraceMins int
}

func NewService(database *db.DB, ledgerSvc *ledger.Service, picStorage *users.PictureStorage, signingSecret string, reconnectGraceMins int) *Service {
	return &Service{
		database:           database,
		queries:            sqlc.New(database.DB),
		ledgerSvc:          ledgerSvc,
		picStorage:         picStorage,
		signingSecret:      signingSecret,
		reconnectGraceMins: reconnectGraceMins,
	}
}

type SessionDTO struct {
	ID            string     `json:"id"`
	ClassID       string     `json:"class_id"`
	OpenedBy      string     `json:"opened_by"`
	OpensAt       time.Time  `json:"opens_at"`
	ClosesAt      time.Time  `json:"closes_at"`
	Status        string     `json:"status"`
	LateAfterMins *int32     `json:"late_after_mins,omitempty"`
	ScheduledFor  *time.Time `json:"scheduled_for,omitempty"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
	ClosedBy      *string    `json:"closed_by,omitempty"`
	SessionCode   string     `json:"session_code,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type OpenSessionInput struct {
	Actor         ledger.Actor
	ClassID       uuid.UUID
	DurationMins  *int32
	LateAfterMins *int32
	CodeDigits    int
	ScheduledFor  *time.Time
}

type CheckInInput struct {
	StudentID       uuid.UUID
	SessionID       uuid.UUID
	SessionCode     string
	VenueQRPayload  string
	DeviceID        string
	Lat             *float64
	Lng             *float64
	ClientTimestamp *time.Time
	IdempotencyKey  string
}

type ManualMarkItem struct {
	StudentID uuid.UUID
	Status    string
	Reason    string
}

type SpotCheckStudentDTO struct {
	StudentID     string  `json:"student_id"`
	LedgerEntryID string  `json:"ledger_entry_id"`
	FirstName     string  `json:"first_name"`
	LastName      string  `json:"last_name"`
	MatricNo      *string `json:"matric_no,omitempty"`
	Status        string  `json:"status"`
	PictureURL    *string `json:"picture_url,omitempty"`
}

type SpotCheckResultItem struct {
	StudentID     uuid.UUID
	LedgerEntryID uuid.UUID
	Present       bool
	Reason        string
}

type LiveStatsDTO struct {
	SessionID     string `json:"session_id"`
	Status        string `json:"status"`
	TotalEnrolled int64  `json:"total_enrolled"`
	CheckedIn     int64  `json:"checked_in"`
	PresentCount  int64  `json:"present_count"`
	LateCount     int64  `json:"late_count"`
	ExcusedCount  int64  `json:"excused_count"`
	AbsentCount   int64  `json:"absent_count"`
	FlagCount     int64  `json:"flag_count"`
}

type NearbyClassDTO struct {
	SessionID        string    `json:"session_id"`
	ClassID          string    `json:"class_id"`
	ClassTitle       *string   `json:"class_title,omitempty"`
	CourseID         string    `json:"course_id"`
	CourseCode       string    `json:"course_code"`
	CourseTitle      string    `json:"course_title"`
	Semester         string    `json:"semester"`
	LecturerName     string    `json:"lecturer_name"`
	VenueID          string    `json:"venue_id"`
	VenueName        string    `json:"venue_name"`
	DistanceM        float64   `json:"distance_m"`
	CheckInRadiusM   float64   `json:"checkin_radius_m"`
	InCheckInRange   bool      `json:"in_checkin_range"`
	OpensAt          time.Time `json:"opens_at"`
	ClosesAt         time.Time `json:"closes_at"`
	AlreadyCheckedIn bool      `json:"already_checked_in"`
}

func (s *Service) OpenSession(ctx context.Context, in OpenSessionInput) (*SessionDTO, error) {
	cls, err := s.queries.GetClassDetailByID(ctx, in.ClassID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}

	if cls.LecturerID != in.Actor.UserID {
		return nil, errors.Forbidden("only the class lecturer can open an attendance session")
	}

	hasOpen, err := s.queries.HasOpenSessionForClass(ctx, in.ClassID)
	if err != nil {
		return nil, errors.DatabaseError("failed to check open sessions")
	}
	if hasOpen {
		return nil, errors.Conflict("class already has an open attendance session", nil)
	}

	settings, err := s.queries.GetSchoolSettings(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to load school settings")
	}

	durMins := settings.DefaultSessionDurationMins
	if in.DurationMins != nil && *in.DurationMins > 0 {
		durMins = *in.DurationMins
	}

	code, err := GenerateSessionCode(in.CodeDigits)
	if err != nil {
		return nil, errors.InternalError("failed to generate session code")
	}
	codeHash := HashSessionCode(code, s.signingSecret)

	now := time.Now().UTC().Truncate(time.Microsecond)
	closesAt := now.Add(time.Duration(durMins) * time.Minute)

	var lateNull sql.NullInt32
	if in.LateAfterMins != nil {
		lateNull = sql.NullInt32{Int32: *in.LateAfterMins, Valid: true}
	}
	var schedNull sql.NullTime
	if in.ScheduledFor != nil {
		schedNull = sql.NullTime{Time: in.ScheduledFor.UTC(), Valid: true}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateAttendanceSession(ctx, sqlc.CreateAttendanceSessionParams{
		ClassID:         in.ClassID,
		OpenedBy:        in.Actor.UserID,
		OpensAt:         now,
		ClosesAt:        closesAt,
		SessionCodeHash: codeHash,
		LateAfterMins:   lateNull,
		ScheduledFor:    schedNull,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to open attendance session")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.Actor.UserID, "OPEN_SESSION", "attendance_session", &created.ID, nil, map[string]interface{}{
		"class_id":  in.ClassID.String(),
		"opens_at":  now,
		"closes_at": closesAt,
	}, "Attendance session opened"); err != nil {
		return nil, errors.DatabaseError("failed to log session open")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit session open")
	}

	dto := &SessionDTO{
		ID:          created.ID.String(),
		ClassID:     created.ClassID.String(),
		OpenedBy:    created.OpenedBy.String(),
		OpensAt:     created.OpensAt.UTC(),
		ClosesAt:    created.ClosesAt.UTC(),
		Status:      created.Status,
		SessionCode: code, // Returned once to the lecturer on creation
		CreatedAt:   created.CreatedAt.UTC(),
	}
	if created.LateAfterMins.Valid {
		v := created.LateAfterMins.Int32
		dto.LateAfterMins = &v
	}
	if created.ScheduledFor.Valid {
		t := created.ScheduledFor.Time.UTC()
		dto.ScheduledFor = &t
	}
	return dto, nil
}

func (s *Service) GetSession(ctx context.Context, actor ledger.Actor, sessionID uuid.UUID) (*SessionDTO, error) {
	sess, err := s.queries.GetAttendanceSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch attendance session")
	}

	if err := s.enforceSessionReadScope(ctx, actor, sess.ClassID, sess.DepartmentID, sess.LecturerID); err != nil {
		return nil, err
	}

	dto := &SessionDTO{
		ID:        sess.ID.String(),
		ClassID:   sess.ClassID.String(),
		OpenedBy:  sess.OpenedBy.String(),
		OpensAt:   sess.OpensAt.UTC(),
		ClosesAt:  sess.ClosesAt.UTC(),
		Status:    sess.Status,
		CreatedAt: sess.CreatedAt.UTC(),
	}
	if sess.LateAfterMins.Valid {
		v := sess.LateAfterMins.Int32
		dto.LateAfterMins = &v
	}
	if sess.ScheduledFor.Valid {
		t := sess.ScheduledFor.Time.UTC()
		dto.ScheduledFor = &t
	}
	if sess.ClosedAt.Valid {
		t := sess.ClosedAt.Time.UTC()
		dto.ClosedAt = &t
	}
	if sess.ClosedBy.Valid {
		v := sess.ClosedBy.UUID.String()
		dto.ClosedBy = &v
	}
	return dto, nil
}

func (s *Service) ListClassSessions(ctx context.Context, actor ledger.Actor, classID uuid.UUID) ([]SessionDTO, error) {
	cls, err := s.queries.GetClassDetailByID(ctx, classID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}
	if err := s.enforceSessionReadScope(ctx, actor, cls.ID, cls.DepartmentID, cls.LecturerID); err != nil {
		return nil, err
	}

	rows, err := s.queries.ListClassAttendanceSessions(ctx, classID)
	if err != nil {
		return nil, errors.DatabaseError("failed to list class sessions")
	}
	out := make([]SessionDTO, 0, len(rows))
	for _, r := range rows {
		dto := SessionDTO{
			ID:        r.ID.String(),
			ClassID:   r.ClassID.String(),
			OpenedBy:  r.OpenedBy.String(),
			OpensAt:   r.OpensAt.UTC(),
			ClosesAt:  r.ClosesAt.UTC(),
			Status:    r.Status,
			CreatedAt: r.CreatedAt.UTC(),
		}
		if r.LateAfterMins.Valid {
			v := r.LateAfterMins.Int32
			dto.LateAfterMins = &v
		}
		if r.ScheduledFor.Valid {
			t := r.ScheduledFor.Time.UTC()
			dto.ScheduledFor = &t
		}
		if r.ClosedAt.Valid {
			t := r.ClosedAt.Time.UTC()
			dto.ClosedAt = &t
		}
		if r.ClosedBy.Valid {
			v := r.ClosedBy.UUID.String()
			dto.ClosedBy = &v
		}
		out = append(out, dto)
	}
	return out, nil
}

func (s *Service) GetLiveStats(ctx context.Context, actor ledger.Actor, sessionID uuid.UUID) (*LiveStatsDTO, error) {
	sess, err := s.queries.GetAttendanceSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch session")
	}
	if err := s.enforceSessionManageScope(ctx, actor, sess.DepartmentID, sess.LecturerID); err != nil {
		return nil, err
	}

	stats, err := s.queries.GetSessionLiveStats(ctx, sqlc.GetSessionLiveStatsParams{
		SessionID: sessionID,
		ClassID:   sess.ClassID,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch live stats")
	}

	return &LiveStatsDTO{
		SessionID:     sessionID.String(),
		Status:        sess.Status,
		TotalEnrolled: stats.TotalEnrolled,
		CheckedIn:     stats.PresentCount + stats.LateCount,
		PresentCount:  stats.PresentCount,
		LateCount:     stats.LateCount,
		ExcusedCount:  stats.ExcusedCount,
		AbsentCount:   stats.AbsentCount,
		FlagCount:     stats.FlagCount,
	}, nil
}

func (s *Service) CheckIn(ctx context.Context, in CheckInInput) (map[string]interface{}, error) {
	// 1. Idempotency replay check
	if in.IdempotencyKey != "" {
		existing, err := s.queries.GetAttendanceLedgerByIdempotencyKey(ctx, sqlc.GetAttendanceLedgerByIdempotencyKeyParams{
			SessionID:      in.SessionID,
			ActorID:        in.StudentID,
			IdempotencyKey: sql.NullString{String: in.IdempotencyKey, Valid: true},
		})
		if err == nil {
			return map[string]interface{}{
				"idempotent_replay": true,
				"entry_id":          existing.ID.String(),
				"seq":               existing.Seq,
				"status":            existing.Status.String,
				"row_hash":          existing.RowHash,
				"created_at":        existing.CreatedAt.UTC(),
			}, nil
		} else if err != sql.ErrNoRows {
			return nil, errors.DatabaseError("failed to verify idempotency key")
		}
	}

	// 2. Bio completion check (PRD Section 4.2)
	prof, err := s.queries.GetProfileByUserID(ctx, in.StudentID)
	if err != nil || !prof.CompletedAt.Valid {
		return nil, errors.Custom(403, errors.CodeBioIncomplete, "profile bio and picture must be completed before checking in", nil)
	}

	// 3. Load session and validate window
	sess, err := s.queries.GetAttendanceSessionByID(ctx, in.SessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch attendance session")
	}

	now := time.Now().UTC()
	effectiveTime := now
	if in.ClientTimestamp != nil {
		clientTS := in.ClientTimestamp.UTC()
		if clientTS.After(now.Add(30 * time.Second)) {
			return nil, errors.Custom(400, errors.CodeOutsideWindow, "client_timestamp cannot be in the future", nil)
		}
		graceEnd := sess.ClosesAt.Add(time.Duration(s.reconnectGraceMins) * time.Minute)
		if now.After(graceEnd) {
			return nil, errors.Custom(400, errors.CodeOutsideWindow, "reconnection grace window has elapsed", nil)
		}
		effectiveTime = clientTS
	}

	if sess.Status == "CLOSED" && in.ClientTimestamp == nil {
		return nil, errors.Custom(400, errors.CodeSessionClosed, "attendance session is closed", nil)
	}
	if sess.Status == "CLOSED" && now.After(sess.ClosesAt.Add(time.Duration(s.reconnectGraceMins)*time.Minute)) {
		return nil, errors.Custom(400, errors.CodeSessionClosed, "attendance session is closed", nil)
	}
	if effectiveTime.Before(sess.OpensAt) || effectiveTime.After(sess.ClosesAt) {
		return nil, errors.Custom(400, errors.CodeOutsideWindow, "check-in is outside the session window", map[string]interface{}{
			"opens_at":  sess.OpensAt.UTC(),
			"closes_at": sess.ClosesAt.UTC(),
		})
	}

	// 4. Verify enrolment
	enrolled, err := s.queries.IsStudentEnrolled(ctx, sqlc.IsStudentEnrolledParams{
		ClassID:   sess.ClassID,
		StudentID: in.StudentID,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to verify class enrolment")
	}
	if !enrolled {
		return nil, errors.Custom(403, errors.CodeNotEnrolled, "student is not enrolled in this class", nil)
	}

	// 5. Duplicate check-in guard
	checkedIn, err := s.queries.HasStudentCheckedIn(ctx, sqlc.HasStudentCheckedInParams{
		SessionID: in.SessionID,
		StudentID: in.StudentID,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to check duplicate check-in")
	}
	if checkedIn {
		return nil, errors.Custom(409, errors.CodeAlreadyCheckedIn, "student has already checked in to this session", nil)
	}

	// 6. Verify session code
	if !VerifySessionCode(strings.TrimSpace(in.SessionCode), sess.SessionCodeHash, s.signingSecret) {
		s.recordFraudFlag(ctx, in.SessionID, in.StudentID, in.DeviceID, in.Lat, in.Lng, "invalid_session_code")
		return nil, errors.Custom(400, errors.CodeInvalidSessionCode, "invalid session code", nil)
	}

	// 7 & 8. Verify venue QR payload and GPS geofence if venue is attached
	if sess.VenueID.Valid {
		venue, err := s.queries.GetVenueByID(ctx, sess.VenueID.UUID)
		if err != nil {
			return nil, errors.DatabaseError("failed to fetch class venue")
		}
		if !orgs.VerifyVenueQR(in.VenueQRPayload, venue.ID.String(), s.signingSecretForVenue(venue.QrSecret)) {
			s.recordFraudFlag(ctx, in.SessionID, in.StudentID, in.DeviceID, in.Lat, in.Lng, "invalid_venue_qr")
			return nil, errors.Custom(400, errors.CodeInvalidVenueQR, "invalid or forged venue QR payload", nil)
		}

		if venue.Lat.Valid && venue.Lng.Valid {
			if in.Lat == nil || in.Lng == nil {
				s.recordFraudFlag(ctx, in.SessionID, in.StudentID, in.DeviceID, nil, nil, "missing_gps_coordinates")
				return nil, errors.Custom(400, errors.CodeOutsideVenueRadius, "GPS coordinates are required for this venue", nil)
			}
			settings, err := s.queries.GetSchoolSettings(ctx)
			if err != nil {
				return nil, errors.DatabaseError("failed to load school settings")
			}
			radius := float64(50)
			if venue.RadiusM.Valid {
				radius = float64(venue.RadiusM.Int32)
			}
			allowed := radius + float64(settings.GpsLeniencyM)
			dist := HaversineMeters(*in.Lat, *in.Lng, venue.Lat.Float64, venue.Lng.Float64)
			if dist > allowed {
				s.recordFraudFlag(ctx, in.SessionID, in.StudentID, in.DeviceID, in.Lat, in.Lng, fmt.Sprintf("outside_venue_radius:%.1fm>%.1fm", dist, allowed))
				return nil, errors.Custom(400, errors.CodeOutsideVenueRadius, "location is outside the venue radius", map[string]interface{}{
					"distance_m": math.Round(dist*10) / 10,
					"allowed_m":  allowed,
				})
			}
		}
	}

	// 9. Verify registered device binding
	activeDev, err := s.queries.GetActiveDeviceByUser(ctx, in.StudentID)
	if err == sql.ErrNoRows || (err == nil && activeDev.DeviceID != in.DeviceID) {
		s.recordFraudFlag(ctx, in.SessionID, in.StudentID, in.DeviceID, in.Lat, in.Lng, "unregistered_device")
		return nil, errors.Custom(403, errors.CodeUnregisteredDevice, "check-in must be submitted from your registered device", nil)
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify registered device")
	}

	// 10. Verify device has not been used by another student in this session
	sharedDevice, err := s.queries.DeviceUsedByOtherStudentInSession(ctx, sqlc.DeviceUsedByOtherStudentInSessionParams{
		SessionID: in.SessionID,
		DeviceID:  sql.NullString{String: in.DeviceID, Valid: true},
		StudentID: in.StudentID,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to check shared device usage")
	}
	if sharedDevice {
		s.recordFraudFlag(ctx, in.SessionID, in.StudentID, in.DeviceID, in.Lat, in.Lng, "shared_device_proxy_suspected")
		return nil, errors.Custom(409, errors.CodeDeviceAlreadyUsed, "this device has already checked in another student in this session", nil)
	}

	// 11. Compute PRESENT vs LATE status and append CHECK_IN in transaction
	status := "PRESENT"
	if sess.LateAfterMins.Valid && sess.LateAfterMins.Int32 > 0 {
		lateCutoff := sess.OpensAt.Add(time.Duration(sess.LateAfterMins.Int32) * time.Minute)
		if effectiveTime.After(lateCutoff) {
			status = "LATE"
		}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start check-in transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var clientTSNull sql.NullTime
	if in.ClientTimestamp != nil {
		clientTSNull = sql.NullTime{Time: in.ClientTimestamp.UTC(), Valid: true}
	}
	var idemNull sql.NullString
	if in.IdempotencyKey != "" {
		idemNull = sql.NullString{String: in.IdempotencyKey, Valid: true}
	}
	var latNull, lngNull sql.NullFloat64
	if in.Lat != nil {
		latNull = sql.NullFloat64{Float64: *in.Lat, Valid: true}
	}
	if in.Lng != nil {
		lngNull = sql.NullFloat64{Float64: *in.Lng, Valid: true}
	}

	inserted, err := s.ledgerSvc.AppendAttendanceEntry(ctx, qtx, ledger.AppendEntryParams{
		SessionID:       in.SessionID,
		StudentID:       in.StudentID,
		EntryType:       "CHECK_IN",
		Status:          sql.NullString{String: status, Valid: true},
		ActorID:         in.StudentID,
		ActorRole:       sqlc.UserRoleSTUDENT,
		Source:          "STUDENT_APP",
		DeviceID:        sql.NullString{String: in.DeviceID, Valid: true},
		Lat:             latNull,
		Lng:             lngNull,
		ClientTimestamp: clientTSNull,
		IdempotencyKey:  idemNull,
	})
	if err != nil {
		if strings.Contains(err.Error(), "idx_attendance_ledger_checkin_unique") {
			return nil, errors.Custom(409, errors.CodeAlreadyCheckedIn, "student has already checked in to this session", nil)
		}
		if strings.Contains(err.Error(), "idx_attendance_ledger_idempotency") && in.IdempotencyKey != "" {
			if replay, rErr := s.queries.GetAttendanceLedgerByIdempotencyKey(ctx, sqlc.GetAttendanceLedgerByIdempotencyKeyParams{
				SessionID:      in.SessionID,
				ActorID:        in.StudentID,
				IdempotencyKey: sql.NullString{String: in.IdempotencyKey, Valid: true},
			}); rErr == nil {
				return map[string]interface{}{
					"idempotent_replay": true,
					"entry_id":          replay.ID.String(),
					"seq":               replay.Seq,
					"status":            replay.Status.String,
					"row_hash":          replay.RowHash,
					"created_at":        replay.CreatedAt.UTC(),
				}, nil
			}
		}
		return nil, errors.DatabaseError("failed to record check-in")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit check-in")
	}

	return map[string]interface{}{
		"entry_id":   inserted.ID.String(),
		"seq":        inserted.Seq,
		"session_id": inserted.SessionID.String(),
		"student_id": inserted.StudentID.String(),
		"status":     inserted.Status.String,
		"row_hash":   inserted.RowHash,
		"created_at": inserted.CreatedAt.UTC(),
	}, nil
}

func (s *Service) ManualMarks(ctx context.Context, actor ledger.Actor, sessionID uuid.UUID, items []ManualMarkItem, idempotencyKey string) ([]map[string]interface{}, error) {
	sess, err := s.queries.GetAttendanceSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch session")
	}

	if err := s.enforceSessionManageScope(ctx, actor, sess.DepartmentID, sess.LecturerID); err != nil {
		return nil, err
	}

	if actor.Role == models.RoleLecturer && sess.Status == "CLOSED" {
		settings, err := s.queries.GetSchoolSettings(ctx)
		if err != nil {
			return nil, errors.DatabaseError("failed to load school settings")
		}
		windowEnd := sess.OpensAt.Add(time.Duration(settings.LecturerCorrectionWindowDays) * 24 * time.Hour)
		if time.Now().UTC().After(windowEnd) {
			return nil, errors.Custom(403, errors.CodeCorrectionWindowExpired, "lecturer manual-mark window has expired", nil)
		}
	}

	if idempotencyKey != "" && len(items) == 1 {
		if replay, err := s.queries.GetAttendanceLedgerByIdempotencyKey(ctx, sqlc.GetAttendanceLedgerByIdempotencyKeyParams{
			SessionID:      sessionID,
			ActorID:        actor.UserID,
			IdempotencyKey: sql.NullString{String: idempotencyKey, Valid: true},
		}); err == nil {
			return []map[string]interface{}{{
				"idempotent_replay": true,
				"entry_id":          replay.ID.String(),
				"seq":               replay.Seq,
				"student_id":        replay.StudentID.String(),
				"status":            replay.Status.String,
				"row_hash":          replay.RowHash,
			}}, nil
		}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	results := make([]map[string]interface{}, 0, len(items))
	for i, item := range items {
		enrolled, err := qtx.IsStudentEnrolled(ctx, sqlc.IsStudentEnrolledParams{
			ClassID:   sess.ClassID,
			StudentID: item.StudentID,
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check enrolment")
		}
		if !enrolled {
			return nil, errors.Custom(403, errors.CodeNotEnrolled, fmt.Sprintf("student %s is not enrolled in this class", item.StudentID), nil)
		}

		var idemNull sql.NullString
		if idempotencyKey != "" {
			key := idempotencyKey
			if len(items) > 1 {
				key = fmt.Sprintf("%s:%d", idempotencyKey, i)
			}
			idemNull = sql.NullString{String: key, Valid: true}
		}
		reason := item.Reason
		if reason == "" {
			reason = "Manual mark by lecturer"
		}

		inserted, err := s.ledgerSvc.AppendAttendanceEntry(ctx, qtx, ledger.AppendEntryParams{
			SessionID:      sessionID,
			StudentID:      item.StudentID,
			EntryType:      "MANUAL_MARK",
			Status:         sql.NullString{String: item.Status, Valid: true},
			Reason:         sql.NullString{String: reason, Valid: true},
			ActorID:        actor.UserID,
			ActorRole:      sqlc.UserRole(actor.Role),
			Source:         "LECTURER_MANUAL",
			IdempotencyKey: idemNull,
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to append manual mark")
		}
		results = append(results, map[string]interface{}{
			"entry_id":   inserted.ID.String(),
			"seq":        inserted.Seq,
			"student_id": inserted.StudentID.String(),
			"status":     inserted.Status.String,
			"row_hash":   inserted.RowHash,
		})
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit manual marks")
	}
	return results, nil
}

func (s *Service) SpotCheck(ctx context.Context, actor ledger.Actor, sessionID uuid.UUID, count int32) ([]SpotCheckStudentDTO, error) {
	sess, err := s.queries.GetAttendanceSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch session")
	}
	if err := s.enforceSessionManageScope(ctx, actor, sess.DepartmentID, sess.LecturerID); err != nil {
		return nil, err
	}

	if count <= 0 || count > 50 {
		count = 5
	}

	rows, err := s.queries.ListRandomCheckedInStudentsForSpotCheck(ctx, sqlc.ListRandomCheckedInStudentsForSpotCheckParams{
		SessionID: sessionID,
		Limit:     count,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to sample students for spot-check")
	}

	out := make([]SpotCheckStudentDTO, 0, len(rows))
	for _, r := range rows {
		item := SpotCheckStudentDTO{
			StudentID:     r.StudentID.String(),
			LedgerEntryID: r.LedgerEntryID.String(),
			FirstName:     r.FirstName,
			LastName:      r.LastName,
			Status:        r.Status.String,
		}
		if r.MatricNo.Valid {
			v := r.MatricNo.String
			item.MatricNo = &v
		}
		if r.PictureUrl.Valid && r.PictureUrl.String != "" {
			signed := s.picStorage.SignURL(r.PictureUrl.String, 30*time.Minute)
			item.PictureURL = &signed
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) RecordSpotCheckResult(ctx context.Context, actor ledger.Actor, sessionID uuid.UUID, results []SpotCheckResultItem) (map[string]interface{}, error) {
	sess, err := s.queries.GetAttendanceSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch session")
	}
	if err := s.enforceSessionManageScope(ctx, actor, sess.DepartmentID, sess.LecturerID); err != nil {
		return nil, err
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	voidedCount := 0
	confirmedCount := 0
	for _, item := range results {
		entry, err := qtx.GetAttendanceLedgerEntryByID(ctx, item.LedgerEntryID)
		if err == sql.ErrNoRows {
			return nil, errors.NotFound("attendance ledger entry not found")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to fetch attendance ledger entry")
		}
		if entry.SessionID != sessionID || entry.StudentID != item.StudentID || (entry.EntryType != "CHECK_IN" && entry.EntryType != "MANUAL_MARK") {
			return nil, errors.BadRequest("ledger entry must be a check-in or manual mark for this student and session", nil)
		}
		voided, err := qtx.IsLedgerEntryVoided(ctx, uuid.NullUUID{UUID: item.LedgerEntryID, Valid: true})
		if err != nil {
			return nil, errors.DatabaseError("failed to check whether attendance entry was voided")
		}
		if voided {
			return nil, errors.Conflict("attendance ledger entry has already been voided", nil)
		}
		if item.Present {
			confirmedCount++
			continue
		}
		reason := item.Reason
		if reason == "" {
			reason = "Failed lecturer spot-check: student not physically present"
		}

		voidEntry, err := s.ledgerSvc.AppendAttendanceEntry(ctx, qtx, ledger.AppendEntryParams{
			SessionID:  sessionID,
			StudentID:  item.StudentID,
			EntryType:  "VOID",
			CorrectsID: uuid.NullUUID{UUID: item.LedgerEntryID, Valid: true},
			Reason:     sql.NullString{String: reason, Valid: true},
			ActorID:    actor.UserID,
			ActorRole:  sqlc.UserRole(actor.Role),
			Source:     "SPOT_CHECK",
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to void entry during spot-check")
		}

		if _, err := s.ledgerSvc.AppendAttendanceEntry(ctx, qtx, ledger.AppendEntryParams{
			SessionID:  sessionID,
			StudentID:  item.StudentID,
			EntryType:  "FLAG",
			CorrectsID: uuid.NullUUID{UUID: item.LedgerEntryID, Valid: true},
			Reason:     sql.NullString{String: reason, Valid: true},
			ActorID:    actor.UserID,
			ActorRole:  sqlc.UserRole(actor.Role),
			Source:     "SPOT_CHECK",
		}); err != nil {
			return nil, errors.DatabaseError("failed to flag entry during spot-check")
		}

		if err := s.ledgerSvc.EmitDomainEvent(ctx, qtx, "ATTENDANCE_VOIDED", &item.StudentID, map[string]interface{}{
			"session_id":      sessionID.String(),
			"void_entry_id":   voidEntry.ID.String(),
			"target_entry_id": item.LedgerEntryID.String(),
			"reason":          reason,
		}); err != nil {
			return nil, errors.DatabaseError("failed to emit spot-check notification event")
		}
		voidedCount++
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit spot-check results")
	}

	return map[string]interface{}{
		"session_id":      sessionID.String(),
		"confirmed_count": confirmedCount,
		"voided_count":    voidedCount,
	}, nil
}

func (s *Service) CloseSession(ctx context.Context, actor *ledger.Actor, sessionID uuid.UUID) (map[string]interface{}, error) {
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	sess, err := qtx.GetAttendanceSessionForUpdate(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("attendance session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to lock attendance session")
	}

	if actor != nil {
		if err := s.enforceSessionManageScope(ctx, *actor, sess.DepartmentID, sess.LecturerID); err != nil {
			return nil, err
		}
	}

	if sess.Status == "CLOSED" {
		return map[string]interface{}{
			"session_id":     sess.ID.String(),
			"status":         "CLOSED",
			"already_closed": true,
			"absent_marked":  0,
		}, nil
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	var closedBy uuid.NullUUID
	actorIDForLedger := sess.OpenedBy
	actorRoleForLedger := sqlc.UserRoleLECTURER
	if actor != nil {
		closedBy = uuid.NullUUID{UUID: actor.UserID, Valid: true}
		actorIDForLedger = actor.UserID
		actorRoleForLedger = sqlc.UserRole(actor.Role)
	}

	if _, err := qtx.CloseAttendanceSession(ctx, sqlc.CloseAttendanceSessionParams{
		ID:       sessionID,
		ClosedAt: sql.NullTime{Time: now, Valid: true},
		ClosedBy: closedBy,
	}); err != nil {
		return nil, errors.DatabaseError("failed to close attendance session")
	}

	missingStudents, err := qtx.ListEnrolledStudentsWithoutStatus(ctx, sqlc.ListEnrolledStudentsWithoutStatusParams{
		SessionID: sessionID,
		ClassID:   sess.ClassID,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to query absent students")
	}

	for _, studentID := range missingStudents {
		if _, err := s.ledgerSvc.AppendAttendanceEntry(ctx, qtx, ledger.AppendEntryParams{
			SessionID: sessionID,
			StudentID: studentID,
			EntryType: "MANUAL_MARK",
			Status:    sql.NullString{String: "ABSENT", Valid: true},
			Reason:    sql.NullString{String: "No check-in recorded before session close", Valid: true},
			ActorID:   actorIDForLedger,
			ActorRole: actorRoleForLedger,
			Source:    "SYSTEM_CLOSE",
		}); err != nil {
			return nil, errors.DatabaseError("failed to write absent entry on session close")
		}
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorIDForLedger, "CLOSE_SESSION", "attendance_session", &sessionID, nil, map[string]interface{}{
		"absent_marked": len(missingStudents),
	}, "Attendance session closed"); err != nil {
		return nil, errors.DatabaseError("failed to record session close activity")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit session close")
	}

	return map[string]interface{}{
		"session_id":    sessionID.String(),
		"status":        "CLOSED",
		"closed_at":     now,
		"absent_marked": len(missingStudents),
	}, nil
}

func (s *Service) CloseExpiredSessions(ctx context.Context) (int, error) {
	ids, err := s.queries.ListExpiredOpenSessionIDs(ctx, int32(s.reconnectGraceMins))
	if err != nil {
		return 0, err
	}
	closed := 0
	for _, id := range ids {
		if _, err := s.CloseSession(ctx, nil, id); err != nil {
			logger.Error("Auto-close session failed", "session_id", id.String(), "error", err.Error())
			continue
		}
		closed++
	}
	return closed, nil
}

func (s *Service) StartAutoCloseWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if closed, err := s.CloseExpiredSessions(ctx); err != nil {
					logger.Error("Auto-close worker query error", "error", err.Error())
				} else if closed > 0 {
					logger.Info("Auto-closed expired attendance sessions", "count", closed)
				}
			}
		}
	}()
}

func (s *Service) GetMyAttendance(ctx context.Context, studentID uuid.UUID, classID *uuid.UUID, cursorSeq *int64, limit int32) (map[string]interface{}, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	var classNull uuid.NullUUID
	if classID != nil {
		classNull = uuid.NullUUID{UUID: *classID, Valid: true}
	}
	var curNull sql.NullInt64
	if cursorSeq != nil {
		curNull = sql.NullInt64{Int64: *cursorSeq, Valid: true}
	}

	records, err := s.queries.ListStudentAttendanceHistoryCursor(ctx, sqlc.ListStudentAttendanceHistoryCursorParams{
		StudentID: studentID,
		ClassID:   classNull,
		CursorSeq: curNull,
		PageLimit: limit + 1,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch attendance history")
	}

	hasMore := false
	if int32(len(records)) > limit {
		hasMore = true
		records = records[:limit]
	}

	history := make([]map[string]interface{}, 0, len(records))
	var nextCursor *int64
	for _, r := range records {
		history = append(history, map[string]interface{}{
			"seq":             r.Seq,
			"ledger_entry_id": r.LedgerEntryID.String(),
			"session_id":      r.SessionID.String(),
			"class_id":        r.ClassID.String(),
			"course_code":     r.CourseCode,
			"course_title":    r.CourseTitle,
			"semester":        r.Semester,
			"entry_type":      r.EntryType,
			"status":          r.Status.String,
			"session_status":  r.SessionStatus,
			"opens_at":        r.OpensAt.UTC(),
			"closes_at":       r.ClosesAt.UTC(),
			"recorded_at":     r.CreatedAt.UTC(),
		})
		seq := r.Seq
		nextCursor = &seq
	}

	summaryRows, err := s.queries.ListStudentClassSummaries(ctx, studentID)
	if err != nil {
		return nil, errors.DatabaseError("failed to compute class attendance summaries")
	}

	summaries := make([]map[string]interface{}, 0, len(summaryRows))
	for _, r := range summaryRows {
		attended := r.PresentCount
		if r.CountLateAsPresent {
			attended += r.LateCount
		}
		if r.CountExcusedAsPresent {
			attended += r.ExcusedCount
		}
		pct := 100.0
		if r.TotalClosedSessions > 0 {
			pct = math.Round((float64(attended)/float64(r.TotalClosedSessions))*10000) / 100
		}
		summaries = append(summaries, map[string]interface{}{
			"class_id":              r.ClassID.String(),
			"course_id":             r.CourseID.String(),
			"course_code":           r.CourseCode,
			"course_title":          r.CourseTitle,
			"semester":              r.Semester,
			"total_closed_sessions": r.TotalClosedSessions,
			"present_count":         r.PresentCount,
			"late_count":            r.LateCount,
			"excused_count":         r.ExcusedCount,
			"absent_count":          r.AbsentCount,
			"attendance_pct":        pct,
			"threshold_pct":         r.ThresholdPct,
			"eligible":              pct >= float64(r.ThresholdPct),
		})
	}

	resp := map[string]interface{}{
		"summaries": summaries,
		"records":   history,
		"has_more":  hasMore,
	}
	if hasMore && nextCursor != nil {
		resp["next_cursor"] = *nextCursor
	}
	return resp, nil
}

// GetNearbyClasses returns currently OPEN enrolled sessions within discoveryRadiusM of (lat, lng).
// Location is processed ephemerally and never persisted; secrets/codes are never exposed.
func (s *Service) GetNearbyClasses(ctx context.Context, studentID uuid.UUID, lat, lng, discoveryRadiusM float64) ([]NearbyClassDTO, error) {
	settings, err := s.queries.GetSchoolSettings(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to load school settings")
	}

	rows, err := s.queries.ListStudentOpenEnrolledSessionsWithVenue(ctx, studentID)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch open enrolled sessions")
	}

	nearby := make([]NearbyClassDTO, 0)
	for _, r := range rows {
		if !r.VenueLat.Valid || !r.VenueLng.Valid {
			continue
		}
		dist := HaversineMeters(lat, lng, r.VenueLat.Float64, r.VenueLng.Float64)

		venueRad := float64(50)
		if r.VenueRadiusM.Valid && r.VenueRadiusM.Int32 > 0 {
			venueRad = float64(r.VenueRadiusM.Int32)
		}
		checkinRadius := venueRad + float64(settings.GpsLeniencyM)
		effectiveDiscovery := math.Max(discoveryRadiusM, checkinRadius)
		if dist > effectiveDiscovery {
			continue
		}

		dto := NearbyClassDTO{
			SessionID:        r.SessionID.String(),
			ClassID:          r.ClassID.String(),
			CourseID:         r.CourseID.String(),
			CourseCode:       r.CourseCode,
			CourseTitle:      r.CourseTitle,
			Semester:         r.Semester,
			LecturerName:     fmt.Sprint(r.LecturerName),
			VenueID:          r.VenueID.String(),
			VenueName:        r.VenueName,
			DistanceM:        math.Round(dist*10) / 10,
			CheckInRadiusM:   checkinRadius,
			InCheckInRange:   dist <= checkinRadius,
			OpensAt:          r.OpensAt.UTC(),
			ClosesAt:         r.ClosesAt.UTC(),
			AlreadyCheckedIn: r.AlreadyCheckedIn,
		}
		if r.ClassTitle.Valid {
			v := r.ClassTitle.String
			dto.ClassTitle = &v
		}
		nearby = append(nearby, dto)
	}

	sort.Slice(nearby, func(i, j int) bool {
		return nearby[i].DistanceM < nearby[j].DistanceM
	})
	return nearby, nil
}

func (s *Service) recordFraudFlag(ctx context.Context, sessionID, studentID uuid.UUID, deviceID string, lat, lng *float64, reason string) {
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var devNull sql.NullString
	if deviceID != "" {
		devNull = sql.NullString{String: deviceID, Valid: true}
	}
	var latNull, lngNull sql.NullFloat64
	if lat != nil {
		latNull = sql.NullFloat64{Float64: *lat, Valid: true}
	}
	if lng != nil {
		lngNull = sql.NullFloat64{Float64: *lng, Valid: true}
	}

	_, err = s.ledgerSvc.AppendAttendanceEntry(ctx, qtx, ledger.AppendEntryParams{
		SessionID: sessionID,
		StudentID: studentID,
		EntryType: "FLAG",
		Reason:    sql.NullString{String: reason, Valid: true},
		ActorID:   studentID,
		ActorRole: sqlc.UserRoleSTUDENT,
		Source:    "SYSTEM",
		DeviceID:  devNull,
		Lat:       latNull,
		Lng:       lngNull,
	})
	if err == nil {
		_ = tx.Commit()
	}
}

func (s *Service) signingSecretForVenue(venueSecret string) string {
	if venueSecret != "" {
		return venueSecret
	}
	return s.signingSecret
}

func (s *Service) enforceSessionReadScope(ctx context.Context, actor ledger.Actor, classID, deptID, lecturerID uuid.UUID) error {
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
		return nil
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || dept.ID != deptID {
			return errors.Forbidden("HOD can only view sessions in their department")
		}
		return nil
	case models.RoleLecturer:
		if lecturerID != actor.UserID {
			return errors.Forbidden("lecturer can only view sessions for their own classes")
		}
		return nil
	case models.RoleStudent:
		enrolled, err := s.queries.IsStudentEnrolled(ctx, sqlc.IsStudentEnrolledParams{
			ClassID:   classID,
			StudentID: actor.UserID,
		})
		if err != nil || !enrolled {
			return errors.Forbidden("student is not enrolled in this class")
		}
		return nil
	default:
		return errors.Forbidden("insufficient permissions")
	}
}

func (s *Service) enforceSessionManageScope(ctx context.Context, actor ledger.Actor, deptID, lecturerID uuid.UUID) error {
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
		return nil
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || dept.ID != deptID {
			return errors.Forbidden("HOD can only manage sessions in their department")
		}
		return nil
	case models.RoleLecturer:
		if lecturerID != actor.UserID {
			return errors.Forbidden("lecturer can only manage sessions for their own classes")
		}
		return nil
	default:
		return errors.Forbidden("insufficient permissions")
	}
}
