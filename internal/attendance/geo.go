package attendance

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
)

const earthRadiusMeters = 6371000.0

// HaversineMeters calculates the great-circle distance in meters between two WGS84 coordinates.
func HaversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	toRad := func(deg float64) float64 { return deg * math.Pi / 180.0 }
	dLat := toRad(lat2 - lat1)
	dLng := toRad(lng2 - lng1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*
			math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusMeters * c
}

// GenerateSessionCode generates a cryptographically random numeric code of 4 to 6 digits.
func GenerateSessionCode(digits int) (string, error) {
	if digits < 4 || digits > 6 {
		digits = 6
	}
	maxVal := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
	n, err := rand.Int(rand.Reader, maxVal)
	if err != nil {
		return "", fmt.Errorf("generate session code: %w", err)
	}
	return fmt.Sprintf("%0*d", digits, n.Int64()), nil
}

// HashSessionCode hashes a short session code with HMAC-SHA256 using the application signing secret.
func HashSessionCode(code, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySessionCode performs constant-time verification of a submitted session code.
func VerifySessionCode(code, expectedHash, secret string) bool {
	computed := HashSessionCode(code, secret)
	return hmac.Equal([]byte(computed), []byte(expectedHash))
}
