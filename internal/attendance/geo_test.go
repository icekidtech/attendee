package attendance

import (
	"testing"
	"time"

	"github.com/icekidtech/attendee/internal/orgs"
)

func TestHaversineMeters(t *testing.T) {
	// Identical coordinates -> 0 meters
	if d := HaversineMeters(6.517, 3.398, 6.517, 3.398); d != 0 {
		t.Fatalf("expected 0m, got %v", d)
	}

	// ~111m per 0.001 degree latitude
	d := HaversineMeters(6.5170, 3.3980, 6.5180, 3.3980)
	if d < 105 || d > 118 {
		t.Fatalf("expected ~111m, got %.2f", d)
	}
}

func TestSessionCodeHashAndVerify(t *testing.T) {
	code, err := GenerateSessionCode(6)
	if err != nil {
		t.Fatalf("GenerateSessionCode failed: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code)
	}

	secret := "test-signing-secret"
	hash := HashSessionCode(code, secret)
	if !VerifySessionCode(code, hash, secret) {
		t.Fatal("expected valid session code to verify")
	}
	if VerifySessionCode("000000", hash, secret) && code != "000000" {
		t.Fatal("expected wrong session code to fail")
	}
	if VerifySessionCode(code, hash, "other-secret") {
		t.Fatal("expected wrong secret to fail")
	}
}

func TestVenueQRSignAndVerify(t *testing.T) {
	venueID := "11111111-1111-1111-1111-111111111111"
	secret := "venue-qr-secret"
	payload := orgs.SignVenueQR(venueID, secret, time.Now().UTC())

	if !orgs.VerifyVenueQR(payload, venueID, secret) {
		t.Fatal("expected valid QR payload to verify")
	}
	if orgs.VerifyVenueQR(payload, "22222222-2222-2222-2222-222222222222", secret) {
		t.Fatal("expected QR payload for wrong venue to fail")
	}
	if orgs.VerifyVenueQR(payload+"tamper", venueID, secret) {
		t.Fatal("expected tampered QR payload to fail")
	}
}
