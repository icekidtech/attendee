package courses

import (
	"context"
	"database/sql"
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

type CourseDTO struct {
	ID                     string    `json:"id"`
	DepartmentID           string    `json:"department_id"`
	Code                   string    `json:"code"`
	Title                  string    `json:"title"`
	AttendanceThresholdPct *int32    `json:"attendance_threshold_pct,omitempty"`
	CountLateAsPresent     *bool     `json:"count_late_as_present,omitempty"`
	CountExcusedAsPresent  *bool     `json:"count_excused_as_present,omitempty"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type CreateCourseInput struct {
	ActorID                uuid.UUID
	ActorRole              models.UserRole
	DepartmentID           uuid.UUID
	Code                   string
	Title                  string
	AttendanceThresholdPct *int32
	CountLateAsPresent     *bool
	CountExcusedAsPresent  *bool
}

type UpdateCourseInput struct {
	ActorID                uuid.UUID
	ActorRole              models.UserRole
	CourseID               uuid.UUID
	Code                   string
	Title                  string
	AttendanceThresholdPct *int32
	CountLateAsPresent     *bool
	CountExcusedAsPresent  *bool
}

func (s *Service) ListCourses(ctx context.Context, departmentID *uuid.UUID) ([]CourseDTO, error) {
	var deptNull uuid.NullUUID
	if departmentID != nil {
		deptNull = uuid.NullUUID{UUID: *departmentID, Valid: true}
	}
	rows, err := s.queries.ListCourses(ctx, deptNull)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch courses")
	}
	out := make([]CourseDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, courseToDTO(r))
	}
	return out, nil
}

func (s *Service) GetCourse(ctx context.Context, id uuid.UUID) (*CourseDTO, error) {
	r, err := s.queries.GetCourseByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("course not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch course")
	}
	dto := courseToDTO(r)
	return &dto, nil
}

func (s *Service) CreateCourse(ctx context.Context, in CreateCourseInput) (*CourseDTO, error) {
	if err := s.enforceDeptScope(ctx, in.ActorID, in.ActorRole, in.DepartmentID); err != nil {
		return nil, err
	}

	if _, err := s.queries.GetDepartmentByID(ctx, in.DepartmentID); err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify department")
	}

	exists, err := s.queries.CourseCodeExistsInDepartment(ctx, sqlc.CourseCodeExistsInDepartmentParams{
		DepartmentID: in.DepartmentID,
		Code:         in.Code,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to check course existence")
	}
	if exists {
		return nil, errors.Conflict("course code already exists in this department", nil)
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateCourse(ctx, sqlc.CreateCourseParams{
		DepartmentID:           in.DepartmentID,
		Code:                   in.Code,
		Title:                  in.Title,
		AttendanceThresholdPct: toNullInt32(in.AttendanceThresholdPct),
		CountLateAsPresent:     toNullBool(in.CountLateAsPresent),
		CountExcusedAsPresent:  toNullBool(in.CountExcusedAsPresent),
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create course")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.ActorID, "CREATE", "course", &created.ID, nil, map[string]interface{}{
		"department_id": created.DepartmentID.String(),
		"code":          created.Code,
		"title":         created.Title,
	}, "Course created"); err != nil {
		return nil, errors.DatabaseError("failed to log course creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	dto := courseToDTO(created)
	return &dto, nil
}

func (s *Service) UpdateCourse(ctx context.Context, in UpdateCourseInput) (*CourseDTO, error) {
	cur, err := s.queries.GetCourseByID(ctx, in.CourseID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("course not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch course")
	}

	if err := s.enforceDeptScope(ctx, in.ActorID, in.ActorRole, cur.DepartmentID); err != nil {
		return nil, err
	}

	if in.Code != cur.Code {
		exists, err := s.queries.CourseCodeExistsInDepartment(ctx, sqlc.CourseCodeExistsInDepartmentParams{
			DepartmentID: cur.DepartmentID,
			Code:         in.Code,
			ExcludeID:    uuid.NullUUID{UUID: in.CourseID, Valid: true},
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check course existence")
		}
		if exists {
			return nil, errors.Conflict("course code already exists in this department", nil)
		}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	updated, err := qtx.UpdateCourse(ctx, sqlc.UpdateCourseParams{
		ID:                     in.CourseID,
		Code:                   in.Code,
		Title:                  in.Title,
		AttendanceThresholdPct: toNullInt32(in.AttendanceThresholdPct),
		CountLateAsPresent:     toNullBool(in.CountLateAsPresent),
		CountExcusedAsPresent:  toNullBool(in.CountExcusedAsPresent),
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to update course")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.ActorID, "UPDATE", "course", &in.CourseID, map[string]string{
		"code":  cur.Code,
		"title": cur.Title,
	}, map[string]string{
		"code":  in.Code,
		"title": in.Title,
	}, "Course updated"); err != nil {
		return nil, errors.DatabaseError("failed to log course update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	dto := courseToDTO(updated)
	return &dto, nil
}

func (s *Service) DeleteCourse(ctx context.Context, actorID uuid.UUID, actorRole models.UserRole, id uuid.UUID) error {
	cur, err := s.queries.GetCourseByID(ctx, id)
	if err == sql.ErrNoRows {
		return errors.NotFound("course not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch course")
	}

	if err := s.enforceDeptScope(ctx, actorID, actorRole, cur.DepartmentID); err != nil {
		return err
	}

	classCount, err := s.queries.CountCourseClasses(ctx, id)
	if err == nil && classCount > 0 {
		return errors.Conflict("cannot delete course with existing classes", map[string]int64{"class_count": classCount})
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	affected, err := qtx.DeleteCourse(ctx, id)
	if err != nil {
		return errors.DatabaseError("failed to delete course")
	}
	if affected == 0 {
		return errors.NotFound("course not found")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "DELETE", "course", &id, map[string]string{"code": cur.Code}, nil, "Course deleted"); err != nil {
		return errors.DatabaseError("failed to log course deletion")
	}

	return tx.Commit()
}

func (s *Service) enforceDeptScope(ctx context.Context, actorID uuid.UUID, actorRole models.UserRole, departmentID uuid.UUID) error {
	switch actorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
		return nil
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actorID, Valid: true})
		if err == sql.ErrNoRows || (err == nil && dept.ID != departmentID) {
			return errors.Forbidden("HOD can only manage courses in their own department")
		} else if err != nil {
			return errors.DatabaseError("failed to verify HOD department")
		}
		return nil
	default:
		return errors.Forbidden("insufficient permissions")
	}
}

func courseToDTO(c sqlc.Course) CourseDTO {
	dto := CourseDTO{
		ID:           c.ID.String(),
		DepartmentID: c.DepartmentID.String(),
		Code:         c.Code,
		Title:        c.Title,
		CreatedAt:    c.CreatedAt.UTC(),
		UpdatedAt:    c.UpdatedAt.UTC(),
	}
	if c.AttendanceThresholdPct.Valid {
		v := c.AttendanceThresholdPct.Int32
		dto.AttendanceThresholdPct = &v
	}
	if c.CountLateAsPresent.Valid {
		v := c.CountLateAsPresent.Bool
		dto.CountLateAsPresent = &v
	}
	if c.CountExcusedAsPresent.Valid {
		v := c.CountExcusedAsPresent.Bool
		dto.CountExcusedAsPresent = &v
	}
	return dto
}

func toNullInt32(v *int32) sql.NullInt32 {
	if v == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: *v, Valid: true}
}

func toNullBool(v *bool) sql.NullBool {
	if v == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *v, Valid: true}
}
