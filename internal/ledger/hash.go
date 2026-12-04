package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/db/sqlc"
)

const GenesisHash = "GENESIS"

// HashInput contains the immutable fields covered by an attendance ledger row hash.
type HashInput struct {
	ID         uuid.UUID
	SessionID  uuid.UUID
	StudentID  uuid.UUID
	EntryType  string
	Status     string
	CorrectsID string
	Reason     string
	ActorID    uuid.UUID
	ActorRole  string
	Source     string
	DeviceID   string
	CreatedAt  time.Time
}

// ComputeAttendanceRowHash computes a deterministic SHA-256 hash chaining prevHash with the row fields.
func ComputeAttendanceRowHash(prevHash string, row HashInput) string {
	if prevHash == "" {
		prevHash = GenesisHash
	}
	ts := row.CreatedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
	canonical := strings.Join([]string{
		prevHash,
		row.ID.String(),
		row.SessionID.String(),
		row.StudentID.String(),
		row.EntryType,
		row.Status,
		row.CorrectsID,
		row.Reason,
		row.ActorID.String(),
		row.ActorRole,
		row.Source,
		row.DeviceID,
		ts,
	}, "|")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// VerifySessionChain verifies every entry's prev_hash link and recomputes row_hash in sequence order.
func VerifySessionChain(entries []sqlc.ListAllSessionLedgerAscRow) (bool, error) {
	expectedPrev := GenesisHash
	for _, entry := range entries {
		actualPrev := ""
		if entry.PrevHash.Valid {
			actualPrev = entry.PrevHash.String
		}
		if actualPrev != expectedPrev {
			return false, fmt.Errorf("chain broken at seq %d: expected prev_hash %q, got %q", entry.Seq, expectedPrev, actualPrev)
		}

		correctsID := ""
		if entry.CorrectsID.Valid {
			correctsID = entry.CorrectsID.UUID.String()
		}
		expectedHash := ComputeAttendanceRowHash(actualPrev, HashInput{
			ID:         entry.ID,
			SessionID:  entry.SessionID,
			StudentID:  entry.StudentID,
			EntryType:  entry.EntryType,
			Status:     entry.Status.String,
			CorrectsID: correctsID,
			Reason:     entry.Reason.String,
			ActorID:    entry.ActorID,
			ActorRole:  string(entry.ActorRole),
			Source:     entry.Source,
			DeviceID:   entry.DeviceID.String,
			CreatedAt:  entry.CreatedAt,
		})
		if entry.RowHash != expectedHash {
			return false, fmt.Errorf("tampered row at seq %d: expected row_hash %q, got %q", entry.Seq, expectedHash, entry.RowHash)
		}
		expectedPrev = entry.RowHash
	}
	return true, nil
}
