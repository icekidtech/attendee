package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/config"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
)

type Service struct {
	database     *db.DB
	queries      *sqlc.Queries
	tokenManager *TokenManager
	emailSender  *email.EmailSender
	cfg          *config.Config
}

func NewService(database *db.DB, tm *TokenManager, emailSender *email.EmailSender, cfg *config.Config) *Service {
	return &Service{
		database:     database,
		queries:      sqlc.New(database.DB),
		tokenManager: tm,
		emailSender:  emailSender,
		cfg:          cfg,
	}
}

type SignupInput struct {
	FirstName      string
	LastName       string
	OtherNames     *string
	Email          string
	Password       string
	MatricNo       *string
	EnrollmentYear *int
}

type CreateInviteInput struct {
	ActorID      uuid.UUID
	ActorRole    models.UserRole
	Email        string
	Role         models.UserRole
	DepartmentID *uuid.UUID
}

type InviteResult struct {
	ID             string     `json:"id"`
	Email          string     `json:"email"`
	Role           string     `json:"role"`
	DepartmentID   *string    `json:"department_id,omitempty"`
	ExpiresAt      time.Time  `json:"expires_at"`
	AcceptedAt     *time.Time `json:"accepted_at,omitempty"`
	AcceptedUserID *string    `json:"accepted_user_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	InviteToken    string     `json:"invite_token,omitempty"`
}

type AcceptInviteInput struct {
	Token      string
	FirstName  string
	LastName   string
	OtherNames *string
	Password   string
	Phone      *string
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func GenerateOpaqueToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Service) SignupStudent(ctx context.Context, in SignupInput) (*models.UserResponse, *TokenPair, error) {
	if in.MatricNo == nil || strings.TrimSpace(*in.MatricNo) == "" {
		return nil, nil, errors.ValidationError("validation failed", []map[string]string{
			{"field": "matric_no", "message": "matric_no is required for student signup"},
		})
	}
	matric := strings.TrimSpace(*in.MatricNo)

	if _, err := s.queries.GetUserByEmail(ctx, in.Email); err == nil {
		return nil, nil, errors.Conflict("email already registered", nil)
	} else if err != sql.ErrNoRows {
		return nil, nil, errors.DatabaseError("failed to check user existence")
	}

	if exists, err := s.queries.MatricExists(ctx, sql.NullString{String: matric, Valid: true}); err != nil {
		return nil, nil, errors.DatabaseError("failed to check matric number")
	} else if exists {
		return nil, nil, errors.Conflict("matric number already registered", nil)
	}

	passwordHash := HashPassword(in.Password)

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var otherNames sql.NullString
	if in.OtherNames != nil && *in.OtherNames != "" {
		otherNames = sql.NullString{String: *in.OtherNames, Valid: true}
	}

	enrollYear := int32(time.Now().UTC().Year())
	if in.EnrollmentYear != nil {
		enrollYear = int32(*in.EnrollmentYear)
	} else if activeSess, activeErr := qtx.GetActiveAcademicSession(ctx); activeErr == nil {
		enrollYear = activeSess.Year
	}

	created, err := qtx.CreateUser(ctx, sqlc.CreateUserParams{
		Role:           sqlc.UserRoleSTUDENT,
		FirstName:      in.FirstName,
		LastName:       in.LastName,
		OtherNames:     otherNames,
		Email:          in.Email,
		PasswordHash:   passwordHash,
		MatricNo:       sql.NullString{String: matric, Valid: true},
		IsActive:       true,
		EnrollmentYear: sql.NullInt32{Int32: enrollYear, Valid: true},
	})
	if err != nil {
		return nil, nil, errors.DatabaseError("failed to create user")
	}

	if _, err := qtx.EnsureProfile(ctx, created.ID); err != nil {
		return nil, nil, errors.DatabaseError("failed to create user profile")
	}

	if _, err := qtx.InsertRoleLedger(ctx, sqlc.InsertRoleLedgerParams{
		UserID:  created.ID,
		Action:  "ASSIGN_ROLE",
		Role:    sqlc.NullUserRole{UserRole: sqlc.UserRoleSTUDENT, Valid: true},
		ActorID: uuid.NullUUID{UUID: created.ID, Valid: true},
		Reason:  sql.NullString{String: "Student self-signup", Valid: true},
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to record role assignment")
	}

	afterJSON, _ := json.Marshal(map[string]interface{}{
		"email":     created.Email,
		"role":      created.Role,
		"matric_no": matric,
	})
	if _, err := qtx.InsertActivityLedger(ctx, sqlc.InsertActivityLedgerParams{
		ActorID:  uuid.NullUUID{UUID: created.ID, Valid: true},
		Action:   "SIGNUP",
		Entity:   "user",
		EntityID: uuid.NullUUID{UUID: created.ID, Valid: true},
		After:    sql.NullString{String: string(afterJSON), Valid: len(afterJSON) > 0},
		Reason:   sql.NullString{String: "Student account created", Valid: true},
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to record activity")
	}

	userModel := sqlcGetRowToModel(created)
	tokens, err := s.tokenManager.GenerateTokens(userModel)
	if err != nil {
		return nil, nil, errors.InternalError("failed to generate tokens")
	}

	if _, err := qtx.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    created.ID,
		TokenHash: HashToken(tokens.RefreshToken),
		FamilyID:  uuid.New(),
		ExpiresAt: time.Now().UTC().Add(s.tokenManager.RefreshTokenTTL()),
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to persist refresh token")
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, errors.DatabaseError("failed to commit signup")
	}

	if s.emailSender != nil {
		dashboardURL := "http://localhost:3000/student/dashboard"
		if s.cfg != nil && s.cfg.FrontendStudentURL != "" {
			dashboardURL = s.cfg.FrontendStudentURL + "/dashboard"
		}
		_ = s.emailSender.SendWelcomeEmail(created.Email, email.WelcomeData{
			FirstName:    created.FirstName,
			LastName:     created.LastName,
			Email:        created.Email,
			Role:         string(created.Role),
			MatricNo:     matric,
			DashboardURL: dashboardURL,
		})
	}

	return ToUserResponse(userModel), tokens, nil
}

func (s *Service) Login(ctx context.Context, emailAddr, password string, staffOnly bool) (*models.UserResponse, *TokenPair, error) {
	u, err := s.queries.GetUserByEmail(ctx, emailAddr)
	if err == sql.ErrNoRows {
		return nil, nil, errors.Unauthorized("invalid email or password")
	} else if err != nil {
		return nil, nil, errors.DatabaseError("failed to fetch user")
	}

	if staffOnly && u.Role == sqlc.UserRoleSTUDENT {
		return nil, nil, errors.Unauthorized("staff access required")
	}

	if !u.IsActive {
		return nil, nil, errors.Unauthorized("account is inactive")
	}

	if !VerifyPassword(u.PasswordHash, password) {
		return nil, nil, errors.Unauthorized("invalid email or password")
	}

	userModel := sqlcGetRowToModel(u)
	tokens, err := s.tokenManager.GenerateTokens(userModel)
	if err != nil {
		return nil, nil, errors.InternalError("failed to generate tokens")
	}

	if _, err := s.queries.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    u.ID,
		TokenHash: HashToken(tokens.RefreshToken),
		FamilyID:  uuid.New(),
		ExpiresAt: time.Now().UTC().Add(s.tokenManager.RefreshTokenTTL()),
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to store refresh token")
	}

	return ToUserResponse(userModel), tokens, nil
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (*TokenPair, error) {
	claims, err := s.tokenManager.VerifyRefreshToken(refreshToken)
	if err != nil {
		return nil, errors.Unauthorized("invalid or expired refresh token")
	}

	tokenHash := HashToken(refreshToken)
	stored, err := s.queries.GetRefreshTokenByHash(ctx, tokenHash)
	if err == sql.ErrNoRows {
		return nil, errors.Unauthorized("refresh token not recognized")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to look up refresh token")
	}

	// Reuse detection: if an already-revoked token is replayed, revoke the entire token family.
	if stored.RevokedAt.Valid {
		_ = s.queries.RevokeRefreshTokenFamily(ctx, stored.FamilyID)
		return nil, errors.Unauthorized("refresh token reuse detected; session revoked")
	}

	if time.Now().UTC().After(stored.ExpiresAt) {
		return nil, errors.Unauthorized("refresh token expired")
	}

	uid, err := uuid.Parse(claims.Subject)
	if err != nil {
		return nil, errors.Unauthorized("invalid refresh token subject")
	}

	u, err := s.queries.GetUserByID(ctx, uid)
	if err != nil {
		return nil, errors.Unauthorized("user not found")
	}
	if !u.IsActive {
		return nil, errors.Unauthorized("account is inactive")
	}

	userModel := sqlcGetRowToModel(u)
	newTokens, err := s.tokenManager.GenerateTokens(userModel)
	if err != nil {
		return nil, errors.InternalError("failed to generate tokens")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	inserted, err := qtx.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    u.ID,
		TokenHash: HashToken(newTokens.RefreshToken),
		FamilyID:  stored.FamilyID,
		ExpiresAt: time.Now().UTC().Add(s.tokenManager.RefreshTokenTTL()),
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to rotate refresh token")
	}

	if err := qtx.RevokeAndReplaceRefreshToken(ctx, sqlc.RevokeAndReplaceRefreshTokenParams{
		ID:           stored.ID,
		ReplacedByID: uuid.NullUUID{UUID: inserted.ID, Valid: true},
	}); err != nil {
		return nil, errors.DatabaseError("failed to revoke old refresh token")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit token rotation")
	}

	return newTokens, nil
}

func (s *Service) Logout(ctx context.Context, refreshToken string, authenticatedUserID *uuid.UUID) error {
	if refreshToken != "" {
		return s.queries.RevokeRefreshTokenByHash(ctx, HashToken(refreshToken))
	}
	if authenticatedUserID != nil {
		return s.queries.RevokeAllUserRefreshTokens(ctx, *authenticatedUserID)
	}
	return errors.BadRequest("refresh_token or bearer token required", nil)
}

func (s *Service) ForgotPassword(ctx context.Context, emailAddr string) error {
	u, err := s.queries.GetUserByEmail(ctx, emailAddr)
	if err == sql.ErrNoRows {
		return nil // Do not leak account existence
	} else if err != nil {
		return errors.DatabaseError("failed to fetch user")
	}
	if !u.IsActive {
		return nil
	}

	token, err := GenerateOpaqueToken(32)
	if err != nil {
		return errors.InternalError("failed to generate reset token")
	}
	expiresAt := time.Now().UTC().Add(2 * time.Hour)

	if err := s.queries.UpsertPasswordResetToken(ctx, sqlc.UpsertPasswordResetTokenParams{
		UserID:    u.ID,
		Token:     token,
		ExpiresAt: expiresAt,
	}); err != nil {
		return errors.DatabaseError("failed to create reset token")
	}

	if s.emailSender != nil {
		base := "http://localhost:3000"
		if s.cfg != nil {
			if u.Role == sqlc.UserRoleSTUDENT && s.cfg.FrontendStudentURL != "" {
				resetURL := fmt.Sprintf("%s/reset-password?token=%s", strings.TrimRight(s.cfg.FrontendStudentURL, "/"), url.QueryEscape(token))
				_ = s.emailSender.SendPasswordResetEmail(u.Email, email.PasswordResetData{
					FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, ResetURL: resetURL, ExpiryHours: 2,
				})
				return nil
			}
			if s.cfg.FrontendAdminURL != "" {
				resetURL := fmt.Sprintf("%s/reset-password?token=%s", strings.TrimRight(s.cfg.FrontendAdminURL, "/"), url.QueryEscape(token))
				_ = s.emailSender.SendPasswordResetEmail(u.Email, email.PasswordResetData{
					FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, ResetURL: resetURL, ExpiryHours: 2,
				})
				return nil
			}
		}
		resetURL := fmt.Sprintf("%s/reset-password?token=%s", base, url.QueryEscape(token))
		_ = s.emailSender.SendPasswordResetEmail(u.Email, email.PasswordResetData{
			FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, ResetURL: resetURL, ExpiryHours: 2,
		})
	}
	return nil
}

func (s *Service) VerifyResetToken(ctx context.Context, token string) (map[string]interface{}, error) {
	row, err := s.queries.GetValidPasswordResetToken(ctx, token)
	if err == sql.ErrNoRows {
		return nil, errors.BadRequest("invalid or expired reset token", nil)
	} else if err != nil {
		return nil, errors.DatabaseError("failed to verify token")
	}

	return map[string]interface{}{
		"valid": true,
		"user": map[string]interface{}{
			"id":        row.UserID.String(),
			"email":     row.Email,
			"role":      string(row.Role),
			"firstName": row.FirstName,
			"lastName":  row.LastName,
		},
	}, nil
}

func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	row, err := s.queries.GetValidPasswordResetToken(ctx, token)
	if err == sql.ErrNoRows {
		return errors.BadRequest("invalid or expired reset token", nil)
	} else if err != nil {
		return errors.DatabaseError("failed to verify token")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	if err := qtx.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{
		ID:           row.UserID,
		PasswordHash: HashPassword(newPassword),
	}); err != nil {
		return errors.DatabaseError("failed to update password")
	}

	_ = qtx.DeletePasswordResetTokenByUser(ctx, row.UserID)
	_ = qtx.RevokeAllUserRefreshTokens(ctx, row.UserID)

	if _, err := qtx.InsertActivityLedger(ctx, sqlc.InsertActivityLedgerParams{
		ActorID:  uuid.NullUUID{UUID: row.UserID, Valid: true},
		Action:   "PASSWORD_RESET",
		Entity:   "user",
		EntityID: uuid.NullUUID{UUID: row.UserID, Valid: true},
		Reason:   sql.NullString{String: "Password reset completed", Valid: true},
	}); err != nil {
		return errors.DatabaseError("failed to record password reset")
	}

	if err := tx.Commit(); err != nil {
		return errors.DatabaseError("failed to commit password reset")
	}
	return nil
}

func (s *Service) CreateInvite(ctx context.Context, in CreateInviteInput) (*InviteResult, error) {
	if _, err := s.queries.GetUserByEmail(ctx, in.Email); err == nil {
		return nil, errors.Conflict("a user with this email already exists", nil)
	} else if err != sql.ErrNoRows {
		return nil, errors.DatabaseError("failed to check existing user")
	}

	var deptID *uuid.UUID
	var deptName string

	switch in.ActorRole {
	case models.RoleSuperAdmin:
		if in.Role != models.RoleHOD && in.Role != models.RoleLecturer {
			return nil, errors.BadRequest("invites may only be created for HOD or LECTURER", nil)
		}
		if in.DepartmentID == nil {
			return nil, errors.BadRequest("department_id is required when inviting HOD or LECTURER", nil)
		}
		dept, err := s.queries.GetDepartmentByID(ctx, *in.DepartmentID)
		if err == sql.ErrNoRows {
			return nil, errors.NotFound("department not found")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify department")
		}
		deptID = &dept.ID
		deptName = dept.Name

	case models.RoleHOD:
		if in.Role != models.RoleLecturer {
			return nil, errors.Forbidden("HOD can only invite LECTURER accounts")
		}
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: in.ActorID, Valid: true})
		if err == sql.ErrNoRows {
			return nil, errors.Forbidden("HOD must be assigned to a department before inviting lecturers")
		} else if err != nil {
			return nil, errors.DatabaseError("failed to verify HOD department")
		}
		if in.DepartmentID != nil && *in.DepartmentID != dept.ID {
			return nil, errors.Forbidden("HOD can only invite lecturers to their own department")
		}
		deptID = &dept.ID
		deptName = dept.Name

	default:
		return nil, errors.Forbidden("only Super Admin or HOD can issue invites")
	}

	rawToken, err := GenerateOpaqueToken(32)
	if err != nil {
		return nil, errors.InternalError("failed to generate invite token")
	}
	expiresAt := time.Now().UTC().Add(72 * time.Hour)

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var deptNull uuid.NullUUID
	if deptID != nil {
		deptNull = uuid.NullUUID{UUID: *deptID, Valid: true}
	}

	inv, err := qtx.CreateInvite(ctx, sqlc.CreateInviteParams{
		Email:        in.Email,
		Role:         sqlc.UserRole(in.Role),
		DepartmentID: deptNull,
		TokenHash:    HashToken(rawToken),
		InvitedBy:    in.ActorID,
		ExpiresAt:    expiresAt,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to create invite")
	}

	afterJSON, _ := json.Marshal(map[string]interface{}{
		"email":         inv.Email,
		"role":          inv.Role,
		"department_id": deptID,
	})
	if _, err := qtx.InsertActivityLedger(ctx, sqlc.InsertActivityLedgerParams{
		ActorID:  uuid.NullUUID{UUID: in.ActorID, Valid: true},
		Action:   "CREATE_INVITE",
		Entity:   "invite",
		EntityID: uuid.NullUUID{UUID: inv.ID, Valid: true},
		After:    sql.NullString{String: string(afterJSON), Valid: len(afterJSON) > 0},
		Reason:   sql.NullString{String: fmt.Sprintf("Invited %s as %s", inv.Email, inv.Role), Valid: true},
	}); err != nil {
		return nil, errors.DatabaseError("failed to record invite activity")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.DatabaseError("failed to commit invite")
	}

	if s.emailSender != nil {
		base := "http://localhost:3000/admin"
		if s.cfg != nil && s.cfg.FrontendAdminURL != "" {
			base = strings.TrimRight(s.cfg.FrontendAdminURL, "/")
		}
		_ = s.emailSender.SendInviteEmail(inv.Email, email.InviteData{
			Email:          inv.Email,
			Role:           string(inv.Role),
			DepartmentName: deptName,
			InviteURL:      fmt.Sprintf("%s/accept-invite?token=%s", base, url.QueryEscape(rawToken)),
			ExpiryHours:    72,
		})
	}

	res := &InviteResult{
		ID:        inv.ID.String(),
		Email:     inv.Email,
		Role:      string(inv.Role),
		ExpiresAt: inv.ExpiresAt.UTC(),
		CreatedAt: inv.CreatedAt.UTC(),
	}
	if s.cfg == nil || s.cfg.Env != "production" {
		res.InviteToken = rawToken
	}
	if inv.DepartmentID.Valid {
		v := inv.DepartmentID.UUID.String()
		res.DepartmentID = &v
	}
	return res, nil
}

func (s *Service) ListInvites(ctx context.Context, actorID uuid.UUID, actorRole models.UserRole) ([]InviteResult, error) {
	var deptNull uuid.NullUUID
	switch actorRole {
	case models.RoleSuperAdmin:
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actorID, Valid: true})
		if err != nil {
			return nil, errors.Forbidden("HOD is not assigned to a department")
		}
		deptNull = uuid.NullUUID{UUID: dept.ID, Valid: true}
	default:
		return nil, errors.Forbidden("only Super Admin or HOD can list invites")
	}

	rows, err := s.queries.ListInvites(ctx, deptNull)
	if err != nil {
		return nil, errors.DatabaseError("failed to list invites")
	}

	out := make([]InviteResult, 0, len(rows))
	for _, r := range rows {
		item := InviteResult{
			ID:        r.ID.String(),
			Email:     r.Email,
			Role:      string(r.Role),
			ExpiresAt: r.ExpiresAt.UTC(),
			CreatedAt: r.CreatedAt.UTC(),
		}
		if r.DepartmentID.Valid {
			v := r.DepartmentID.UUID.String()
			item.DepartmentID = &v
		}
		if r.AcceptedAt.Valid {
			t := r.AcceptedAt.Time.UTC()
			item.AcceptedAt = &t
		}
		if r.AcceptedUserID.Valid {
			v := r.AcceptedUserID.UUID.String()
			item.AcceptedUserID = &v
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) AcceptInvite(ctx context.Context, in AcceptInviteInput) (*models.UserResponse, *TokenPair, error) {
	inv, err := s.queries.GetInviteByTokenHash(ctx, HashToken(in.Token))
	if err == sql.ErrNoRows {
		return nil, nil, errors.BadRequest("invalid invite token", nil)
	} else if err != nil {
		return nil, nil, errors.DatabaseError("failed to fetch invite")
	}

	if inv.AcceptedAt.Valid {
		return nil, nil, errors.Conflict("invite has already been accepted", nil)
	}
	if time.Now().UTC().After(inv.ExpiresAt) {
		return nil, nil, errors.BadRequest("invite token has expired", nil)
	}

	if _, err := s.queries.GetUserByEmail(ctx, inv.Email); err == nil {
		return nil, nil, errors.Conflict("an account with this email already exists", nil)
	} else if err != sql.ErrNoRows {
		return nil, nil, errors.DatabaseError("failed to check user existence")
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var otherNames sql.NullString
	if in.OtherNames != nil && *in.OtherNames != "" {
		otherNames = sql.NullString{String: *in.OtherNames, Valid: true}
	}

	created, err := qtx.CreateUser(ctx, sqlc.CreateUserParams{
		Role:         inv.Role,
		FirstName:    in.FirstName,
		LastName:     in.LastName,
		OtherNames:   otherNames,
		Email:        inv.Email,
		PasswordHash: HashPassword(in.Password),
		IsActive:     true,
	})
	if err != nil {
		return nil, nil, errors.DatabaseError("failed to create invited user")
	}

	var facultyNull uuid.NullUUID
	if inv.DepartmentID.Valid {
		dept, err := qtx.GetDepartmentByID(ctx, inv.DepartmentID.UUID)
		if err == nil {
			facultyNull = uuid.NullUUID{UUID: dept.FacultyID, Valid: true}
		}
	}
	var phoneNull sql.NullString
	if in.Phone != nil && *in.Phone != "" {
		phoneNull = sql.NullString{String: *in.Phone, Valid: true}
	}
	if _, err := qtx.UpsertProfileBio(ctx, sqlc.UpsertProfileBioParams{
		UserID:       created.ID,
		Phone:        phoneNull,
		FacultyID:    facultyNull,
		DepartmentID: inv.DepartmentID,
		CompletedAt:  sql.NullTime{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to create profile for invited user")
	}

	if inv.Role == sqlc.UserRoleHOD && inv.DepartmentID.Valid {
		if _, err := qtx.AssignDepartmentHOD(ctx, sqlc.AssignDepartmentHODParams{
			ID:        inv.DepartmentID.UUID,
			HodUserID: uuid.NullUUID{UUID: created.ID, Valid: true},
		}); err != nil {
			return nil, nil, errors.DatabaseError("failed to assign HOD to department")
		}
		if _, err := qtx.InsertRoleLedger(ctx, sqlc.InsertRoleLedgerParams{
			UserID:       created.ID,
			Action:       "ASSIGN_HOD",
			Role:         sqlc.NullUserRole{UserRole: sqlc.UserRoleHOD, Valid: true},
			DepartmentID: inv.DepartmentID,
			ActorID:      uuid.NullUUID{UUID: inv.InvitedBy, Valid: true},
			Reason:       sql.NullString{String: "HOD accepted invite", Valid: true},
		}); err != nil {
			return nil, nil, errors.DatabaseError("failed to log HOD assignment")
		}
	}

	if _, err := qtx.InsertRoleLedger(ctx, sqlc.InsertRoleLedgerParams{
		UserID:       created.ID,
		Action:       "ASSIGN_ROLE",
		Role:         sqlc.NullUserRole{UserRole: inv.Role, Valid: true},
		DepartmentID: inv.DepartmentID,
		ActorID:      uuid.NullUUID{UUID: inv.InvitedBy, Valid: true},
		Reason:       sql.NullString{String: "Invite accepted", Valid: true},
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to record role assignment")
	}

	if err := qtx.MarkInviteAccepted(ctx, inv.ID); err != nil {
		return nil, nil, errors.DatabaseError("failed to mark invite accepted")
	}

	afterJSON, _ := json.Marshal(map[string]interface{}{
		"email": inv.Email,
		"role":  inv.Role,
	})
	if _, err := qtx.InsertActivityLedger(ctx, sqlc.InsertActivityLedgerParams{
		ActorID:  uuid.NullUUID{UUID: created.ID, Valid: true},
		Action:   "ACCEPT_INVITE",
		Entity:   "invite",
		EntityID: uuid.NullUUID{UUID: inv.ID, Valid: true},
		After:    sql.NullString{String: string(afterJSON), Valid: len(afterJSON) > 0},
		Reason:   sql.NullString{String: "Account onboarded via invite", Valid: true},
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to record invite acceptance")
	}

	userModel := sqlcGetRowToModel(created)
	tokens, err := s.tokenManager.GenerateTokens(userModel)
	if err != nil {
		return nil, nil, errors.InternalError("failed to generate tokens")
	}

	if _, err := qtx.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    created.ID,
		TokenHash: HashToken(tokens.RefreshToken),
		FamilyID:  uuid.New(),
		ExpiresAt: time.Now().UTC().Add(s.tokenManager.RefreshTokenTTL()),
	}); err != nil {
		return nil, nil, errors.DatabaseError("failed to store refresh token")
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, errors.DatabaseError("failed to commit invite acceptance")
	}

	return ToUserResponse(userModel), tokens, nil
}

func ToUserResponse(user *models.User) *models.UserResponse {
	return &models.UserResponse{
		ID:         user.ID,
		Role:       user.Role,
		FirstName:  user.FirstName,
		LastName:   user.LastName,
		OtherNames: user.OtherNames,
		Email:      user.Email,
		MatricNo:   user.MatricNo,
		IsActive:   user.IsActive,
		CreatedAt:  user.CreatedAt.UTC(),
	}
}

func sqlcGetRowToModel(r sqlc.User) *models.User {
	u := &models.User{
		ID:           r.ID.String(),
		Role:         models.UserRole(r.Role),
		FirstName:    r.FirstName,
		LastName:     r.LastName,
		Email:        r.Email,
		PasswordHash: r.PasswordHash,
		IsActive:     r.IsActive,
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
	if r.OtherNames.Valid {
		v := r.OtherNames.String
		u.OtherNames = &v
	}
	if r.MatricNo.Valid {
		v := r.MatricNo.String
		u.MatricNo = &v
	}
	if r.EnrollmentYear.Valid {
		v := int(r.EnrollmentYear.Int32)
		u.EnrollmentYear = &v
	}
	return u
}
