package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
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
	authSvc   *auth.Service
	storage   *PictureStorage
}

func NewService(database *db.DB, ledgerSvc *ledger.Service, authSvc *auth.Service, storage *PictureStorage) *Service {
	return &Service{
		database:  database,
		queries:   sqlc.New(database.DB),
		ledgerSvc: ledgerSvc,
		authSvc:   authSvc,
		storage:   storage,
	}
}

type UpdateMeInput struct {
	FirstName  *string
	LastName   *string
	OtherNames *string
	Email      *string
	Phone      *string
}

type UpdateBioInput struct {
	Phone        string
	FacultyID    uuid.UUID
	DepartmentID uuid.UUID
	Level        int
}

type RegisterDeviceInput struct {
	DeviceID   string
	DeviceName *string
	Platform   *string
}

type DeviceDTO struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	DeviceID     string    `json:"device_id"`
	DeviceName   *string   `json:"device_name,omitempty"`
	Platform     *string   `json:"platform,omitempty"`
	IsActive     bool      `json:"is_active"`
	RegisteredAt time.Time `json:"registered_at"`
}

type MeResponse struct {
	*models.UserResponse
	ActiveDevice *DeviceDTO `json:"active_device,omitempty"`
}

type LecturerDTO struct {
	ID             string    `json:"id"`
	Role           string    `json:"role"`
	FirstName      string    `json:"first_name"`
	LastName       string    `json:"last_name"`
	OtherNames     *string   `json:"other_names,omitempty"`
	Email          string    `json:"email"`
	IsActive       bool      `json:"is_active"`
	DepartmentID   *string   `json:"department_id,omitempty"`
	DepartmentName *string   `json:"department_name,omitempty"`
	FacultyID      *string   `json:"faculty_id,omitempty"`
	Phone          *string   `json:"phone,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type CreateLecturerInput struct {
	ActorID      uuid.UUID
	ActorRole    models.UserRole
	FirstName    string
	LastName     string
	OtherNames   *string
	Email        string
	Password     *string
	DepartmentID *uuid.UUID
	Phone        *string
}

func (s *Service) GetMe(ctx context.Context, userID uuid.UUID) (*MeResponse, error) {
	u, err := s.queries.GetUserByID(ctx, userID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("user not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch user")
	}

	resp := &MeResponse{
		UserResponse: userToResponse(sqlc.User(u)),
	}

	p, err := s.queries.GetProfileByUserID(ctx, userID)
	if err == nil {
		prof := profileToModel(p, s.storage)
		resp.Profile = prof
		resp.BioCompleted = p.CompletedAt.Valid
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to fetch profile")
	}

	dev, err := s.queries.GetActiveDeviceByUser(ctx, userID)
	if err == nil {
		resp.ActiveDevice = deviceToDTO(dev)
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to fetch active device")
	}

	return resp, nil
}

func (s *Service) UpdateMe(ctx context.Context, userID uuid.UUID, in UpdateMeInput) (*MeResponse, error) {
	existing, err := s.queries.GetUserByID(ctx, userID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("user not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch user")
	}

	if existing.Role == sqlc.UserRoleSTUDENT && (in.FirstName != nil || in.LastName != nil || in.OtherNames != nil) {
		return nil, errors.Forbidden("students can only update email and phone; contact an administrator to change name details")
	}

	if in.Email != nil && !strings.EqualFold(*in.Email, existing.Email) {
		taken, err := s.queries.EmailExistsForOtherUser(ctx, sqlc.EmailExistsForOtherUserParams{
			Email: *in.Email,
			ID:    userID,
		})
		if err != nil {
			return nil, errors.DatabaseError("failed to check email uniqueness")
		}
		if taken {
			return nil, errors.Conflict("email already in use", nil)
		}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if in.FirstName != nil || in.LastName != nil || in.OtherNames != nil || in.Email != nil {
		var fn, ln, on, em sql.NullString
		if in.FirstName != nil {
			fn = sql.NullString{String: *in.FirstName, Valid: true}
		}
		if in.LastName != nil {
			ln = sql.NullString{String: *in.LastName, Valid: true}
		}
		if in.OtherNames != nil {
			on = sql.NullString{String: *in.OtherNames, Valid: true}
		}
		if in.Email != nil {
			em = sql.NullString{String: *in.Email, Valid: true}
		}
		if _, err := qtx.UpdateUserDetails(ctx, sqlc.UpdateUserDetailsParams{
			FirstName:  fn,
			LastName:   ln,
			OtherNames: on,
			Email:      em,
			ID:         userID,
		}); err != nil {
			return nil, errors.DatabaseError("failed to update user details")
		}
	}

	if in.Phone != nil {
		if _, err := qtx.UpdateProfilePhone(ctx, sqlc.UpdateProfilePhoneParams{
			UserID: userID,
			Phone:  sql.NullString{String: *in.Phone, Valid: true},
		}); err != nil {
			return nil, errors.DatabaseError("failed to update phone")
		}
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &userID, "UPDATE_PROFILE", "user", &userID, map[string]interface{}{
		"email": existing.Email,
	}, in, "User updated profile details"); err != nil {
		return nil, errors.DatabaseError("failed to log profile update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit profile update")
	}

	return s.GetMe(ctx, userID)
}

func (s *Service) UpdateBio(ctx context.Context, userID uuid.UUID, in UpdateBioInput) (*MeResponse, error) {
	user, err := s.queries.GetUserByID(ctx, userID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("user not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch user")
	}

	dept, err := s.queries.GetDepartmentByID(ctx, in.DepartmentID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify department")
	}

	if dept.FacultyID != in.FacultyID {
		return nil, errors.BadRequest("department does not belong to the specified faculty", nil)
	}

	existingProfile, err := s.queries.GetProfileByUserID(ctx, userID)
	if err == nil && user.Role == sqlc.UserRoleSTUDENT && existingProfile.CompletedAt.Valid {
		if (existingProfile.FacultyID.Valid && existingProfile.FacultyID.UUID != in.FacultyID) ||
			(existingProfile.DepartmentID.Valid && existingProfile.DepartmentID.UUID != in.DepartmentID) ||
			(existingProfile.Level.Valid && int(existingProfile.Level.Int32) != in.Level) {
			return nil, errors.Forbidden("academic bio (faculty, department, level) is locked after completion; contact your HOD or Super Admin")
		}
	}
	hasPicture := err == nil && existingProfile.PictureUrl.Valid && existingProfile.PictureUrl.String != ""

	var completedAt sql.NullTime
	if hasPicture {
		completedAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if _, err := qtx.UpsertProfileBio(ctx, sqlc.UpsertProfileBioParams{
		UserID:       userID,
		Phone:        sql.NullString{String: in.Phone, Valid: true},
		FacultyID:    uuid.NullUUID{UUID: in.FacultyID, Valid: true},
		DepartmentID: uuid.NullUUID{UUID: in.DepartmentID, Valid: true},
		Level:        sql.NullInt32{Int32: int32(in.Level), Valid: true},
		CompletedAt:  completedAt,
	}); err != nil {
		return nil, errors.DatabaseError("failed to update bio")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &userID, "UPDATE_BIO", "profile", &userID, nil, map[string]interface{}{
		"phone":         in.Phone,
		"faculty_id":    in.FacultyID.String(),
		"department_id": in.DepartmentID.String(),
		"level":         in.Level,
	}, "User updated bio information"); err != nil {
		return nil, errors.DatabaseError("failed to record bio update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit bio update")
	}

	return s.GetMe(ctx, userID)
}

func (s *Service) UploadPicture(ctx context.Context, userID uuid.UUID, data []byte) (map[string]interface{}, error) {
	filename, err := s.storage.Save(userID, data)
	if err != nil {
		return nil, err
	}

	existingProfile, profErr := s.queries.GetProfileByUserID(ctx, userID)
	hasBioFields := profErr == nil &&
		existingProfile.Phone.Valid && existingProfile.Phone.String != "" &&
		existingProfile.FacultyID.Valid &&
		existingProfile.DepartmentID.Valid &&
		existingProfile.Level.Valid

	var completedAt sql.NullTime
	if hasBioFields {
		completedAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	updated, err := qtx.UpdateProfilePicture(ctx, sqlc.UpdateProfilePictureParams{
		UserID:      userID,
		PictureUrl:  sql.NullString{String: filename, Valid: true},
		CompletedAt: completedAt,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to save profile picture reference")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &userID, "UPLOAD_PICTURE", "profile", &userID, nil, map[string]string{
		"picture": filename,
	}, "Profile picture uploaded"); err != nil {
		return nil, errors.DatabaseError("failed to log picture upload")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit picture upload")
	}

	return map[string]interface{}{
		"picture_url":   s.storage.SignURL(filename, 1*time.Hour),
		"bio_completed": updated.CompletedAt.Valid,
	}, nil
}

func (s *Service) RegisterDevice(ctx context.Context, userID uuid.UUID, in RegisterDeviceInput) (*DeviceDTO, error) {
	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if err := qtx.DeactivateUserDevices(ctx, userID); err != nil {
		return nil, errors.DatabaseError("failed to deactivate previous devices")
	}

	var devName, platform sql.NullString
	if in.DeviceName != nil && *in.DeviceName != "" {
		devName = sql.NullString{String: *in.DeviceName, Valid: true}
	}
	if in.Platform != nil && *in.Platform != "" {
		platform = sql.NullString{String: *in.Platform, Valid: true}
	}

	dev, err := qtx.RegisterUserDevice(ctx, sqlc.RegisterUserDeviceParams{
		UserID:     userID,
		DeviceID:   in.DeviceID,
		DeviceName: devName,
		Platform:   platform,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to register device")
	}

	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &userID, "REGISTER_DEVICE", "user_device", &dev.ID, nil, map[string]interface{}{
		"device_id":   in.DeviceID,
		"device_name": in.DeviceName,
		"platform":    in.Platform,
	}, "Registered primary check-in device"); err != nil {
		return nil, errors.DatabaseError("failed to log device registration")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit device registration")
	}

	return deviceToDTO(dev), nil
}

func (s *Service) ListLecturers(ctx context.Context, actorID uuid.UUID, actorRole models.UserRole, filterDeptID *uuid.UUID, roleFilter string) ([]LecturerDTO, error) {
	roleFilter = strings.ToUpper(strings.TrimSpace(roleFilter))
	if roleFilter != "" && roleFilter != string(models.RoleLecturer) && roleFilter != string(models.RoleHOD) {
		return nil, errors.BadRequest("role must be LECTURER or HOD", nil)
	}
	var deptNull uuid.NullUUID
	switch actorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
		if filterDeptID != nil {
			deptNull = uuid.NullUUID{UUID: *filterDeptID, Valid: true}
		}
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actorID, Valid: true})
		if err != nil {
			return nil, errors.Forbidden("HOD is not assigned to a department")
		}
		deptNull = uuid.NullUUID{UUID: dept.ID, Valid: true}
	default:
		return nil, errors.Forbidden("only Super Admin or HOD can list lecturers")
	}

	rows, err := s.queries.ListLecturers(ctx, deptNull)
	if err != nil {
		return nil, errors.DatabaseError("failed to list lecturers")
	}

	out := make([]LecturerDTO, 0, len(rows))
	for _, r := range rows {
		if roleFilter != "" && string(r.Role) != roleFilter {
			continue
		}
		dto := LecturerDTO{
			ID:        r.ID.String(),
			Role:      string(r.Role),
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
		if r.DepartmentID.Valid {
			v := r.DepartmentID.UUID.String()
			dto.DepartmentID = &v
		}
		if r.DepartmentName.Valid {
			v := r.DepartmentName.String
			dto.DepartmentName = &v
		}
		if r.FacultyID.Valid {
			v := r.FacultyID.UUID.String()
			dto.FacultyID = &v
		}
		if r.Phone.Valid {
			v := r.Phone.String
			dto.Phone = &v
		}
		out = append(out, dto)
	}
	return out, nil
}

func (s *Service) CreateLecturer(ctx context.Context, in CreateLecturerInput) (interface{}, error) {
	var deptID uuid.UUID
	switch in.ActorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
		if in.DepartmentID == nil {
			return nil, errors.BadRequest("department_id is required", nil)
		}
		deptID = *in.DepartmentID
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: in.ActorID, Valid: true})
		if err != nil {
			return nil, errors.Forbidden("HOD must be assigned to a department")
		}
		if in.DepartmentID != nil && *in.DepartmentID != dept.ID {
			return nil, errors.Forbidden("HOD can only create lecturers in their own department")
		}
		deptID = dept.ID
	default:
		return nil, errors.Forbidden("insufficient permissions")
	}

	// If no password is supplied, issue a one-time invite link per PRD Section 3.
	if in.Password == nil || *in.Password == "" {
		return s.authSvc.CreateInvite(ctx, auth.CreateInviteInput{
			ActorID:      in.ActorID,
			ActorRole:    in.ActorRole,
			Email:        in.Email,
			Role:         models.RoleLecturer,
			DepartmentID: &deptID,
		})
	}

	dept, err := s.queries.GetDepartmentByID(ctx, deptID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify department")
	}

	if _, err := s.queries.GetUserByEmail(ctx, in.Email); err == nil {
		return nil, errors.Conflict("email already registered", nil)
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to check email")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var otherNames sql.NullString
	if in.OtherNames != nil && *in.OtherNames != "" {
		otherNames = sql.NullString{String: *in.OtherNames, Valid: true}
	}

	created, err := qtx.CreateUser(ctx, sqlc.CreateUserParams{
		Role:         sqlc.UserRoleLECTURER,
		FirstName:    in.FirstName,
		LastName:     in.LastName,
		OtherNames:   otherNames,
		Email:        in.Email,
		PasswordHash: auth.HashPassword(*in.Password),
		IsActive:     true,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create lecturer")
	}

	var phoneNull sql.NullString
	if in.Phone != nil && *in.Phone != "" {
		phoneNull = sql.NullString{String: *in.Phone, Valid: true}
	}
	if _, err := qtx.UpsertProfileBio(ctx, sqlc.UpsertProfileBioParams{
		UserID:       created.ID,
		Phone:        phoneNull,
		FacultyID:    uuid.NullUUID{UUID: dept.FacultyID, Valid: true},
		DepartmentID: uuid.NullUUID{UUID: dept.ID, Valid: true},
		CompletedAt:  sql.NullTime{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		return nil, errors.DatabaseError("failed to create lecturer profile")
	}

	role := models.RoleLecturer
	if err := s.ledgerSvc.RecordRoleEvent(ctx, qtx, created.ID, "ASSIGN_ROLE", &role, &dept.ID, "", &in.ActorID, "Lecturer account created"); err != nil {
		return nil, errors.DatabaseError("failed to record role assignment")
	}

	afterRaw, _ := json.Marshal(map[string]interface{}{
		"email":         created.Email,
		"department_id": dept.ID.String(),
	})
	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.ActorID, "CREATE", "lecturer", &created.ID, nil, json.RawMessage(afterRaw), "Lecturer created"); err != nil {
		return nil, errors.DatabaseError("failed to record activity")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit lecturer creation")
	}

	deptStr := dept.ID.String()
	facStr := dept.FacultyID.String()
	return LecturerDTO{
		ID:             created.ID.String(),
		Role:           string(created.Role),
		FirstName:      created.FirstName,
		LastName:       created.LastName,
		OtherNames:     in.OtherNames,
		Email:          created.Email,
		IsActive:       created.IsActive,
		DepartmentID:   &deptStr,
		DepartmentName: &dept.Name,
		FacultyID:      &facStr,
		Phone:          in.Phone,
		CreatedAt:      created.CreatedAt.UTC(),
	}, nil
}

type AdminUpdateStudentProfileInput struct {
	ActorID        uuid.UUID
	ActorRole      models.UserRole
	StudentID      uuid.UUID
	FacultyID      uuid.UUID
	DepartmentID   uuid.UUID
	Level          int
	EnrollmentYear *int
}

func (s *Service) AdminUpdateStudentAcademicProfile(ctx context.Context, in AdminUpdateStudentProfileInput) (*MeResponse, error) {
	target, err := s.queries.GetUserByID(ctx, in.StudentID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("student not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch student")
	}
	if target.Role != sqlc.UserRoleSTUDENT {
		return nil, errors.BadRequest("target user is not a STUDENT", nil)
	}

	dept, err := s.queries.GetDepartmentByID(ctx, in.DepartmentID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("department not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify department")
	}
	if dept.FacultyID != in.FacultyID {
		return nil, errors.BadRequest("department does not belong to the specified faculty", nil)
	}

	existingProf, profErr := s.queries.GetProfileByUserID(ctx, in.StudentID)

	switch in.ActorRole {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD:
		hodDept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: in.ActorID, Valid: true})
		if err != nil {
			return nil, errors.Forbidden("HOD must be assigned to a department")
		}
		if hodDept.ID != in.DepartmentID && (profErr != nil || !existingProf.DepartmentID.Valid || existingProf.DepartmentID.UUID != hodDept.ID) {
			return nil, errors.Forbidden("HOD can only manage academic profiles for students in their department")
		}
	default:
		return nil, errors.Forbidden("insufficient permissions")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if _, err := qtx.AdminUpdateStudentProfile(ctx, sqlc.AdminUpdateStudentProfileParams{
		UserID:       in.StudentID,
		FacultyID:    uuid.NullUUID{UUID: in.FacultyID, Valid: true},
		DepartmentID: uuid.NullUUID{UUID: in.DepartmentID, Valid: true},
		Level:        sql.NullInt32{Int32: int32(in.Level), Valid: true},
	}); err != nil {
		return nil, errors.DatabaseError("failed to update student academic profile")
	}

	if in.EnrollmentYear != nil {
		if err := qtx.UpdateUserEnrollmentYear(ctx, sqlc.UpdateUserEnrollmentYearParams{
			ID:             in.StudentID,
			EnrollmentYear: sql.NullInt32{Int32: int32(*in.EnrollmentYear), Valid: true},
		}); err != nil {
			return nil, errors.DatabaseError("failed to update enrollment year")
		}
	}

	var before interface{}
	if profErr == nil {
		before = map[string]interface{}{
			"faculty_id":      existingProf.FacultyID,
			"department_id":   existingProf.DepartmentID,
			"level":           existingProf.Level,
			"enrollment_year": target.EnrollmentYear,
		}
	}
	if err := s.ledgerSvc.RecordActivity(ctx, qtx, &in.ActorID, "ADMIN_UPDATE_ACADEMIC_PROFILE", "profile", &in.StudentID, before, map[string]interface{}{
		"faculty_id":      in.FacultyID.String(),
		"department_id":   in.DepartmentID.String(),
		"level":           in.Level,
		"enrollment_year": in.EnrollmentYear,
	}, "Administrator updated student academic profile"); err != nil {
		return nil, errors.DatabaseError("failed to log academic profile update")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit academic profile update")
	}

	return s.GetMe(ctx, in.StudentID)
}

func userToResponse(u sqlc.User) *models.UserResponse {
	res := &models.UserResponse{
		ID:        u.ID.String(),
		Role:      models.UserRole(u.Role),
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Email:     u.Email,
		IsActive:  u.IsActive,
		CreatedAt: u.CreatedAt.UTC(),
	}
	if u.OtherNames.Valid {
		v := u.OtherNames.String
		res.OtherNames = &v
	}
	if u.MatricNo.Valid {
		v := u.MatricNo.String
		res.MatricNo = &v
	}
	return res
}

func profileToModel(p sqlc.Profile, storage *PictureStorage) *models.Profile {
	m := &models.Profile{
		UserID:    p.UserID.String(),
		CreatedAt: p.CreatedAt.UTC(),
		UpdatedAt: p.UpdatedAt.UTC(),
	}
	if p.Phone.Valid {
		v := p.Phone.String
		m.Phone = &v
	}
	if p.FacultyID.Valid {
		v := p.FacultyID.UUID.String()
		m.FacultyID = &v
	}
	if p.DepartmentID.Valid {
		v := p.DepartmentID.UUID.String()
		m.DepartmentID = &v
	}
	if p.Level.Valid {
		v := int(p.Level.Int32)
		m.Level = &v
	}
	if p.PictureUrl.Valid && p.PictureUrl.String != "" {
		signed := storage.SignURL(p.PictureUrl.String, 1*time.Hour)
		m.PictureURL = &signed
	}
	if p.CompletedAt.Valid {
		t := p.CompletedAt.Time.UTC()
		m.CompletedAt = &t
	}
	return m
}

func deviceToDTO(d sqlc.UserDevice) *DeviceDTO {
	dto := &DeviceDTO{
		ID:           d.ID.String(),
		UserID:       d.UserID.String(),
		DeviceID:     d.DeviceID,
		IsActive:     d.IsActive,
		RegisteredAt: d.RegisteredAt.UTC(),
	}
	if d.DeviceName.Valid {
		v := d.DeviceName.String
		dto.DeviceName = &v
	}
	if d.Platform.Valid {
		v := d.Platform.String
		dto.Platform = &v
	}
	return dto
}
