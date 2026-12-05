package orgs

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SignVenueQR produces a tamper-proof HMAC-SHA256 QR payload for a venue wall poster.
// Format: v1.<venue_id>.<issued_unix>.<hex_hmac>
func SignVenueQR(venueID, secret string, issuedAt time.Time) string {
	ts := issuedAt.UTC().Unix()
	msg := fmt.Sprintf("v1.%s.%d", venueID, ts)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(msg))
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("%s.%s", msg, sig)
}

// VerifyVenueQR validates the HMAC signature and venue binding of a scanned venue QR payload.
func VerifyVenueQR(payload, expectedVenueID, secret string) bool {
	parts := strings.Split(strings.TrimSpace(payload), ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return false
	}
	if parts[1] != expectedVenueID {
		return false
	}
	if _, err := strconv.ParseInt(parts[2], 10, 64); err != nil {
		return false
	}

	msg := fmt.Sprintf("v1.%s.%s", parts[1], parts[2])
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(msg))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expectedSig), []byte(parts[3]))
}
