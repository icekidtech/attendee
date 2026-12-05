package ledger

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
)

func TestVerifySessionChain(t *testing.T) {
	sessionID := uuid.New()
	studentID := uuid.New()
	actorID := uuid.New()
	t1 := time.Date(2026, 12, 3, 10, 0, 0, 123000, time.UTC)
	t2 := t1.Add(30 * time.Second)

	id1 := uuid.New()
	h1 := ComputeAttendanceRowHash(GenesisHash, HashInput{
		ID:        id1,
		SessionID: sessionID,
		StudentID: studentID,
		EntryType: "CHECK_IN",
		Status:    "PRESENT",
		ActorID:   actorID,
		ActorRole: "STUDENT",
		Source:    "STUDENT_APP",
		DeviceID:  "dev-1",
		CreatedAt: t1,
	})

	id2 := uuid.New()
	h2 := ComputeAttendanceRowHash(h1, HashInput{
		ID:         id2,
		SessionID:  sessionID,
		StudentID:  studentID,
		EntryType:  "CORRECTION",
		Status:     "LATE",
		CorrectsID: id1.String(),
		Reason:     "Arrived after 15 mins",
		ActorID:    actorID,
		ActorRole:  "LECTURER",
		Source:     "CORRECTION",
		CreatedAt:  t2,
	})

	entries := []sqlc.ListAllSessionLedgerAscRow{
		{
			Seq:       1,
			ID:        id1,
			SessionID: sessionID,
			StudentID: studentID,
			EntryType: "CHECK_IN",
			Status:    sql.NullString{String: "PRESENT", Valid: true},
			ActorID:   actorID,
			ActorRole: sqlc.UserRoleSTUDENT,
			Source:    "STUDENT_APP",
			DeviceID:  sql.NullString{String: "dev-1", Valid: true},
			PrevHash:  sql.NullString{String: GenesisHash, Valid: true},
			RowHash:   h1,
			CreatedAt: t1,
		},
		{
			Seq:        2,
			ID:         id2,
			SessionID:  sessionID,
			StudentID:  studentID,
			EntryType:  "CORRECTION",
			Status:     sql.NullString{String: "LATE", Valid: true},
			CorrectsID: uuid.NullUUID{UUID: id1, Valid: true},
			Reason:     sql.NullString{String: "Arrived after 15 mins", Valid: true},
			ActorID:    actorID,
			ActorRole:  sqlc.UserRoleLECTURER,
			Source:     "CORRECTION",
			PrevHash:   sql.NullString{String: h1, Valid: true},
			RowHash:    h2,
			CreatedAt:  t2,
		},
	}

	ok, err := VerifySessionChain(entries)
	if !ok || err != nil {
		t.Fatalf("expected valid chain, got ok=%v err=%v", ok, err)
	}

	// Tamper with status on row 1
	entries[0].Status = sql.NullString{String: "EXCUSED", Valid: true}
	ok, err = VerifySessionChain(entries)
	if ok || err == nil {
		t.Fatal("expected tampered chain to fail verification")
	}
}
