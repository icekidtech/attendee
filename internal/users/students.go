package users

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
)

// StudentDTO is the staff-facing student directory entry. It deliberately
// omits device IDs, picture URLs and anything else not needed to identify
// and enrol a student.
type StudentDTO struct {
	ID             string    `json:"id"`
	FirstName      string    `json:"first_name"`
	LastName       string    `json:"last_name"`
	OtherNames     *string   `json:"other_names,omitempty"`
	Email          string    `json:"email"`
	MatricNo       *string   `json:"matric_no,omitempty"`
	IsActive       bool      `json:"is_active"`
	EnrollmentYear *int32    `json:"enrollment_year,omitempty"`
	FacultyID      *string   `json:"faculty_id,omitempty"`
	DepartmentID   *string   `json:"department_id,omitempty"`
	DepartmentName *string   `json:"department_name,omitempty"`
	Level          *int32    `json:"level,omitempty"`
	BioCompleted   bool      `json:"bio_completed"`
	CreatedAt      time.Time `json:"created_at"`
}

type ListStudentsFilter struct {
	DepartmentID *uuid.UUID
	Level        *int32
	MatricNo     string
	Email        string
	Query        string
	Limit        int32
}

// ListStudents lets staff find a student's ID from the identifiers they
// actually know (matric number, email, name). SUPER_ADMIN/ADMIN may list
// freely; HOD and LECTURER must supply at least one filter so the endpoint
// cannot be used to dump the whole student body.
func (s *Service) ListStudents(ctx context.Context, actorRole models.UserRole, f ListStudentsFilter) ([]StudentDTO, error) {
	f.MatricNo = strings.TrimSpace(f.MatricNo)
	f.Email = strings.TrimSpace(f.Email)
	f.Query = strings.TrimSpace(f.Query)

	switch actorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD, models.RoleLecturer:
		if f.DepartmentID == nil && f.Level == nil && f.MatricNo == "" && f.Email == "" && f.Query == "" {
			return nil, errors.BadRequest("at least one filter is required (q, matric_no, email, department_id or level)", nil)
		}
	default:
		return nil, errors.Forbidden("only staff can search students")
	}

	if f.Query != "" && len(f.Query) < 2 {
		return nil, errors.BadRequest("q must be at least 2 characters", nil)
	}
	if f.Limit <= 0 {
		f.Limit = 50
	} else if f.Limit > 100 {
		f.Limit = 100
	}

	params := sqlc.ListStudentsParams{PageLimit: f.Limit}
	if f.DepartmentID != nil {
		params.DepartmentID = uuid.NullUUID{UUID: *f.DepartmentID, Valid: true}
	}
	if f.Level != nil {
		params.Level = sql.NullInt32{Int32: *f.Level, Valid: true}
	}
	if f.MatricNo != "" {
		params.MatricNo = sql.NullString{String: f.MatricNo, Valid: true}
	}
	if f.Email != "" {
		params.Email = sql.NullString{String: f.Email, Valid: true}
	}
	if f.Query != "" {
		params.Q = sql.NullString{String: f.Query, Valid: true}
	}

	rows, err := s.queries.ListStudents(ctx, params)
	if err != nil {
		return nil, errors.DatabaseError("failed to search students")
	}

	out := make([]StudentDTO, 0, len(rows))
	for _, r := range rows {
		dto := StudentDTO{
			ID:           r.ID.String(),
			FirstName:    r.FirstName,
			LastName:     r.LastName,
			Email:        r.Email,
			IsActive:     r.IsActive,
			BioCompleted: r.CompletedAt.Valid,
			CreatedAt:    r.CreatedAt.UTC(),
		}
		if r.OtherNames.Valid {
			v := r.OtherNames.String
			dto.OtherNames = &v
		}
		if r.MatricNo.Valid {
			v := r.MatricNo.String
			dto.MatricNo = &v
		}
		if r.EnrollmentYear.Valid {
			v := r.EnrollmentYear.Int32
			dto.EnrollmentYear = &v
		}
		if r.FacultyID.Valid {
			v := r.FacultyID.UUID.String()
			dto.FacultyID = &v
		}
		if r.DepartmentID.Valid {
			v := r.DepartmentID.UUID.String()
			dto.DepartmentID = &v
		}
		if r.DepartmentName.Valid {
			v := r.DepartmentName.String
			dto.DepartmentName = &v
		}
		if r.Level.Valid {
			v := r.Level.Int32
			dto.Level = &v
		}
		out = append(out, dto)
	}
	return out, nil
}
