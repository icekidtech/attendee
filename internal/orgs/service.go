package orgs

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/auth"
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

type FacultyDTO struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type DepartmentDTO struct {
	ID           string    `json:"id"`
	FacultyID    string    `json:"faculty_id"`
	Name         string    `json:"name"`
	HodUserID    *string   `json:"hod_user_id,omitempty"`
	HodName      *string   `json:"hod_name,omitempty"`
	YearsOfStudy int32     `json:"years_of_study"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type VenueDTO struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Lat       *float64  `json:"lat,omitempty"`
	Lng       *float64  `json:"lng,omitempty"`
	RadiusM   int32     `json:"radius_m"`
	QRSecret  string    `json:"qr_secret,omitempty"`
	QRPayload string    `json:"qr_payload,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SchoolSettingsDTO struct {
	AttendanceThresholdPct       int32     `json:"attendance_threshold_pct"`
	CountLateAsPresent           bool      `json:"count_late_as_present"`
	CountExcusedAsPresent        bool      `json:"count_excused_as_present"`
	LecturerCorrectionWindowDays int32     `json:"lecturer_correction_window_days"`
	DefaultSessionDurationMins   int32     `json:"default_session_duration_mins"`
	GpsLeniencyM                 int32     `json:"gps_leniency_m"`
	LocationRetentionDays        int32     `json:"location_retention_days"`
	UpdatedAt                    time.Time `json:"updated_at"`
}

type AcademicSessionDTO struct {
	ID        string    `json:"id"`
	Year      int32     `json:"year"`
	Semester  int32     `json:"semester"`
	StartDate time.Time `json:"start_date"`
	EndDate   time.Time `json:"end_date"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AdminDTO struct {
	ID         string    `json:"id"`
	FirstName  string    `json:"first_name"`
	LastName   string    `json:"last_name"`
	OtherNames *string   `json:"other_names,omitempty"`
	Email      string    `json:"email"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  time.Time `json:"created_at"`
}

// --- Faculties ---

func (s *Service) ListFaculties(ctx context.Context) ([]FacultyDTO, error) {
	rows, err := s.queries.ListFaculties(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch faculties")
	}
	out := make([]FacultyDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, FacultyDTO{ID: r.ID.String(), Name: r.Name, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()})
	}
	return out, nil
}

func (s *Service) GetFaculty(ctx context.Context, id uuid.UUID) (*FacultyDTO, error) {
	r, err := s.queries.GetFacultyByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("faculty not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch faculty")
	}
	return &FacultyDTO{ID: r.ID.String(), Name: r.Name, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}, nil
}

func (s *Service) CreateFaculty(ctx context.Context, actorID uuid.UUID, name string) (*FacultyDTO, error) {
	if _, err := s.queries.GetFacultyByName(ctx, name); err == nil {
		return nil, errors.Conflict("faculty name already exists", nil)
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to check faculty existence")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateFaculty(ctx, name)
	if err != nil {
		return nil, errors.DatabaseError("failed to create faculty")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "CREATE", "faculty", &created.ID, nil, map[string]string{"name": created.Name}, "Faculty created"); err != nil {
		return nil, errors.DatabaseError("failed to log faculty creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}
	return &FacultyDTO{ID: created.ID.String(), Name: created.Name, CreatedAt: created.CreatedAt.UTC(), UpdatedAt: created.UpdatedAt.UTC()}, nil
}

func (s *Service) UpdateFaculty(ctx context.Context, actorID, id uuid.UUID, name string) (*FacultyDTO, error) {
	cur, err := s.queries.GetFacultyByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("faculty not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch faculty")
	}

	if name != cur.Name {
		if existing, err := s.queries.GetFacultyByName(ctx, name); err == nil && existing.ID != id {
			return nil, errors.Conflict("faculty name already exists", nil)
		} else if err != nil && err != sql.ErrNoRows {
			return nil, errors.DatabaseError("failed to check faculty existence")
		}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	updated, err := qtx.UpdateFaculty(ctx, sqlc.UpdateFacultyParams{ID: id, Name: name})
	if err != nil {
		return nil, errors.DatabaseError("failed to update faculty")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "UPDATE", "faculty", &id, map[string]string{"name": cur.Name}, map[string]string{"name": name}, "Faculty updated"); err != nil {
		return nil, errors.DatabaseError("failed to log faculty update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}
	return &FacultyDTO{ID: updated.ID.String(), Name: updated.Name, CreatedAt: updated.CreatedAt.UTC(), UpdatedAt: updated.UpdatedAt.UTC()}, nil
}

func (s *Service) DeleteFaculty(ctx context.Context, actorID, id uuid.UUID) error {
	cur, err := s.queries.GetFacultyByID(ctx, id)
	if err == sql.ErrNoRows {
		return errors.NotFound("faculty not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch faculty")
	}

	deptCount, err := s.queries.CountFacultyDepartments(ctx, id)
	if err == nil && deptCount > 0 {
		return errors.Conflict("cannot delete faculty with existing departments", map[string]int64{"department_count": deptCount})
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	affected, err := qtx.DeleteFaculty(ctx, id)
	if err != nil {
		return errors.DatabaseError("failed to delete faculty")
	}
	if affected == 0 {
		return errors.NotFound("faculty not found")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "DELETE", "faculty", &id, map[string]string{"name": cur.Name}, nil, "Faculty deleted"); err != nil {
		return errors.DatabaseError("failed to log faculty deletion")
	}

	return tx.Commit()
}

// --- Departments ---

func (s *Service) ListDepartments(ctx context.Context, facultyID *uuid.UUID) ([]DepartmentDTO, error) {
	var facNull uuid.NullUUID
	if facultyID != nil {
		facNull = uuid.NullUUID{UUID: *facultyID, Valid: true}
	}
	rows, err := s.queries.ListDepartments(ctx, facNull)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch departments")
	}
	out := make([]DepartmentDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, deptRowToDTO(r.ID, r.FacultyID, r.Name, r.HodUserID, r.HodName, r.YearsOfStudy, r.CreatedAt, r.UpdatedAt))
	}
	return out, nil
}

func (s *Service) GetDepartment(ctx context.Context, id uuid.UUID) (*DepartmentDTO, error) {
	r, err := s.queries.GetDepartmentByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch department")
	}
	dto := deptRowToDTO(r.ID, r.FacultyID, r.Name, r.HodUserID, r.HodName, r.YearsOfStudy, r.CreatedAt, r.UpdatedAt)
	return &dto, nil
}

func (s *Service) CreateDepartment(ctx context.Context, actorID, facultyID uuid.UUID, name string, yearsOfStudy int32) (*DepartmentDTO, error) {
	if _, err := s.queries.GetFacultyByID(ctx, facultyID); err == sql.ErrNoRows {
		return nil, errors.NotFound("faculty not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to check faculty")
	}

	exists, err := s.queries.DepartmentNameExistsInFaculty(ctx, sqlc.DepartmentNameExistsInFacultyParams{
		FacultyID: facultyID,
		Name:      name,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to check department existence")
	}
	if exists {
		return nil, errors.Conflict("department name already exists in this faculty", nil)
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateDepartment(ctx, sqlc.CreateDepartmentParams{
		FacultyID:    facultyID,
		Name:         name,
		YearsOfStudy: yearsOfStudy,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create department")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "CREATE", "department", &created.ID, nil, map[string]interface{}{
		"name":           created.Name,
		"faculty_id":     created.FacultyID.String(),
		"years_of_study": created.YearsOfStudy,
	}, "Department created"); err != nil {
		return nil, errors.DatabaseError("failed to log department creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}
	dto := deptRowToDTO(created.ID, created.FacultyID, created.Name, created.HodUserID, nil, created.YearsOfStudy, created.CreatedAt, created.UpdatedAt)
	return &dto, nil
}

func (s *Service) UpdateDepartment(ctx context.Context, actorID, id uuid.UUID, name string, hodUserID *uuid.UUID, yearsOfStudy *int32) (*DepartmentDTO, error) {
	cur, err := s.queries.GetDepartmentByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch department")
	}

	var hodNull uuid.NullUUID
	if hodUserID != nil {
		u, err := s.queries.GetUserByID(ctx, *hodUserID)
		if err == sql.ErrNoRows {
			return nil, errors.NotFound("HOD user not found")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify HOD user")
		}
		if u.Role != sqlc.UserRoleHOD && u.Role != sqlc.UserRoleADMIN {
			return nil, errors.BadRequest("user must have HOD or ADMIN role", nil)
		}
		hodNull = uuid.NullUUID{UUID: *hodUserID, Valid: true}
	}

	if name != cur.Name {
		exists, err := s.queries.DepartmentNameExistsInFaculty(ctx, sqlc.DepartmentNameExistsInFacultyParams{
			FacultyID: cur.FacultyID,
			Name:      name,
			ExcludeID: uuid.NullUUID{UUID: id, Valid: true},
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check department existence")
		}
		if exists {
			return nil, errors.Conflict("department name already exists in this faculty", nil)
		}
	}

	yos := cur.YearsOfStudy
	if yearsOfStudy != nil {
		yos = *yearsOfStudy
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if _, err := qtx.UpdateDepartment(ctx, sqlc.UpdateDepartmentParams{
		ID:           id,
		Name:         name,
		HodUserID:    hodNull,
		YearsOfStudy: yos,
	}); err != nil {
		return nil, errors.DatabaseError("failed to update department")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "UPDATE", "department", &id, map[string]interface{}{
		"name":           cur.Name,
		"hod_user_id":    cur.HodUserID.UUID,
		"years_of_study": cur.YearsOfStudy,
	}, map[string]interface{}{
		"name":           name,
		"hod_user_id":    hodUserID,
		"years_of_study": yos,
	}, "Department updated"); err != nil {
		return nil, errors.DatabaseError("failed to log department update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	return s.GetDepartment(ctx, id)
}

func (s *Service) AssignDepartmentHOD(ctx context.Context, actorID, deptID, hodUserID uuid.UUID) (*DepartmentDTO, error) {
	cur, err := s.queries.GetDepartmentByID(ctx, deptID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch department")
	}

	u, err := s.queries.GetUserByID(ctx, hodUserID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("user not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch user")
	}
	if !u.IsActive {
		return nil, errors.BadRequest("cannot assign inactive user as HOD", nil)
	}
	if u.Role != sqlc.UserRoleHOD && u.Role != sqlc.UserRoleADMIN {
		return nil, errors.BadRequest("user must have HOD or ADMIN role", nil)
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if _, err := qtx.AssignDepartmentHOD(ctx, sqlc.AssignDepartmentHODParams{
		ID:        deptID,
		HodUserID: uuid.NullUUID{UUID: hodUserID, Valid: true},
	}); err != nil {
		return nil, errors.DatabaseError("failed to assign HOD")
	}

	if _, err := qtx.UpsertProfileBio(ctx, sqlc.UpsertProfileBioParams{
		UserID:       hodUserID,
		FacultyID:    uuid.NullUUID{UUID: cur.FacultyID, Valid: true},
		DepartmentID: uuid.NullUUID{UUID: deptID, Valid: true},
		CompletedAt:  sql.NullTime{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		return nil, errors.DatabaseError("failed to link HOD profile to department")
	}

	role := models.RoleHOD
	if cur.HodUserID.Valid && cur.HodUserID.UUID != hodUserID {
		if err := s.ledgerSvc.RecordRoleEvent(ctx, qtx, cur.HodUserID.UUID, "REVOKE_HOD", &role, &deptID, "", &actorID, "Replaced by new HOD"); err != nil {
			return nil, errors.DatabaseError("failed to record previous HOD revocation")
		}
	}
	if err := s.ledgerSvc.RecordRoleEvent(ctx, qtx, hodUserID, "ASSIGN_HOD", &role, &deptID, "", &actorID, "Assigned as department HOD"); err != nil {
		return nil, errors.DatabaseError("failed to record HOD assignment")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "ASSIGN_HOD", "department", &deptID, map[string]interface{}{
		"hod_user_id": cur.HodUserID,
	}, map[string]interface{}{
		"hod_user_id": hodUserID.String(),
	}, "HOD assigned to department"); err != nil {
		return nil, errors.DatabaseError("failed to record activity")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	return s.GetDepartment(ctx, deptID)
}

func (s *Service) DeleteDepartment(ctx context.Context, actorID, id uuid.UUID) error {
	cur, err := s.queries.GetDepartmentByID(ctx, id)
	if err == sql.ErrNoRows {
		return errors.NotFound("department not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch department")
	}

	courseCount, err := s.queries.CountDepartmentCourses(ctx, id)
	if err == nil && courseCount > 0 {
		return errors.Conflict("cannot delete department with existing courses", map[string]int64{"course_count": courseCount})
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	affected, err := qtx.DeleteDepartment(ctx, id)
	if err != nil {
		return errors.DatabaseError("failed to delete department")
	}
	if affected == 0 {
		return errors.NotFound("department not found")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "DELETE", "department", &id, map[string]string{"name": cur.Name}, nil, "Department deleted"); err != nil {
		return errors.DatabaseError("failed to log department deletion")
	}

	return tx.Commit()
}

// --- Venues ---

func canReadVenueSecret(role models.UserRole) bool {
	return role == models.RoleSuperAdmin || role == models.RoleHOD || role == models.RoleAdmin
}

func (s *Service) ListVenues(ctx context.Context, role models.UserRole) ([]VenueDTO, error) {
	rows, err := s.queries.ListVenues(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch venues")
	}
	includeSecret := canReadVenueSecret(role)
	out := make([]VenueDTO, 0, len(rows))
	for _, v := range rows {
		out = append(out, venueToDTO(v, includeSecret))
	}
	return out, nil
}

func (s *Service) GetVenue(ctx context.Context, id uuid.UUID, role models.UserRole) (*VenueDTO, error) {
	v, err := s.queries.GetVenueByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("venue not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch venue")
	}
	dto := venueToDTO(v, canReadVenueSecret(role))
	return &dto, nil
}

func (s *Service) GetVenueQRPayload(ctx context.Context, id uuid.UUID) (map[string]interface{}, error) {
	v, err := s.queries.GetVenueByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("venue not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch venue")
	}
	now := time.Now().UTC()
	return map[string]interface{}{
		"venue_id":   v.ID.String(),
		"venue_name": v.Name,
		"qr_payload": SignVenueQR(v.ID.String(), v.QrSecret, now),
		"issued_at":  now,
	}, nil
}

func (s *Service) CreateVenue(ctx context.Context, actorID uuid.UUID, name string, lat, lng *float64, radiusM *int32) (*VenueDTO, error) {
	exists, err := s.queries.VenueNameExists(ctx, sqlc.VenueNameExistsParams{Name: name})
	if err != nil {
		return nil, errors.DatabaseError("failed to check venue existence")
	}
	if exists {
		return nil, errors.Conflict("venue name already exists", nil)
	}

	rad := int32(50)
	if radiusM != nil {
		rad = *radiusM
	}

	b := make([]byte, 16)
	_, _ = rand.Read(b)
	qrSecret := hex.EncodeToString(b)

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateVenue(ctx, sqlc.CreateVenueParams{
		Name:     name,
		Lat:      toNullFloat64(lat),
		Lng:      toNullFloat64(lng),
		RadiusM:  sql.NullInt32{Int32: rad, Valid: true},
		QrSecret: qrSecret,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create venue")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "CREATE", "venue", &created.ID, nil, map[string]interface{}{
		"name":     created.Name,
		"radius_m": rad,
	}, "Venue created"); err != nil {
		return nil, errors.DatabaseError("failed to log venue creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	dto := venueToDTO(created, true)
	dto.QRPayload = SignVenueQR(created.ID.String(), created.QrSecret, time.Now().UTC())
	return &dto, nil
}

func (s *Service) UpdateVenue(ctx context.Context, actorID, id uuid.UUID, name string, lat, lng *float64, radiusM *int32) (*VenueDTO, error) {
	cur, err := s.queries.GetVenueByID(ctx, id)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("venue not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch venue")
	}

	if name != cur.Name {
		exists, err := s.queries.VenueNameExists(ctx, sqlc.VenueNameExistsParams{
			Name:      name,
			ExcludeID: uuid.NullUUID{UUID: id, Valid: true},
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check venue existence")
		}
		if exists {
			return nil, errors.Conflict("venue name already exists", nil)
		}
	}

	rad := int32(50)
	if cur.RadiusM.Valid {
		rad = cur.RadiusM.Int32
	}
	if radiusM != nil {
		rad = *radiusM
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	updated, err := qtx.UpdateVenue(ctx, sqlc.UpdateVenueParams{
		ID:      id,
		Name:    name,
		Lat:     toNullFloat64(lat),
		Lng:     toNullFloat64(lng),
		RadiusM: sql.NullInt32{Int32: rad, Valid: true},
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to update venue")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "UPDATE", "venue", &id, map[string]string{"name": cur.Name}, map[string]string{"name": name}, "Venue updated"); err != nil {
		return nil, errors.DatabaseError("failed to log venue update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	dto := venueToDTO(updated, true)
	return &dto, nil
}

func (s *Service) DeleteVenue(ctx context.Context, actorID, id uuid.UUID) error {
	cur, err := s.queries.GetVenueByID(ctx, id)
	if err == sql.ErrNoRows {
		return errors.NotFound("venue not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch venue")
	}

	count, err := s.queries.CountVenueClasses(ctx, uuid.NullUUID{UUID: id, Valid: true})
	if err == nil && count > 0 {
		return errors.Conflict("cannot delete venue with existing classes", map[string]int64{"class_count": count})
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	affected, err := qtx.DeleteVenue(ctx, id)
	if err != nil {
		return errors.DatabaseError("failed to delete venue")
	}
	if affected == 0 {
		return errors.NotFound("venue not found")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "DELETE", "venue", &id, map[string]string{"name": cur.Name}, nil, "Venue deleted"); err != nil {
		return errors.DatabaseError("failed to log venue deletion")
	}

	return tx.Commit()
}

// --- School Settings ---

func (s *Service) GetSchoolSettings(ctx context.Context) (*SchoolSettingsDTO, error) {
	r, err := s.queries.GetSchoolSettings(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch school settings")
	}
	return &SchoolSettingsDTO{
		AttendanceThresholdPct:       r.AttendanceThresholdPct,
		CountLateAsPresent:           r.CountLateAsPresent,
		CountExcusedAsPresent:        r.CountExcusedAsPresent,
		LecturerCorrectionWindowDays: r.LecturerCorrectionWindowDays,
		DefaultSessionDurationMins:   r.DefaultSessionDurationMins,
		GpsLeniencyM:                 r.GpsLeniencyM,
		LocationRetentionDays:        r.LocationRetentionDays,
		UpdatedAt:                    r.UpdatedAt.UTC(),
	}, nil
}

func (s *Service) UpdateSchoolSettings(ctx context.Context, actorID uuid.UUID, in sqlc.UpdateSchoolSettingsParams) (*SchoolSettingsDTO, error) {
	before, _ := s.queries.GetSchoolSettings(ctx)

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	updated, err := qtx.UpdateSchoolSettings(ctx, in)
	if err != nil {
		return nil, errors.DatabaseError("failed to update school settings")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "UPDATE_SETTINGS", "school_settings", nil, before, updated, "School attendance settings updated"); err != nil {
		return nil, errors.DatabaseError("failed to record settings activity")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit settings update")
	}

	return &SchoolSettingsDTO{
		AttendanceThresholdPct:       updated.AttendanceThresholdPct,
		CountLateAsPresent:           updated.CountLateAsPresent,
		CountExcusedAsPresent:        updated.CountExcusedAsPresent,
		LecturerCorrectionWindowDays: updated.LecturerCorrectionWindowDays,
		DefaultSessionDurationMins:   updated.DefaultSessionDurationMins,
		GpsLeniencyM:                 updated.GpsLeniencyM,
		LocationRetentionDays:        updated.LocationRetentionDays,
		UpdatedAt:                    updated.UpdatedAt.UTC(),
	}, nil
}

// --- Academic Sessions ---

func (s *Service) CreateAcademicSession(ctx context.Context, actorID uuid.UUID, year, semester int32, startDate, endDate time.Time) (*AcademicSessionDTO, error) {
	if !startDate.Before(endDate) {
		return nil, errors.BadRequest("start_date must be before end_date", nil)
	}
	if _, err := s.queries.GetAcademicSessionByYearSemester(ctx, sqlc.GetAcademicSessionByYearSemesterParams{
		Year:     year,
		Semester: semester,
	}); err == nil {
		return nil, errors.Conflict("academic session already exists for this year and semester", nil)
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to check academic session existence")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	created, err := qtx.CreateAcademicSession(ctx, sqlc.CreateAcademicSessionParams{
		Year:      year,
		Semester:  semester,
		StartDate: startDate.UTC(),
		EndDate:   endDate.UTC(),
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create academic session")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "CREATE", "session", &created.ID, nil, map[string]interface{}{
		"year": year, "semester": semester,
	}, "Academic session created"); err != nil {
		return nil, errors.DatabaseError("failed to log session creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}
	dto := academicSessionToDTO(created)
	return &dto, nil
}

func (s *Service) ListAcademicSessions(ctx context.Context) ([]AcademicSessionDTO, error) {
	rows, err := s.queries.ListAcademicSessions(ctx)
	if err != nil {
		return nil, errors.DatabaseError("failed to list academic sessions")
	}
	out := make([]AcademicSessionDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, academicSessionToDTO(r))
	}
	return out, nil
}

func (s *Service) GetActiveAcademicSession(ctx context.Context) (*AcademicSessionDTO, error) {
	r, err := s.queries.GetActiveAcademicSession(ctx)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("no active academic session found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch active academic session")
	}
	dto := academicSessionToDTO(r)
	return &dto, nil
}

func (s *Service) ActivateAcademicSession(ctx context.Context, actorID, sessionID uuid.UUID) (*AcademicSessionDTO, error) {
	if _, err := s.queries.GetAcademicSessionByID(ctx, sessionID); err == sql.ErrNoRows {
		return nil, errors.NotFound("academic session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify academic session")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if err := qtx.DeactivateOtherAcademicSessions(ctx, sessionID); err != nil {
		return nil, errors.DatabaseError("failed to deactivate other sessions")
	}
	activated, err := qtx.ActivateAcademicSession(ctx, sessionID)
	if err != nil {
		return nil, errors.DatabaseError("failed to activate session")
	}
	if err := qtx.UpdateStudentLevelsForSessionYear(ctx, activated.Year); err != nil {
		return nil, errors.DatabaseError("failed to update student levels")
	}
	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "ACTIVATE", "session", &sessionID, nil, map[string]interface{}{
		"year": activated.Year, "semester": activated.Semester,
	}, "Academic session activated and student levels updated"); err != nil {
		return nil, errors.DatabaseError("failed to log session activation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit session activation")
	}
	dto := academicSessionToDTO(activated)
	return &dto, nil
}

func (s *Service) DeleteAcademicSession(ctx context.Context, actorID, sessionID uuid.UUID) error {
	sess, err := s.queries.GetAcademicSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return errors.NotFound("academic session not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch academic session")
	}
	if sess.IsActive {
		return errors.Conflict("cannot delete an active academic session", nil)
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	affected, err := qtx.DeleteAcademicSession(ctx, sessionID)
	if err != nil {
		return errors.DatabaseError("failed to delete academic session")
	}
	if affected == 0 {
		return errors.NotFound("academic session not found")
	}
	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "DELETE", "session", &sessionID, map[string]interface{}{
		"year": sess.Year, "semester": sess.Semester,
	}, nil, "Academic session deleted"); err != nil {
		return errors.DatabaseError("failed to log session deletion")
	}

	return tx.Commit()
}

// --- Legacy Admins ---

func (s *Service) CreateAdmin(ctx context.Context, actorID uuid.UUID, firstName, lastName string, otherNames *string, emailAddr, password string) (*AdminDTO, error) {
	if _, err := s.queries.GetUserByEmail(ctx, emailAddr); err == nil {
		return nil, errors.Conflict("email already registered", nil)
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to check user existence")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var on sql.NullString
	if otherNames != nil && *otherNames != "" {
		on = sql.NullString{String: *otherNames, Valid: true}
	}

	created, err := qtx.CreateUser(ctx, sqlc.CreateUserParams{
		Role:         sqlc.UserRoleADMIN,
		FirstName:    firstName,
		LastName:     lastName,
		OtherNames:   on,
		Email:        emailAddr,
		PasswordHash: auth.HashPassword(password),
		IsActive:     true,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create admin")
	}

	role := models.RoleAdmin
	if err := s.ledgerSvc.RecordRoleEvent(ctx, qtx, created.ID, "ASSIGN_ROLE", &role, nil, "", &actorID, "Admin account created"); err != nil {
		return nil, errors.DatabaseError("failed to record role assignment")
	}

	afterJSON, _ := json.Marshal(map[string]string{"email": created.Email})
	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "CREATE", "user", &created.ID, nil, json.RawMessage(afterJSON), "Admin account created"); err != nil {
		return nil, errors.DatabaseError("failed to log admin creation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit transaction")
	}

	return &AdminDTO{
		ID:         created.ID.String(),
		FirstName:  created.FirstName,
		LastName:   created.LastName,
		OtherNames: otherNames,
		Email:      created.Email,
		IsActive:   created.IsActive,
		CreatedAt:  created.CreatedAt.UTC(),
	}, nil
}

func (s *Service) ListAdmins(ctx context.Context) ([]AdminDTO, error) {
	rows, err := s.queries.ListAdmins(ctx, sqlc.UserRoleADMIN)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch admins")
	}
	out := make([]AdminDTO, 0, len(rows))
	for _, r := range rows {
		dto := AdminDTO{
			ID:        r.ID.String(),
			FirstName: r.FirstName,
			LastName:  r.LastName,
			Email:     r.Email,
			IsActive:  r.IsActive,
			CreatedAt: r.CreatedAt.UTC(),
		}
		if r.OtherNames.Valid {
			v := r.OtherNames.String
			dto.OtherNames = &v
		}
		out = append(out, dto)
	}
	return out, nil
}

func (s *Service) GetAdmin(ctx context.Context, id uuid.UUID) (*AdminDTO, error) {
	r, err := s.queries.GetAdminByID(ctx, sqlc.GetAdminByIDParams{ID: id, Role: sqlc.UserRoleADMIN})
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("admin not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch admin")
	}
	dto := &AdminDTO{
		ID:        r.ID.String(),
		FirstName: r.FirstName,
		LastName:  r.LastName,
		Email:     r.Email,
		IsActive:  r.IsActive,
		CreatedAt: r.CreatedAt.UTC(),
	}
	if r.OtherNames.Valid {
		v := r.OtherNames.String
		dto.OtherNames = &v
	}
	return dto, nil
}

func (s *Service) DeactivateAdmin(ctx context.Context, actorID, adminID uuid.UUID) error {
	if actorID == adminID {
		return errors.BadRequest("cannot deactivate your own account", nil)
	}
	target, err := s.queries.GetAdminByID(ctx, sqlc.GetAdminByIDParams{ID: adminID, Role: sqlc.UserRoleADMIN})
	if err == sql.ErrNoRows {
		return errors.NotFound("admin not found")
	} else if err != nil {
		return errors.DatabaseError("failed to fetch admin")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if err := qtx.SetUserActive(ctx, sqlc.SetUserActiveParams{ID: adminID, IsActive: false}); err != nil {
		return errors.DatabaseError("failed to deactivate admin")
	}
	role := models.RoleAdmin
	if err := s.ledgerSvc.RecordRoleEvent(ctx, qtx, adminID, "DEACTIVATE", &role, nil, "", &actorID, "Admin account deactivated"); err != nil {
		return errors.DatabaseError("failed to record deactivation")
	}
	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &actorID, "DEACTIVATE", "user", &adminID, map[string]bool{"is_active": target.IsActive}, map[string]bool{"is_active": false}, "Admin account deactivated"); err != nil {
		return errors.DatabaseError("failed to log admin deactivation")
	}

	return tx.Commit()
}

func deptRowToDTO(id, facultyID uuid.UUID, name string, hodID uuid.NullUUID, hodName interface{}, years int32, created, updated time.Time) DepartmentDTO {
	dto := DepartmentDTO{
		ID:           id.String(),
		FacultyID:    facultyID.String(),
		Name:         name,
		YearsOfStudy: years,
		CreatedAt:    created.UTC(),
		UpdatedAt:    updated.UTC(),
	}
	if hodID.Valid {
		v := hodID.UUID.String()
		dto.HodUserID = &v
	}
	if hodName != nil {
		if str := fmt.Sprint(hodName); str != "" && str != "<nil>" {
			dto.HodName = &str
		}
	}
	return dto
}

func venueToDTO(v sqlc.Venue, includeSecret bool) VenueDTO {
	dto := VenueDTO{
		ID:        v.ID.String(),
		Name:      v.Name,
		RadiusM:   50,
		CreatedAt: v.CreatedAt.UTC(),
		UpdatedAt: v.UpdatedAt.UTC(),
	}
	if v.Lat.Valid {
		val := v.Lat.Float64
		dto.Lat = &val
	}
	if v.Lng.Valid {
		val := v.Lng.Float64
		dto.Lng = &val
	}
	if v.RadiusM.Valid {
		dto.RadiusM = v.RadiusM.Int32
	}
	if includeSecret {
		dto.QRSecret = v.QrSecret
	}
	return dto
}

func academicSessionToDTO(r sqlc.Session) AcademicSessionDTO {
	return AcademicSessionDTO{
		ID:        r.ID.String(),
		Year:      r.Year,
		Semester:  r.Semester,
		StartDate: r.StartDate.UTC(),
		EndDate:   r.EndDate.UTC(),
		IsActive:  r.IsActive,
		CreatedAt: r.CreatedAt.UTC(),
		UpdatedAt: r.UpdatedAt.UTC(),
	}
}

func toNullFloat64(v *float64) sql.NullFloat64 {
	if v == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *v, Valid: true}
}
