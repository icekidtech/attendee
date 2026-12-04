package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/models"
)

type Actor struct {
	UserID uuid.UUID
	Role   models.UserRole
}

type Service struct {
	database *db.DB
	queries  *sqlc.Queries
}

func NewService(database *db.DB) *Service {
	return &Service{
		database: database,
		queries:  sqlc.New(database.DB),
	}
}

type AppendEntryParams struct {
	SessionID       uuid.UUID
	StudentID       uuid.UUID
	EntryType       string
	Status          sql.NullString
	CorrectsID      uuid.NullUUID
	Reason          sql.NullString
	ActorID         uuid.UUID
	ActorRole       sqlc.UserRole
	Source          string
	DeviceID        sql.NullString
	Lat             sql.NullFloat64
	Lng             sql.NullFloat64
	ClientTimestamp sql.NullTime
	IdempotencyKey  sql.NullString
}

type SessionLedgerEntryDTO struct {
	Seq             int64      `json:"seq"`
	ID              string     `json:"id"`
	SessionID       string     `json:"session_id"`
	StudentID       string     `json:"student_id"`
	StudentName     string     `json:"student_name,omitempty"`
	StudentMatricNo *string    `json:"student_matric_no,omitempty"`
	EntryType       string     `json:"entry_type"`
	Status          *string    `json:"status,omitempty"`
	CorrectsID      *string    `json:"corrects_id,omitempty"`
	Reason          *string    `json:"reason,omitempty"`
	ActorID         string     `json:"actor_id"`
	ActorName       string     `json:"actor_name,omitempty"`
	ActorRole       string     `json:"actor_role"`
	Source          string     `json:"source"`
	DeviceID        *string    `json:"device_id,omitempty"`
	Lat             *float64   `json:"lat,omitempty"`
	Lng             *float64   `json:"lng,omitempty"`
	ClientTimestamp *time.Time `json:"client_timestamp,omitempty"`
	PrevHash        *string    `json:"prev_hash,omitempty"`
	RowHash         string     `json:"row_hash"`
	CreatedAt       time.Time  `json:"created_at"`
}

type AuditFilter struct {
	ActorID   *uuid.UUID
	Entity    *string
	EntityID  *uuid.UUID
	Action    *string
	From      *time.Time
	To        *time.Time
	CursorSeq *int64
	Limit     int32
}

type AuditEntryDTO struct {
	Seq        int64           `json:"seq"`
	ID         string          `json:"id"`
	ActorID    *string         `json:"actor_id,omitempty"`
	ActorName  string          `json:"actor_name,omitempty"`
	ActorEmail *string         `json:"actor_email,omitempty"`
	ActorRole  *string         `json:"actor_role,omitempty"`
	Action     string          `json:"action"`
	Entity     string          `json:"entity"`
	EntityID   *string         `json:"entity_id,omitempty"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	Reason     *string         `json:"reason,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

func (s *Service) RecordActivity(ctx context.Context, q *sqlc.Queries, actorID *uuid.UUID, action, entity string, entityID *uuid.UUID, before, after interface{}, reason string) error {
	if q == nil {
		q = s.queries
	}
	var actorNull uuid.NullUUID
	if actorID != nil && *actorID != uuid.Nil {
		actorNull = uuid.NullUUID{UUID: *actorID, Valid: true}
	}
	var entityNull uuid.NullUUID
	if entityID != nil && *entityID != uuid.Nil {
		entityNull = uuid.NullUUID{UUID: *entityID, Valid: true}
	}
	beforeJSON, err := marshalOptionalJSON(before)
	if err != nil {
		return err
	}
	afterJSON, err := marshalOptionalJSON(after)
	if err != nil {
		return err
	}
	var reasonNull sql.NullString
	if reason != "" {
		reasonNull = sql.NullString{String: reason, Valid: true}
	}

	_, err = q.InsertActivityLedger(ctx, sqlc.InsertActivityLedgerParams{
		ActorID:  actorNull,
		Action:   action,
		Entity:   entity,
		EntityID: entityNull,
		Before:   sql.NullString{String: string(beforeJSON), Valid: len(beforeJSON) > 0},
		After:    sql.NullString{String: string(afterJSON), Valid: len(afterJSON) > 0},
		Reason:   reasonNull,
	})
	return err
}

func (s *Service) RecordRoleEvent(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, action string, role *models.UserRole, deptID *uuid.UUID, permName string, actorID *uuid.UUID, reason string) error {
	if q == nil {
		q = s.queries
	}
	var nullRole sqlc.NullUserRole
	if role != nil {
		nullRole = sqlc.NullUserRole{UserRole: sqlc.UserRole(*role), Valid: true}
	}
	var deptNull uuid.NullUUID
	if deptID != nil && *deptID != uuid.Nil {
		deptNull = uuid.NullUUID{UUID: *deptID, Valid: true}
	}
	var permNull sql.NullString
	if permName != "" {
		permNull = sql.NullString{String: permName, Valid: true}
	}
	var actorNull uuid.NullUUID
	if actorID != nil && *actorID != uuid.Nil {
		actorNull = uuid.NullUUID{UUID: *actorID, Valid: true}
	}
	var reasonNull sql.NullString
	if reason != "" {
		reasonNull = sql.NullString{String: reason, Valid: true}
	}

	_, err := q.InsertRoleLedger(ctx, sqlc.InsertRoleLedgerParams{
		UserID:         userID,
		Action:         action,
		Role:           nullRole,
		DepartmentID:   deptNull,
		PermissionName: permNull,
		ActorID:        actorNull,
		Reason:         reasonNull,
	})
	return err
}

func (s *Service) EmitDomainEvent(ctx context.Context, q *sqlc.Queries, eventType string, recipientUserID *uuid.UUID, payload interface{}) error {
	if q == nil {
		q = s.queries
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var recip uuid.NullUUID
	if recipientUserID != nil && *recipientUserID != uuid.Nil {
		recip = uuid.NullUUID{UUID: *recipientUserID, Valid: true}
	}
	_, err = q.InsertDomainEvent(ctx, sqlc.InsertDomainEventParams{
		EventType:       eventType,
		RecipientUserID: recip,
		Payload:         raw,
	})
	return err
}

// AppendAttendanceEntry acquires an advisory lock on the session, computes the next tamper-evident
// SHA-256 chain hash, and inserts the row inside the caller's transaction.
func (s *Service) AppendAttendanceEntry(ctx context.Context, q *sqlc.Queries, p AppendEntryParams) (sqlc.AppendAttendanceLedgerRow, error) {
	if err := q.AcquireSessionLedgerLock(ctx, p.SessionID.String()); err != nil {
		return sqlc.AppendAttendanceLedgerRow{}, fmt.Errorf("acquire session ledger lock: %w", err)
	}

	prevHash := GenesisHash
	latestHash, err := q.GetLatestAttendanceRowHash(ctx, p.SessionID)
	if err == nil && latestHash != "" {
		prevHash = latestHash
	} else if err != nil && err != sql.ErrNoRows {
		return sqlc.AppendAttendanceLedgerRow{}, fmt.Errorf("get latest row hash: %w", err)
	}

	entryID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	correctsIDStr := ""
	if p.CorrectsID.Valid {
		correctsIDStr = p.CorrectsID.UUID.String()
	}

	rowHash := ComputeAttendanceRowHash(prevHash, HashInput{
		ID:         entryID,
		SessionID:  p.SessionID,
		StudentID:  p.StudentID,
		EntryType:  p.EntryType,
		Status:     p.Status.String,
		CorrectsID: correctsIDStr,
		Reason:     p.Reason.String,
		ActorID:    p.ActorID,
		ActorRole:  string(p.ActorRole),
		Source:     p.Source,
		DeviceID:   p.DeviceID.String,
		CreatedAt:  now,
	})

	return q.AppendAttendanceLedger(ctx, sqlc.AppendAttendanceLedgerParams{
		ID:              entryID,
		SessionID:       p.SessionID,
		StudentID:       p.StudentID,
		EntryType:       p.EntryType,
		Status:          p.Status,
		CorrectsID:      p.CorrectsID,
		Reason:          p.Reason,
		ActorID:         p.ActorID,
		ActorRole:       p.ActorRole,
		Source:          p.Source,
		DeviceID:        p.DeviceID,
		Lat:             p.Lat,
		Lng:             p.Lng,
		ClientTimestamp: p.ClientTimestamp,
		IdempotencyKey:  p.IdempotencyKey,
		PrevHash:        sql.NullString{String: prevHash, Valid: true},
		RowHash:         rowHash,
		CreatedAt:       now,
	})
}

func (s *Service) CorrectEntry(ctx context.Context, actor Actor, entryID uuid.UUID, newStatus, reason string) (SessionLedgerEntryDTO, error) {
	return s.mutateAttendanceEntry(ctx, actor, entryID, "CORRECTION", &newStatus, reason)
}

func (s *Service) VoidEntry(ctx context.Context, actor Actor, entryID uuid.UUID, reason string) (SessionLedgerEntryDTO, error) {
	return s.mutateAttendanceEntry(ctx, actor, entryID, "VOID", nil, reason)
}

func (s *Service) mutateAttendanceEntry(ctx context.Context, actor Actor, entryID uuid.UUID, mutationType string, newStatus *string, reason string) (SessionLedgerEntryDTO, error) {
	if actor.Role == models.RoleStudent {
		return SessionLedgerEntryDTO{}, errors.Forbidden("students cannot correct or void attendance entries")
	}

	target, err := s.queries.GetAttendanceLedgerEntryByID(ctx, entryID)
	if err == sql.ErrNoRows {
		return SessionLedgerEntryDTO{}, errors.NotFound("ledger entry not found")
	} else if err != nil {
		return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to load ledger entry")
	}

	if target.StudentID == actor.UserID {
		return SessionLedgerEntryDTO{}, errors.Forbidden("cannot correct or void your own attendance record")
	}

	settings, err := s.queries.GetSchoolSettings(ctx)
	if err != nil {
		return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to load school settings")
	}

	switch actor.Role {
	case models.RoleSuperAdmin:
		// Allowed across all departments and windows.
	case models.RoleHOD, models.RoleAdmin:
		if actor.Role == models.RoleHOD {
			dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
			if err == sql.ErrNoRows || (err == nil && dept.ID != target.DepartmentID) {
				return SessionLedgerEntryDTO{}, errors.Forbidden("HOD can only manage attendance entries in their department")
			} else if err != nil {
				return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to verify HOD department")
			}
		}
	case models.RoleLecturer:
		if target.LecturerID != actor.UserID {
			return SessionLedgerEntryDTO{}, errors.Forbidden("lecturer can only modify entries in their own sessions")
		}
		windowEnd := target.OpensAt.Add(time.Duration(settings.LecturerCorrectionWindowDays) * 24 * time.Hour)
		if time.Now().UTC().After(windowEnd) {
			return SessionLedgerEntryDTO{}, errors.Custom(403, errors.CodeCorrectionWindowExpired, "lecturer correction window has expired; HOD or Super Admin approval required", map[string]interface{}{
				"window_days": settings.LecturerCorrectionWindowDays,
				"expired_at":  windowEnd.UTC().Format(time.RFC3339),
			})
		}
	default:
		return SessionLedgerEntryDTO{}, errors.Forbidden("insufficient permissions")
	}

	if target.EntryType == "FLAG" || target.EntryType == "VOID" {
		return SessionLedgerEntryDTO{}, errors.BadRequest("cannot correct or void a FLAG or VOID entry", nil)
	}

	tx, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to start transaction")
	}
	defer tx.Rollback()
	qtx := s.queries.WithTx(tx)

	var statusNull sql.NullString
	if newStatus != nil {
		statusNull = sql.NullString{String: *newStatus, Valid: true}
	}

	source := "CORRECTION"
	if mutationType == "VOID" {
		source = "VOID"
	}

	inserted, err := s.AppendAttendanceEntry(ctx, qtx, AppendEntryParams{
		SessionID:  target.SessionID,
		StudentID:  target.StudentID,
		EntryType:  mutationType,
		Status:     statusNull,
		CorrectsID: uuid.NullUUID{UUID: target.ID, Valid: true},
		Reason:     sql.NullString{String: reason, Valid: true},
		ActorID:    actor.UserID,
		ActorRole:  sqlc.UserRole(actor.Role),
		Source:     source,
	})
	if err != nil {
		return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to append ledger entry")
	}

	eventType := "ATTENDANCE_CORRECTED"
	if mutationType == "VOID" {
		eventType = "ATTENDANCE_VOIDED"
	}
	if err := s.EmitDomainEvent(ctx, qtx, eventType, &target.StudentID, map[string]interface{}{
		"session_id":       target.SessionID.String(),
		"target_entry_id":  target.ID.String(),
		"new_entry_id":     inserted.ID.String(),
		"previous_status":  target.Status.String,
		"new_status":       statusNull.String,
		"reason":           reason,
		"actor_id":         actor.UserID.String(),
		"actor_role":       string(actor.Role),
	}); err != nil {
		return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to record notification event")
	}

	if err := tx.Commit(); err != nil {
		return SessionLedgerEntryDTO{}, errors.DatabaseError("failed to commit transaction")
	}

	return fromAppendRow(inserted), nil
}

func (s *Service) ListSessionLedger(ctx context.Context, actor Actor, sessionID uuid.UUID, cursorSeq *int64, limit int32, verify bool) (map[string]interface{}, error) {
	sess, err := s.queries.GetAttendanceSessionByID(ctx, sessionID)
	if err == sql.ErrNoRows {
		return nil, errors.NotFound("session not found")
	} else if err != nil {
		return nil, errors.DatabaseError("failed to fetch session")
	}

	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil || dept.ID != sess.DepartmentID {
			return nil, errors.Forbidden("HOD can only view session ledgers in their department")
		}
	case models.RoleLecturer:
		if sess.LecturerID != actor.UserID {
			return nil, errors.Forbidden("lecturer can only view ledger for their own classes")
		}
	default:
		return nil, errors.Forbidden("students cannot view full session ledger")
	}

	if limit <= 0 || limit > 200 {
		limit = 50
	}

	var cur sql.NullInt64
	if cursorSeq != nil {
		cur = sql.NullInt64{Int64: *cursorSeq, Valid: true}
	}

	rows, err := s.queries.ListSessionLedgerCursor(ctx, sqlc.ListSessionLedgerCursorParams{
		SessionID: sessionID,
		CursorSeq: cur,
		PageLimit: limit + 1,
	})
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch session ledger")
	}

	hasMore := false
	if int32(len(rows)) > limit {
		hasMore = true
		rows = rows[:limit]
	}

	items := make([]SessionLedgerEntryDTO, 0, len(rows))
	var nextCursor *int64
	for _, r := range rows {
		dto := SessionLedgerEntryDTO{
			Seq:         r.Seq,
			ID:          r.ID.String(),
			SessionID:   r.SessionID.String(),
			StudentID:   r.StudentID.String(),
			StudentName: fmt.Sprint(r.StudentName),
			EntryType:   r.EntryType,
			ActorID:     r.ActorID.String(),
			ActorName:   fmt.Sprint(r.ActorName),
			ActorRole:   string(r.ActorRole),
			Source:      r.Source,
			RowHash:     r.RowHash,
			CreatedAt:   r.CreatedAt.UTC(),
		}
		if r.StudentMatricNo.Valid {
			v := r.StudentMatricNo.String
			dto.StudentMatricNo = &v
		}
		if r.Status.Valid {
			v := r.Status.String
			dto.Status = &v
		}
		if r.CorrectsID.Valid {
			v := r.CorrectsID.UUID.String()
			dto.CorrectsID = &v
		}
		if r.Reason.Valid {
			v := r.Reason.String
			dto.Reason = &v
		}
		if r.DeviceID.Valid {
			v := r.DeviceID.String
			dto.DeviceID = &v
		}
		if r.Lat.Valid {
			v := r.Lat.Float64
			dto.Lat = &v
		}
		if r.Lng.Valid {
			v := r.Lng.Float64
			dto.Lng = &v
		}
		if r.ClientTimestamp.Valid {
			t := r.ClientTimestamp.Time.UTC()
			dto.ClientTimestamp = &t
		}
		if r.PrevHash.Valid {
			v := r.PrevHash.String
			dto.PrevHash = &v
		}
		items = append(items, dto)
		seq := r.Seq
		nextCursor = &seq
	}

	resp := map[string]interface{}{
		"session_id": sessionID.String(),
		"data":       items,
		"has_more":   hasMore,
	}
	if hasMore && nextCursor != nil {
		resp["next_cursor"] = *nextCursor
	}

	if verify {
		allRows, err := s.queries.ListAllSessionLedgerAsc(ctx, sessionID)
		if err != nil {
			return nil, errors.DatabaseError("failed to verify ledger hash chain")
		}
		valid, verifyErr := VerifySessionChain(allRows)
		resp["chain_valid"] = valid
		if verifyErr != nil {
			resp["chain_error"] = verifyErr.Error()
		}
	}

	return resp, nil
}

func (s *Service) ListAuditActivity(ctx context.Context, actor Actor, filter AuditFilter) (map[string]interface{}, error) {
	var deptNull uuid.NullUUID
	switch actor.Role {
	case models.RoleSuperAdmin, models.RoleAdmin:
	case models.RoleHOD:
		dept, err := s.queries.GetDepartmentByHODUserID(ctx, uuid.NullUUID{UUID: actor.UserID, Valid: true})
		if err != nil {
			return nil, errors.Forbidden("HOD must be assigned to a department to view audit logs")
		}
		deptNull = uuid.NullUUID{UUID: dept.ID, Valid: true}
	default:
		return nil, errors.Forbidden("only Super Admin and HOD can view audit logs")
	}

	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	params := sqlc.ListActivityAuditCursorParams{
		DepartmentID: deptNull,
		PageLimit:    limit + 1,
	}
	if filter.ActorID != nil {
		params.ActorID = uuid.NullUUID{UUID: *filter.ActorID, Valid: true}
	}
	if filter.Entity != nil && *filter.Entity != "" {
		params.Entity = sql.NullString{String: *filter.Entity, Valid: true}
	}
	if filter.EntityID != nil {
		params.EntityID = uuid.NullUUID{UUID: *filter.EntityID, Valid: true}
	}
	if filter.Action != nil && *filter.Action != "" {
		params.Action = sql.NullString{String: *filter.Action, Valid: true}
	}
	if filter.From != nil {
		params.FromTs = sql.NullTime{Time: filter.From.UTC(), Valid: true}
	}
	if filter.To != nil {
		params.ToTs = sql.NullTime{Time: filter.To.UTC(), Valid: true}
	}
	if filter.CursorSeq != nil {
		params.CursorSeq = sql.NullInt64{Int64: *filter.CursorSeq, Valid: true}
	}

	rows, err := s.queries.ListActivityAuditCursor(ctx, params)
	if err != nil {
		return nil, errors.DatabaseError("failed to fetch audit logs")
	}

	hasMore := false
	if int32(len(rows)) > limit {
		hasMore = true
		rows = rows[:limit]
	}

	items := make([]AuditEntryDTO, 0, len(rows))
	var nextCursor *int64
	for _, r := range rows {
		dto := AuditEntryDTO{
			Seq:       r.Seq,
			ID:        r.ID.String(),
			ActorName: fmt.Sprint(r.ActorName),
			Action:    r.Action,
			Entity:    r.Entity,
			CreatedAt: r.CreatedAt.UTC(),
		}
		if r.Before.Valid {
			dto.Before = json.RawMessage(r.Before.String)
		}
		if r.After.Valid {
			dto.After = json.RawMessage(r.After.String)
		}
		if r.ActorID.Valid {
			v := r.ActorID.UUID.String()
			dto.ActorID = &v
		}
		if r.ActorEmail.Valid {
			v := r.ActorEmail.String
			dto.ActorEmail = &v
		}
		if r.ActorRole.Valid {
			v := string(r.ActorRole.UserRole)
			dto.ActorRole = &v
		}
		if r.EntityID.Valid {
			v := r.EntityID.UUID.String()
			dto.EntityID = &v
		}
		if r.Reason.Valid {
			v := r.Reason.String
			dto.Reason = &v
		}
		items = append(items, dto)
		seq := r.Seq
		nextCursor = &seq
	}

	resp := map[string]interface{}{
		"data":     items,
		"has_more": hasMore,
	}
	if hasMore && nextCursor != nil {
		resp["next_cursor"] = *nextCursor
	}
	return resp, nil
}

func fromAppendRow(r sqlc.AppendAttendanceLedgerRow) SessionLedgerEntryDTO {
	dto := SessionLedgerEntryDTO{
		Seq:       r.Seq,
		ID:        r.ID.String(),
		SessionID: r.SessionID.String(),
		StudentID: r.StudentID.String(),
		EntryType: r.EntryType,
		ActorID:   r.ActorID.String(),
		ActorRole: string(r.ActorRole),
		Source:    r.Source,
		RowHash:   r.RowHash,
		CreatedAt: r.CreatedAt.UTC(),
	}
	if r.Status.Valid {
		v := r.Status.String
		dto.Status = &v
	}
	if r.CorrectsID.Valid {
		v := r.CorrectsID.UUID.String()
		dto.CorrectsID = &v
	}
	if r.Reason.Valid {
		v := r.Reason.String
		dto.Reason = &v
	}
	if r.DeviceID.Valid {
		v := r.DeviceID.String
		dto.DeviceID = &v
	}
	if r.Lat.Valid {
		v := r.Lat.Float64
		dto.Lat = &v
	}
	if r.Lng.Valid {
		v := r.Lng.Float64
		dto.Lng = &v
	}
	if r.ClientTimestamp.Valid {
		t := r.ClientTimestamp.Time.UTC()
		dto.ClientTimestamp = &t
	}
	if r.PrevHash.Valid {
		v := r.PrevHash.String
		dto.PrevHash = &v
	}
	return dto
}

func marshalOptionalJSON(v interface{}) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	if raw, ok := v.(json.RawMessage); ok {
		return raw, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return b, nil
}
