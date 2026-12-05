package classes

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/ledger"
	"github.com/icekidtech/attendee/internal/models"
)

type Service struct {
	database  *db.DB
	queries   *sqlc.Queries
	ledgerSvc *ledger.Service
}

func NewService(database *db.DB, ledgerSvc *ledger.Service) *Service {
	return &Service{
		database:  database,
		queries:   sqlc.New(database.DB),
		ledgerSvc: ledgerSvc,
	}
}

type ScheduleSlot struct {
	Weekday   string `json:"weekday"`    // MON, TUE, WED, THU, FRI, SAT, SUN (or 0-6)
	StartTime string `json:"start_time"` // HH:MM
	EndTime   string `json:"end_time"`   // HH:MM
}

type ClassDTO struct {
	ID           string          `json:"id"`
	CourseID     string          `json:"course_id"`
	CourseCode   string          `json:"course_code"`
	CourseTitle  string          `json:"course_title"`
	DepartmentID string          `json:"department_id"`
	LecturerID   string          `json:"lecturer_id"`
	LecturerName string          `json:"lecturer_name"`
	VenueID      *string         `json:"venue_id,omitempty"`
	VenueName    *string         `json:"venue_name,omitempty"`
	Title        *string         `json:"title,omitempty"`
	Semester     string          `json:"semester"`
	Schedule     json.RawMessage `json:"schedule"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type EnrolmentDTO struct {
	ClassID    string    `json:"class_id"`
	StudentID  string    `json:"student_id"`
	FirstName  string    `json:"first_name"`
	LastName   string    `json:"last_name"`
	OtherNames *string   `json:"other_names,omitempty"`
	Email      string    `json:"email"`
	MatricNo   *string   `json:"matric_no,omitempty"`
	IsActive   bool      `json:"is_active"`
	EnrolledAt time.Time `json:"enrolled_at"`
}

type EnrolmentHistoryDTO struct {
	Seq       int64     `json:"seq"`
	ID        string    `json:"id"`
	ClassID   string    `json:"class_id"`
	StudentID string    `json:"student_id"`
	FirstName string    `json:"first_name"`
	LastName  string    `json:"last_name"`
	Email     string    `json:"email"`
	MatricNo  *string   `json:"matric_no,omitempty"`
	Action    string    `json:"action"`
	ActorID   string    `json:"actor_id"`
	Reason    *string   `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateClassInput struct {
	ActorID    uuid.UUID
	ActorRole  models.UserRole
	CourseID   uuid.UUID
	LecturerID uuid.UUID
	VenueID    *uuid.UUID
	Title      *string
	Semester   string
	Schedule   []ScheduleSlot
}

type UpdateClassInput struct {
	ActorID    uuid.UUID
	ActorRole  models.UserRole
	ClassID    uuid.UUID
	LecturerID *uuid.UUID
	VenueID    *uuid.UUID
	Title      *string
	Semester   *string
	Schedule   []ScheduleSlot
}

func validateSchedule(slots []ScheduleSlot) (json.RawMessage, error) {
	if len(slots) == 0 {
		return nil, errors.BadRequest("schedule must contain at least one slot", nil)
	}
	validDays := map[string]bool{
		"MON": true, "TUE": true, "WED": true, "THU": true, "FRI": true, "SAT": true, "SUN": true,
		"MONDAY": true, "TUESDAY": true, "WEDNESDAY": true, "THURSDAY": true, "FRIDAY": true, "SATURDAY": true, "SUNDAY": true,
		"0": true, "1": true, "2": true, "3": true, "4": true, "5": true, "6": true,
	}
	for i, s := range slots {
		day := strings.ToUpper(strings.TrimSpace(s.Weekday))
		if !validDays[day] {
			return nil, errors.BadRequest(fmt.Sprintf("invalid weekday at schedule[%d]: %q", i, s.Weekday), nil)
		}
		if _, err := time.Parse("15:04", s.StartTime); err != nil {
			return nil, errors.BadRequest(fmt.Sprintf("invalid start_time at schedule[%d] (HH:MM expected)", i), nil)
		}
		if _, err := time.Parse("15:04", s.EndTime); err != nil {
			return nil, errors.BadRequest(fmt.Sprintf("invalid end_time at schedule[%d] (HH:MM expected)", i), nil)
		}
		slots[i].Weekday = day
	}
	raw, err := json.Marshal(slots)
	if err != nil {
		return nil, errors.InternalError("failed to serialize schedule")
	}
	return raw, nil
}

func (s *Service) ListClasses(ctx context.Context, actor ledger.Actor, departmentID, lecturerID, courseID *uuid.UUID, semester *string) ([]ClassDTO, error) {
	if actor.Role == models.RoleStudent {
		rows, err := s.queries.ListEnrolledClassesForStudent(ctx, actor.UserID)
		if err != nil {
			return nil, errors.DatabaseError("failed to list student classes")
		}
		out := make([]ClassDTO, 0, len(rows))
		for _, r := range rows {
			out = append(out, classDetailFromStudentRow(r))
		}
		return out, nil
	}

	params := sqlc.ListClassesParams{}
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
		if departmentID != nil {
			params.DepartmentID = uuid.NullUUID{UUID: *departmentID, Valid: true}
		}
		if lecturerID != nil {
			params.LecturerID = uuid.NullUUID{UUID: *lecturerID, Valid: true}
		}
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil {
			return nil, errors.Forbidden("HOD must be assigned to a department")
		}
		params.DepartmentID = uuid.NullUUID{UUID: dept.ID, Valid: true}
		if lecturerID != nil {
			params.LecturerID = uuid.NullUUID{UUID: *lecturerID, Valid: true}
		}
	case models.RoleLecturer:
		params.LecturerID = uuid.NullUUID{UUID: actor.UserID, Valid: true}
	default:
		return nil, errors.Forbidden("insufficient permissions")
	}

	if courseID != nil {
		params.CourseID = uuid.NullUUID{UUID: *courseID, Valid: true}
	}
	if semester != nil && *semester != "" {
		params.Semester = sql.NullString{String: *semester, Valid: true}
	}

	rows, err := s.queries.ListClasses(ctx, params)
	if err != nil {
		return nil, errors.DatabaseError("failed to list classes")
	}
	out := make([]ClassDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, classDetailFromListRow(r))
	}
	return out, nil
}

func (s *Service) GetClass(ctx context.Context, actor ledger.Actor, classID uuid.UUID) (*ClassDTO, error) {
	r, err := s.queries.GetClassDetailByID(ctx, classID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}

	if err := s.enforceClassReadScope(ctx, actor, r.ID, r.DepartmentID, r.LecturerID); err != nil {
		return nil, err
	}

	dto := classDetailFromRow(r)
	return &dto, nil
}

func (s *Service) CreateClass(ctx context.Context, in CreateClassInput) (*ClassDTO, error) {
	course, err := s.queries.GetCourseByID(ctx, in.CourseID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("course not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch course")
	}

	switch in.ActorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: in.ActorID, Valid: true})
		if err != nil || dept.ID != course.DepartmentID {
			return nil, errors.Forbidden("HOD can only create classes for courses in their own department")
		}
	default:
		return nil, errors.Forbidden("only Super Admin or HOD can create classes")
	}

	lect, err := s.queries.GetUserByID(ctx, in.LecturerID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("lecturer not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify lecturer")
	}
	if !lect.IsActive || (lect.Role != sqlc.UserRoleLECTURER && lect.Role != sqlc.UserRoleHOD && lect.Role != sqlc.UserRoleADMIN) {
		return nil, errors.BadRequest("lecturer_id must belong to an active LECTURER or HOD user", nil)
	}

	var venueNull uuid.NullUUID
	if in.VenueID != nil {
		if _, err := s.queries.GetVenueByID(ctx, *in.VenueID); err == sql.ErrNoRows {
			return nil, errors.NotFound("venue not found")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify venue")
		}
		venueNull = uuid.NullUUID{UUID: *in.VenueID, Valid: true}
	}

	schedJSON, err := validateSchedule(in.Schedule)
	if err != nil {
		return nil, err
	}

	var titleNull sql.NullString
	if in.Title != nil && *in.Title != "" {
		titleNull = sql.NullString{String: *in.Title, Valid: true}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateClass(ctx, sqlc.CreateClassParams{
		CourseID:   in.CourseID,
		LecturerID: in.LecturerID,
		VenueID:    venueNull,
		Title:      titleNull,
		Semester:   in.Semester,
		Schedule:   schedJSON,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create class")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.ActorID, "CREATE", "class", &created.ID, nil, map[string]interface{}{
		"course_id":   created.CourseID.String(),
		"lecturer_id": created.LecturerID.String(),
		"semester":    created.Semester,
	}, "Class created"); err != nil {
		return nil, errors.DatabaseError("failed to log class creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	detail, err := s.queries.GetClassDetailByID(ctx, created.ID)
	if err != nil {
		return nil, errors.DatabaseError("failed to load created class")
	}
	dto := classDetailFromRow(detail)
	return &dto, nil
}

func (s *Service) UpdateClass(ctx context.Context, in UpdateClassInput) (*ClassDTO, error) {
	cur, err := s.queries.GetClassDetailByID(ctx, in.ClassID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}

	switch in.ActorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: in.ActorID, Valid: true})
		if err != nil || dept.ID != cur.DepartmentID {
			return nil, errors.Forbidden("HOD can only update classes in their own department")
		}
	case models.RoleLecturer:
		if cur.LecturerID != in.ActorID {
			return nil, errors.Forbidden("lecturer can only update their own classes")
		}
		if in.LecturerID != nil && *in.LecturerID != cur.LecturerID {
			return nil, errors.Forbidden("lecturer cannot reassign class ownership")
		}
	default:
		return nil, errors.Forbidden("insufficient permissions")
	}

	var lectNull uuid.NullUUID
	if in.LecturerID != nil {
		lect, err := s.queries.GetUserByID(ctx, *in.LecturerID)
		if err == sql.ErrNoRows {
			return nil, errors.NotFound("lecturer not found")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify lecturer")
		}
		if !lect.IsActive || (lect.Role != sqlc.UserRoleLECTURER && lect.Role != sqlc.UserRoleHOD && lect.Role != sqlc.UserRoleADMIN) {
			return nil, errors.BadRequest("lecturer_id must belong to an active LECTURER or HOD user", nil)
		}
		lectNull = uuid.NullUUID{UUID: *in.LecturerID, Valid: true}
	}

	venueNull := cur.VenueID
	if in.VenueID != nil {
		if _, err := s.queries.GetVenueByID(ctx, *in.VenueID); err == sql.ErrNoRows {
			return nil, errors.NotFound("venue not found")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify venue")
		}
		venueNull = uuid.NullUUID{UUID: *in.VenueID, Valid: true}
	}

	titleNull := cur.Title
	if in.Title != nil {
		titleNull = sql.NullString{String: *in.Title, Valid: *in.Title != ""}
	}

	var semNull sql.NullString
	if in.Semester != nil && *in.Semester != "" {
		semNull = sql.NullString{String: *in.Semester, Valid: true}
	}

	var schedJSON json.RawMessage
	if in.Schedule != nil {
		schedJSON, err = validateSchedule(in.Schedule)
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if _, err := qtx.UpdateClass(ctx, sqlc.UpdateClassParams{
		LecturerID: lectNull,
		VenueID:    venueNull,
		Title:      titleNull,
		Semester:   semNull,
		Schedule:   sql.NullString{String: string(schedJSON), Valid: len(schedJSON) > 0},
		ID:         in.ClassID,
	}); err != nil {
		return nil, errors.DatabaseError("failed to update class")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.ActorID, "UPDATE", "class", &in.ClassID, map[string]interface{}{
		"lecturer_id": cur.LecturerID.String(),
		"venue_id":    cur.VenueID,
		"semester":    cur.Semester,
		"schedule":    cur.Schedule,
	}, map[string]interface{}{
		"lecturer_id": in.LecturerID,
		"venue_id":    in.VenueID,
		"semester":    in.Semester,
		"schedule":    in.Schedule,
	}, "Class updated"); err != nil {
		return nil, errors.DatabaseError("failed to log class update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit class update")
	}

	updated, err := s.queries.GetClassDetailByID(ctx, in.ClassID)
	if err != nil {
		return nil, errors.DatabaseError("failed to reload updated class")
	}
	dto := classDetailFromRow(updated)
	return &dto, nil
}

func (s *Service) ListEnrolments(ctx context.Context, actor ledger.Actor, classID uuid.UUID, includeHistory bool) (interface{}, error) {
	cls, err := s.queries.GetClassDetailByID(ctx, classID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}

	if err := s.enforceClassManageScope(ctx, actor, cls.DepartmentID, cls.LecturerID); err != nil {
		return nil, err
	}

	if includeHistory {
		rows, err := s.queries.ListEnrolmentHistory(ctx, classID)
		if err != nil {
			return nil, errors.DatabaseError("failed to fetch enrolment history")
		}
		out := make([]EnrolmentHistoryDTO, 0, len(rows))
		for _, r := range rows {
			item := EnrolmentHistoryDTO{
				Seq:       r.Seq,
				ID:        r.ID.String(),
				ClassID:   r.ClassID.String(),
				StudentID: r.StudentID.String(),
				FirstName: r.FirstName,
				LastName:  r.LastName,
				Email:     r.Email,
				Action:    r.Action,
				ActorID:   r.ActorID.String(),
				CreatedAt: r.CreatedAt.UTC(),
			}
			if r.MatricNo.Valid {
				v := r.MatricNo.String
				item.MatricNo = &v
			}
			if r.Reason.Valid {
				v := r.Reason.String
				item.Reason = &v
			}
			out = append(out, item)
		}
		return out, nil
	}

	rows, err := s.queries.ListClassEnrolments(ctx, classID)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch enrolments")
	}
	out := make([]EnrolmentDTO, 0, len(rows))
	for _, r := range rows {
		item := EnrolmentDTO{
			ClassID:    r.ClassID.String(),
			StudentID:  r.StudentID.String(),
			FirstName:  r.FirstName,
			LastName:   r.LastName,
			Email:      r.Email,
			IsActive:   r.IsActive,
			EnrolledAt: r.EnrolledAt.UTC(),
		}
		if r.OtherNames.Valid {
			v := r.OtherNames.String
			item.OtherNames = &v
		}
		if r.MatricNo.Valid {
			v := r.MatricNo.String
			item.MatricNo = &v
		}
		out = append(out, item)
	}
	return out, nil
}

// ResolveStudentIdentifiers maps matric numbers / emails to student IDs so
// staff can enrol students using identifiers they actually know. Any
// identifier that does not resolve to an existing STUDENT fails the whole
// request with 404 and lists the unresolved values.
func (s *Service) ResolveStudentIdentifiers(ctx context.Context, identifiers []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(identifiers))
	notFound := []string{}
	for _, raw := range identifiers {
		ident := strings.TrimSpace(raw)
		if ident == "" {
			continue
		}
		u, err := s.queries.GetUserByIdentifier(ctx, sql.NullString{String: ident, Valid: true})
		if err == sql.ErrNoRows || (err == nil && u.Role != sqlc.UserRoleSTUDENT) {
			notFound = append(notFound, ident)
			continue
		} else if err != nil {
			return nil, errors.DatabaseError("failed to look up student")
		}
		ids = append(ids, u.ID)
	}
	if len(notFound) > 0 {
		return nil, errors.Custom(404, errors.CodeNotFound, "some students could not be found", map[string]interface{}{
			"not_found": notFound,
		})
	}
	return ids, nil
}

func (s *Service) EnrolStudents(ctx context.Context, actor ledger.Actor, classID uuid.UUID, studentIDs []uuid.UUID, reason string) (map[string]interface{}, error) {
	cls, err := s.queries.GetClassDetailByID(ctx, classID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}

	if err := s.enforceClassManageScope(ctx, actor, cls.DepartmentID, cls.LecturerID); err != nil {
		return nil, err
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	enrolled := []string{}
	alreadyEnrolled := []string{}
	for _, sid := range studentIDs {
		u, err := qtx.GetUserByID(ctx, sid)
		if err == sql.ErrNoRows {
			return nil, errors.NotFound(fmt.Sprintf("student %s not found", sid))
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify student")
		}
		if u.Role != sqlc.UserRoleSTUDENT {
			return nil, errors.BadRequest(fmt.Sprintf("user %s is not a STUDENT", sid), nil)
		}

		isEnrolled, err := qtx.IsStudentEnrolled(ctx, sqlc.IsStudentEnrolledParams{
			ClassID:   classID,
			StudentID: sid,
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check enrolment status")
		}
		if isEnrolled {
			alreadyEnrolled = append(alreadyEnrolled, sid.String())
			continue
		}

		var reasonNull sql.NullString
		if reason != "" {
			reasonNull = sql.NullString{String: reason, Valid: true}
		}
		if _, err := qtx.AppendEnrolmentLedger(ctx, sqlc.AppendEnrolmentLedgerParams{
			ClassID:   classID,
			StudentID: sid,
			Action:    "ENROL",
			ActorID:   actor.UserID,
			Reason:    reasonNull,
		}); err != nil {
			return nil, errors.DatabaseError("failed to append enrolment ledger")
		}
		enrolled = append(enrolled, sid.String())
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit enrolment")
	}

	return map[string]interface{}{
		"class_id":         classID.String(),
		"enrolled":         enrolled,
		"already_enrolled": alreadyEnrolled,
	}, nil
}

func (s *Service) DropStudent(ctx context.Context, actor ledger.Actor, classID, studentID uuid.UUID, reason string) error {
	cls, err := s.queries.GetClassDetailByID(ctx, classID)
	if err == sql.ErrNoRows {
		return errors.NotFound("class not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch class")
	}

	if err := s.enforceClassManageScope(ctx, actor, cls.DepartmentID, cls.LecturerID); err != nil {
		return err
	}

	enrolled, err := s.queries.IsStudentEnrolled(ctx, sqlc.IsStudentEnrolledParams{
		ClassID:   classID,
		StudentID: studentID,
	})
	if err != nil {
		return errors.DatabaseError("failed to check enrolment")
	}
	if !enrolled {
		return errors.NotFound("student is not currently enrolled in this class")
	}

	if reason == "" {
		reason = "Dropped from class"
	}

	_, err = s.queries.AppendEnrolmentLedger(ctx, sqlc.AppendEnrolmentLedgerParams{
		ClassID:   classID,
		StudentID: studentID,
		Action:    "DROP",
		ActorID:   actor.UserID,
		Reason:    sql.NullString{String: reason, Valid: true},
	})
	if err != nil {
		return errors.DatabaseError("failed to record drop entry")
	}
	return nil
}

func (s *Service) ImportEnrolmentsCSV(ctx context.Context, actor ledger.Actor, classID uuid.UUID, r io.Reader) (map[string]interface{}, error) {
	cls, err := s.queries.GetClassDetailByID(ctx, classID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("class not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch class")
	}

	if err := s.enforceClassManageScope(ctx, actor, cls.DepartmentID, cls.LecturerID); err != nil {
		return nil, err
	}

	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, errors.BadRequest("invalid CSV content: "+err.Error(), nil)
	}
	if len(records) == 0 {
		return nil, errors.BadRequest("CSV file is empty", nil)
	}

	matricIdx, emailIdx := -1, -1
	startRow := 0
	for idx, col := range records[0] {
		switch strings.ToLower(strings.TrimSpace(col)) {
		case "matric_no", "matric", "matric_number":
			matricIdx = idx
			startRow = 1
		case "email":
			emailIdx = idx
			startRow = 1
		}
	}
	// If no header detected, treat first column as matric_no or email identifier.
	if startRow == 0 {
		matricIdx = 0
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	enrolled := []string{}
	alreadyEnrolled := []string{}
	notFound := []string{}

	for _, row := range records[startRow:] {
		if len(row) == 0 {
			continue
		}
		var identifier string
		if matricIdx >= 0 && matricIdx < len(row) {
			identifier = strings.TrimSpace(row[matricIdx])
		}
		if identifier == "" && emailIdx >= 0 && emailIdx < len(row) {
			identifier = strings.TrimSpace(row[emailIdx])
		}
		if identifier == "" {
			continue
		}

		u, err := qtx.GetUserByIdentifier(ctx, sql.NullString{String: identifier, Valid: true})
		if err == sql.ErrNoRows && emailIdx >= 0 && emailIdx < len(row) && matricIdx >= 0 && matricIdx < len(row) {
			emailVal := strings.TrimSpace(row[emailIdx])
			if emailVal != "" && emailVal != identifier {
				u, err = qtx.GetUserByIdentifier(ctx, sql.NullString{String: emailVal, Valid: true})
			}
		}
		if err == sql.ErrNoRows || (err == nil && u.Role != sqlc.UserRoleSTUDENT) {
			notFound = append(notFound, identifier)
			continue
		} else if err != nil {
			return nil, errors.DatabaseError("failed to look up student during CSV import")
		}

		isEnrolled, err := qtx.IsStudentEnrolled(ctx, sqlc.IsStudentEnrolledParams{
			ClassID:   classID,
			StudentID: u.ID,
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check enrolment status")
		}
		if isEnrolled {
			alreadyEnrolled = append(alreadyEnrolled, identifier)
			continue
		}

		if _, err := qtx.AppendEnrolmentLedger(ctx, sqlc.AppendEnrolmentLedgerParams{
			ClassID:   classID,
			StudentID: u.ID,
			Action:    "ENROL",
			ActorID:   actor.UserID,
			Reason:    sql.NullString{String: "CSV bulk import", Valid: true},
		}); err != nil {
			return nil, errors.DatabaseError("failed to enrol student from CSV")
		}
		enrolled = append(enrolled, identifier)
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actor.UserID, "IMPORT_ENROLMENTS", "class", &classID, nil, map[string]int{
		"enrolled_count":         len(enrolled),
		"already_enrolled_count": len(alreadyEnrolled),
		"not_found_count":        len(notFound),
	}, "CSV enrolment import"); err != nil {
		return nil, errors.DatabaseError("failed to log CSV import")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit CSV import")
	}

	return map[string]interface{}{
		"class_id":         classID.String(),
		"enrolled":         enrolled,
		"already_enrolled": alreadyEnrolled,
		"not_found":        notFound,
	}, nil
}

func (s *Service) enforceClassReadScope(ctx context.Context, actor ledger.Actor, classID, deptID, lecturerID uuid.UUID) error {
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
		return nil
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || dept.ID != deptID {
			return errors.Forbidden("HOD can only view classes in their department")
		}
		return nil
	case models.RoleLecturer:
		if lecturerID != actor.UserID {
			return errors.Forbidden("lecturer can only view their own classes")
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

func (s *Service) enforceClassManageScope(ctx context.Context, actor ledger.Actor, deptID, lecturerID uuid.UUID) error {
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
		return nil
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || dept.ID != deptID {
			return errors.Forbidden("HOD can only manage enrolments in their department")
		}
		return nil
	case models.RoleLecturer:
		if lecturerID != actor.UserID {
			return errors.Forbidden("lecturer can only manage enrolments for their own classes")
		}
		return nil
	default:
		return errors.Forbidden("insufficient permissions")
	}
}

func classDetailFromRow(r sqlc.GetClassDetailByIDRow) ClassDTO {
	dto := ClassDTO{
		ID:           r.ID.String(),
		CourseID:     r.CourseID.String(),
		CourseCode:   r.CourseCode,
		CourseTitle:  r.CourseTitle,
		DepartmentID: r.DepartmentID.String(),
		LecturerID:   r.LecturerID.String(),
		LecturerName: fmt.Sprint(r.LecturerName),
		Semester:     r.Semester,
		Schedule:     r.Schedule,
		CreatedAt:    r.CreatedAt.UTC(),
		UpdatedAt:    r.UpdatedAt.UTC(),
	}
	if r.VenueID.Valid {
		v := r.VenueID.UUID.String()
		dto.VenueID = &v
	}
	if r.VenueName.Valid {
		v := r.VenueName.String
		dto.VenueName = &v
	}
	if r.Title.Valid {
		v := r.Title.String
		dto.Title = &v
	}
	return dto
}

func classDetailFromListRow(r sqlc.ListClassesRow) ClassDTO {
	return classDetailFromRow(sqlc.GetClassDetailByIDRow(r))
}

func classDetailFromStudentRow(r sqlc.ListEnrolledClassesForStudentRow) ClassDTO {
	return classDetailFromRow(sqlc.GetClassDetailByIDRow(r))
}
