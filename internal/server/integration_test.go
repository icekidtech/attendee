package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/auth"
	"github.com/icekidtech/attendee/internal/config"
	"github.com/icekidtech/attendee/internal/db"
	"github.com/icekidtech/attendee/internal/email"
	"github.com/icekidtech/attendee/internal/errors"
	"github.com/icekidtech/attendee/internal/logger"
	"github.com/icekidtech/attendee/internal/rbac"
)

type testEnv struct {
	t        *testing.T
	app      *fiber.App
	database *db.DB
	services *Services
	cfg      *config.Config
}

func setupIntegrationEnv(t *testing.T) *testEnv {
	t.Helper()

	host := os.Getenv("TEST_DB_HOST")
	port := os.Getenv("TEST_DB_PORT")
	user := os.Getenv("TEST_DB_USER")
	pass := os.Getenv("TEST_DB_PASSWORD")
	name := os.Getenv("TEST_DB_NAME")
	if host == "" || port == "" || name == "" {
		t.Skip("Skipping Postgres integration test (set TEST_DB_HOST, TEST_DB_PORT, TEST_DB_NAME)")
	}
	if user == "" {
		user = "postgres"
	}
	if pass == "" {
		pass = "postgres"
	}

	_ = logger.Init(false)

	database, err := db.New(host, port, user, pass, name, "disable")
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// Clean public schema so migrations run cleanly from scratch
	if _, err := database.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset public schema: %v", err)
	}

	if err := database.ApplyMigrations("../../db/migrations"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	// Verify idempotent re-run
	if err := database.ApplyMigrations("../../db/migrations"); err != nil {
		t.Fatalf("re-apply migrations idempotently: %v", err)
	}

	if err := rbac.InitializeRBAC(database); err != nil {
		t.Fatalf("initialize RBAC: %v", err)
	}

	uploadDir := t.TempDir()
	cfg := &config.Config{
		Port:               "0",
		Env:                "test",
		SigningSecret:      "integration-signing-secret-1234567890",
		UploadDir:          uploadDir,
		FrontendAdminURL:   "http://localhost:3000/admin",
		FrontendStudentURL: "http://localhost:3000/student",
		AutoCloseInterval:  30 * time.Second,
		RateLimitEnabled:   false,
		ReconnectGraceMins: 5,
		JWT: config.JWTConfig{
			Secret:          "integration-jwt-secret-1234567890",
			AccessTokenTTL:  "15m",
			RefreshTokenTTL: "7d",
		},
	}

	tm := auth.NewTokenManager(cfg.JWT.Secret, 15*time.Minute, 7*24*time.Hour)
	rbacMgr := rbac.New(database)
	emailSender := email.New("", "noreply@attendee.local")

	app := fiber.New(fiber.Config{
		AppName:      "Attendee Integration Test",
		ErrorHandler: errors.Handler,
	})
	services := SetupRoutes(app, database, tm, rbacMgr, emailSender, cfg)

	return &testEnv{
		t:        t,
		app:      app,
		database: database,
		services: services,
		cfg:      cfg,
	}
}

func (e *testEnv) req(method, path, token string, body interface{}, headers ...map[string]string) (int, []byte) {
	e.t.Helper()
	var reader io.Reader
	hasBody := false
	if body != nil {
		hasBody = true
		switch v := body.(type) {
		case string:
			reader = bytes.NewBufferString(v)
		case []byte:
			reader = bytes.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				e.t.Fatalf("marshal body: %v", err)
			}
			reader = bytes.NewReader(b)
		}
	}

	req := httptest.NewRequest(method, path, reader)
	if hasBody {
		if _, isStr := body.(string); isStr {
			req.Header.Set("Content-Type", "text/csv")
		} else {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, hm := range headers {
		for k, v := range hm {
			req.Header.Set(k, v)
		}
	}

	resp, err := e.app.Test(req, 10000)
	if err != nil {
		e.t.Fatalf("app.Test %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read response %s %s: %v", method, path, err)
	}
	return resp.StatusCode, raw
}

func decodeMap(t *testing.T, raw []byte) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode JSON %q: %v", string(raw), err)
	}
	return m
}

func makeTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func (e *testEnv) uploadMultipartPicture(token string, imgBytes []byte) (int, []byte) {
	e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("picture", "avatar.png")
	if err != nil {
		e.t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(imgBytes); err != nil {
		e.t.Fatalf("write png bytes: %v", err)
	}
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/me/picture", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := e.app.Test(req, 10000)
	if err != nil {
		e.t.Fatalf("upload picture request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (e *testEnv) seedSuperAdmin(email, password string) string {
	e.t.Helper()
	var id string
	err := e.database.QueryRow(
		`INSERT INTO users (role, first_name, last_name, email, password_hash, is_active)
		 VALUES ('SUPER_ADMIN', 'Super', 'Admin', $1, $2, TRUE)
		 RETURNING id`,
		email, auth.HashPassword(password),
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("seed super admin: %v", err)
	}
	return id
}

func TestPRDIntegrationEndToEnd(t *testing.T) {
	env := setupIntegrationEnv(t)

	// -------------------------------------------------------------------------
	// 1. Health, Ready, Metrics
	// -------------------------------------------------------------------------
	code, _ := env.req(http.MethodGet, "/health", "", nil)
	if code != 200 {
		t.Fatalf("expected /health 200, got %d", code)
	}
	code, _ = env.req(http.MethodGet, "/ready", "", nil)
	if code != 200 {
		t.Fatalf("expected /ready 200, got %d", code)
	}

	// -------------------------------------------------------------------------
	// 2. Super Admin Auth, Refresh Rotation, Reuse Detection, Password Reset
	// -------------------------------------------------------------------------
	saID := env.seedSuperAdmin("superadmin@school.edu", "SuperPass123!")

	code, raw := env.req(http.MethodPost, "/api/v1/auth/admin/login", "", map[string]string{
		"email":    "superadmin@school.edu",
		"password": "SuperPass123!",
	})
	if code != 200 {
		t.Fatalf("super admin login failed (%d): %s", code, raw)
	}
	loginMap := decodeMap(t, raw)
	tokens := loginMap["tokens"].(map[string]interface{})
	saToken := tokens["access_token"].(string)
	saRefresh1 := tokens["refresh_token"].(string)

	// Rotate refresh token
	code, raw = env.req(http.MethodPost, "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": saRefresh1,
	})
	if code != 200 {
		t.Fatalf("refresh rotation failed (%d): %s", code, raw)
	}
	tokens2 := decodeMap(t, raw)["tokens"].(map[string]interface{})
	saToken = tokens2["access_token"].(string)
	saRefresh2 := tokens2["refresh_token"].(string)

	// Replay saRefresh1 -> must fail AND revoke family (so saRefresh2 also fails)
	code, _ = env.req(http.MethodPost, "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": saRefresh1,
	})
	if code != 401 {
		t.Fatalf("expected 401 on refresh token reuse, got %d", code)
	}
	code, _ = env.req(http.MethodPost, "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": saRefresh2,
	})
	if code != 401 {
		t.Fatalf("expected 401 after family revocation, got %d", code)
	}

	// Re-login & test logout
	code, raw = env.req(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "superadmin@school.edu",
		"password": "SuperPass123!",
	})
	if code != 200 {
		t.Fatalf("re-login failed (%d): %s", code, raw)
	}
	tokens3 := decodeMap(t, raw)["tokens"].(map[string]interface{})
	saToken = tokens3["access_token"].(string)
	saRefresh3 := tokens3["refresh_token"].(string)

	code, _ = env.req(http.MethodPost, "/api/v1/auth/logout", saToken, map[string]string{
		"refresh_token": saRefresh3,
	})
	if code != 200 {
		t.Fatalf("logout failed: %d", code)
	}
	code, _ = env.req(http.MethodPost, "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": saRefresh3,
	})
	if code != 401 {
		t.Fatalf("expected logged out refresh token to be rejected, got %d", code)
	}

	// -------------------------------------------------------------------------
	// 3. Organisation Setup: Faculty, 2 Departments, Invites for HODs & Lecturer
	// -------------------------------------------------------------------------
	code, raw = env.req(http.MethodPost, "/api/v1/faculties", saToken, map[string]string{
		"name": "Faculty of Computing",
	})
	if code != 201 {
		t.Fatalf("create faculty failed (%d): %s", code, raw)
	}
	facultyID := decodeMap(t, raw)["id"].(string)

	code, raw = env.req(http.MethodPost, "/api/v1/departments", saToken, map[string]interface{}{
		"faculty_id":     facultyID,
		"name":           "Computer Science",
		"years_of_study": 4,
	})
	if code != 201 {
		t.Fatalf("create dept1 failed (%d): %s", code, raw)
	}
	dept1ID := decodeMap(t, raw)["id"].(string)

	code, raw = env.req(http.MethodPost, "/api/v1/departments", saToken, map[string]interface{}{
		"faculty_id":     facultyID,
		"name":           "Cyber Security",
		"years_of_study": 4,
	})
	if code != 201 {
		t.Fatalf("create dept2 failed (%d): %s", code, raw)
	}
	dept2ID := decodeMap(t, raw)["id"].(string)

	// Super Admin invites HOD1
	code, raw = env.req(http.MethodPost, "/api/v1/invites", saToken, map[string]interface{}{
		"email":         "hod1@school.edu",
		"role":          "HOD",
		"department_id": dept1ID,
	})
	if code != 201 {
		t.Fatalf("invite HOD1 failed (%d): %s", code, raw)
	}
	hodInviteToken := decodeMap(t, raw)["invite_token"].(string)

	// HOD1 accepts invite
	code, raw = env.req(http.MethodPost, "/api/v1/auth/accept-invite", "", map[string]string{
		"token":      hodInviteToken,
		"first_name": "Grace",
		"last_name":  "Hopper",
		"password":   "HodPass123!",
	})
	if code != 201 {
		t.Fatalf("HOD1 accept invite failed (%d): %s", code, raw)
	}
	hodResp := decodeMap(t, raw)
	hod1Token := hodResp["tokens"].(map[string]interface{})["access_token"].(string)

	// HOD1 invites Lecturer1
	code, raw = env.req(http.MethodPost, "/api/v1/invites", hod1Token, map[string]interface{}{
		"email": "lecturer1@school.edu",
		"role":  "LECTURER",
	})
	if code != 201 {
		t.Fatalf("HOD1 invite lecturer failed (%d): %s", code, raw)
	}
	lectInviteToken := decodeMap(t, raw)["invite_token"].(string)

	code, raw = env.req(http.MethodPost, "/api/v1/auth/accept-invite", "", map[string]string{
		"token":      lectInviteToken,
		"first_name": "Alan",
		"last_name":  "Turing",
		"password":   "LectPass123!",
	})
	if code != 201 {
		t.Fatalf("lecturer accept invite failed (%d): %s", code, raw)
	}
	lectResp := decodeMap(t, raw)
	lect1ID := lectResp["user"].(map[string]interface{})["id"].(string)
	lect1Token := lectResp["tokens"].(map[string]interface{})["access_token"].(string)

	// -------------------------------------------------------------------------
	// 4. Venue + Signed QR, Courses, Scope Isolation, Classes, Enrolment Ledger
	// -------------------------------------------------------------------------
	venueLat, venueLng := 6.5170, 3.3980
	code, raw = env.req(http.MethodPost, "/api/v1/venues", hod1Token, map[string]interface{}{
		"name":      "LT 101",
		"latitude":  venueLat,
		"longitude": venueLng,
		"radius_m":  50,
	})
	if code != 201 {
		t.Fatalf("create venue failed (%d): %s", code, raw)
	}
	venueMap := decodeMap(t, raw)
	venueID := venueMap["id"].(string)
	venueQR := venueMap["qr_payload"].(string)

	// HOD1 cannot create course in dept2 (scope enforcement)
	code, _ = env.req(http.MethodPost, "/api/v1/courses", hod1Token, map[string]interface{}{
		"department_id": dept2ID,
		"code":          "CYB101",
		"title":         "Intro Cyber",
	})
	if code != 403 {
		t.Fatalf("expected 403 when HOD1 creates course in dept2, got %d", code)
	}

	// HOD1 creates course in dept1
	code, raw = env.req(http.MethodPost, "/api/v1/courses", hod1Token, map[string]interface{}{
		"department_id": dept1ID,
		"code":          "CSC101",
		"title":         "Algorithms",
	})
	if code != 201 {
		t.Fatalf("create course failed (%d): %s", code, raw)
	}
	course1ID := decodeMap(t, raw)["id"].(string)

	// Create class
	code, raw = env.req(http.MethodPost, "/api/v1/classes", hod1Token, map[string]interface{}{
		"course_id":   course1ID,
		"lecturer_id": lect1ID,
		"venue_id":    venueID,
		"title":       "CSC101 Lecture",
		"semester":    "2026/2027-1",
		"schedule": []map[string]string{
			{"weekday": "MON", "start_time": "09:00", "end_time": "11:00"},
			{"weekday": "WED", "start_time": "09:00", "end_time": "11:00"},
		},
	})
	if code != 201 {
		t.Fatalf("create class failed (%d): %s", code, raw)
	}
	class1ID := decodeMap(t, raw)["id"].(string)

	// Students sign up
	signupStudent := func(first, last, emailAddr, matric string) (string, string) {
		c, r := env.req(http.MethodPost, "/api/v1/auth/signup", "", map[string]string{
			"first_name": first,
			"last_name":  last,
			"email":      emailAddr,
			"password":   "StudPass123!",
			"matric_no":  matric,
		})
		if c != 201 {
			t.Fatalf("signup %s failed (%d): %s", emailAddr, c, r)
		}
		m := decodeMap(t, r)
		return m["user"].(map[string]interface{})["id"].(string), m["tokens"].(map[string]interface{})["access_token"].(string)
	}

	s1ID, s1Token := signupStudent("Ada", "Lovelace", "ada@student.edu", "CSC/2026/001")
	s2ID, s2Token := signupStudent("Charles", "Babbage", "charles@student.edu", "CSC/2026/002")
	s3ID, s3Token := signupStudent("Katherine", "Johnson", "katherine@student.edu", "CSC/2026/003")

	// Password reset flow check on Student3
	code, _ = env.req(http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]string{
		"email": "katherine@student.edu",
	})
	if code != 200 {
		t.Fatalf("forgot password failed: %d", code)
	}
	var resetTok string
	if err := env.database.QueryRow(`SELECT token FROM password_reset_tokens WHERE user_id = $1`, s3ID).Scan(&resetTok); err != nil {
		t.Fatalf("fetch reset token: %v", err)
	}
	code, _ = env.req(http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{
		"token":        resetTok,
		"new_password": "NewStudPass123!",
	})
	if code != 200 {
		t.Fatalf("reset password failed: %d", code)
	}
	code, _ = env.req(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "katherine@student.edu",
		"password": "NewStudPass123!",
	})
	if code != 200 {
		t.Fatalf("login with reset password failed: %d", code)
	}

	// Enrol Student1, Drop Student1, Re-enrol Student1, CSV import Student2 & Student3
	code, _ = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/enrolments", lect1Token, map[string]string{
		"student_id": s1ID,
	})
	if code != 201 {
		t.Fatalf("enrol s1 failed: %d", code)
	}
	code, _ = env.req(http.MethodDelete, "/api/v1/classes/"+class1ID+"/enrolments/"+s1ID, lect1Token, nil)
	if code != 200 {
		t.Fatalf("drop s1 failed: %d", code)
	}
	code, _ = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/enrolments", lect1Token, map[string]string{
		"student_id": s1ID,
	})
	if code != 201 {
		t.Fatalf("re-enrol s1 failed: %d", code)
	}

	csvBody := "matric_no,email\nCSC/2026/002,charles@student.edu\nCSC/2026/003,katherine@student.edu\n"
	code, raw = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/enrolments/import", lect1Token, csvBody)
	if code != 201 {
		t.Fatalf("CSV import failed (%d): %s", code, raw)
	}

	// -------------------------------------------------------------------------
	// 5. Open Session + Bio Incomplete Gate + Bio/Picture/Device Setup
	// -------------------------------------------------------------------------
	// HOD cannot open session for Lecturer1's class
	code, _ = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/sessions", hod1Token, nil)
	if code != 403 {
		t.Fatalf("expected 403 when non-owner opens session, got %d", code)
	}

	code, raw = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/sessions", lect1Token, map[string]interface{}{
		"duration_mins":   15,
		"late_after_mins": 10,
	})
	if code != 201 {
		t.Fatalf("open session failed (%d): %s", code, raw)
	}
	sess1Map := decodeMap(t, raw)
	sess1ID := sess1Map["id"].(string)
	sess1Code := sess1Map["session_code"].(string)

	// Student1 check-in blocked before bio/picture completion
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
	})
	if code != 403 || decodeMap(t, raw)["code"] != "bio_incomplete" {
		t.Fatalf("expected 403 bio_incomplete, got %d: %s", code, raw)
	}

	pngBytes := makeTestPNG(t)
	completeStudentOnboarding := func(token, phone, devID string) string {
		c, r := env.req(http.MethodPut, "/api/v1/me/bio", token, map[string]interface{}{
			"phone":         phone,
			"faculty_id":    facultyID,
			"department_id": dept1ID,
			"level":         100,
		})
		if c != 200 {
			t.Fatalf("update bio failed (%d): %s", c, r)
		}
		c, r = env.uploadMultipartPicture(token, pngBytes)
		if c != 201 {
			t.Fatalf("upload picture failed (%d): %s", c, r)
		}
		picURL := decodeMap(t, r)["picture_url"].(string)
		if !decodeMap(t, r)["bio_completed"].(bool) {
			t.Fatalf("expected bio_completed=true after bio + picture")
		}
		c, r = env.req(http.MethodPost, "/api/v1/me/device", token, map[string]string{
			"device_id":   devID,
			"device_name": "Pixel",
			"platform":    "android",
		})
		if c != 201 {
			t.Fatalf("register device failed (%d): %s", c, r)
		}
		return picURL
	}

	s1PicURL := completeStudentOnboarding(s1Token, "+2348000000001", "dev-ada-1")
	_ = completeStudentOnboarding(s2Token, "+2348000000002", "dev-ada-1") // temporarily same device to test shared-device fraud
	_ = completeStudentOnboarding(s3Token, "+2348000000003", "dev-katherine-1")

	// Signed picture URL serves 200; unsigned/tampered returns 403
	code, _ = env.req(http.MethodGet, s1PicURL, "", nil)
	if code != 200 {
		t.Fatalf("expected signed picture URL 200, got %d (%s)", code, s1PicURL)
	}
	code, _ = env.req(http.MethodGet, s1PicURL+"tamper", "", nil)
	if code != 403 {
		t.Fatalf("expected tampered picture URL 403, got %d", code)
	}

	// -------------------------------------------------------------------------
	// 6. Check-in Validation, Fraud Flags, Idempotency, Live Count, Spot-Check, Close
	// -------------------------------------------------------------------------
	// Wrong code -> FLAG
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     "999999",
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
	})
	if code != 400 || decodeMap(t, raw)["code"] != "invalid_session_code" {
		if sess1Code != "999999" {
			t.Fatalf("expected invalid_session_code, got %d: %s", code, raw)
		}
	}

	// Wrong QR -> FLAG
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": "forged-qr",
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
	})
	if code != 400 || decodeMap(t, raw)["code"] != "invalid_venue_qr" {
		t.Fatalf("expected invalid_venue_qr, got %d: %s", code, raw)
	}

	// Outside GPS radius -> FLAG
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              6.6000,
		"lng":              3.5000,
	})
	if code != 400 || decodeMap(t, raw)["code"] != "outside_venue_radius" {
		t.Fatalf("expected outside_venue_radius, got %d: %s", code, raw)
	}

	// Unregistered device -> FLAG
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "unknown-phone",
		"lat":              venueLat,
		"lng":              venueLng,
	})
	if code != 403 || decodeMap(t, raw)["code"] != "unregistered_device" {
		t.Fatalf("expected unregistered_device, got %d: %s", code, raw)
	}

	// -------------------------------------------------------------------------
	// 5b. Nearby Open Classes Discovery (before check-in)
	// -------------------------------------------------------------------------
	// Missing lat/lng -> 400; non-student -> 403
	code, _ = env.req(http.MethodGet, "/api/v1/me/nearby-classes", s1Token, nil)
	if code != 400 {
		t.Fatalf("expected 400 for missing lat/lng, got %d", code)
	}
	code, _ = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat, venueLng), lect1Token, nil)
	if code != 403 {
		t.Fatalf("expected 403 for non-student calling nearby-classes, got %d", code)
	}

	// Unenrolled student at exact venue sees 0 nearby enrolled classes
	_, unenrolledToken := signupStudent("Unenrolled", "User", "unenrolled@student.edu", "CSC/2026/999")
	code, raw = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat, venueLng), unenrolledToken, nil)
	if code != 200 || int(decodeMap(t, raw)["count"].(float64)) != 0 {
		t.Fatalf("expected 0 nearby classes for unenrolled student, got %d: %s", code, raw)
	}

	var actBefore, attBefore int
	_ = env.database.QueryRow(`SELECT COUNT(*) FROM activity_ledger`).Scan(&actBefore)
	_ = env.database.QueryRow(`SELECT COUNT(*) FROM attendance_ledger`).Scan(&attBefore)

	// Student1 at exact venue -> in_checkin_range=true, already_checked_in=false, no secrets exposed
	code, raw = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat, venueLng), s1Token, nil)
	if code != 200 {
		t.Fatalf("nearby-classes failed (%d): %s", code, raw)
	}
	if bytes.Contains(raw, []byte("session_code")) || bytes.Contains(raw, []byte("qr_secret")) || bytes.Contains(raw, []byte("qr_payload")) {
		t.Fatalf("nearby-classes must never expose session_code or QR secrets: %s", raw)
	}
	nb := decodeMap(t, raw)
	if int(nb["count"].(float64)) != 1 {
		t.Fatalf("expected 1 nearby class, got %s", raw)
	}
	firstNB := nb["data"].([]interface{})[0].(map[string]interface{})
	if !firstNB["in_checkin_range"].(bool) || firstNB["already_checked_in"].(bool) {
		t.Fatalf("unexpected nearby class flags before check-in: %+v", firstNB)
	}

	// Student1 ~111m away -> within 250m discovery radius, but outside 75m check-in radius
	code, raw = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat+0.001, venueLng), s1Token, nil)
	if code != 200 {
		t.Fatalf("nearby-classes mid-range failed (%d): %s", code, raw)
	}
	nbMid := decodeMap(t, raw)
	if int(nbMid["count"].(float64)) != 1 || nbMid["data"].([]interface{})[0].(map[string]interface{})["in_checkin_range"].(bool) {
		t.Fatalf("expected 1 nearby class with in_checkin_range=false at ~111m, got %s", raw)
	}

	// Student1 >2km away -> outside discovery radius
	code, raw = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat+0.02, venueLng), s1Token, nil)
	if code != 200 || int(decodeMap(t, raw)["count"].(float64)) != 0 {
		t.Fatalf("expected 0 nearby classes >2km away, got %d: %s", code, raw)
	}

	// Ephemeral check: no ledger writes from discovery
	var actAfter, attAfter int
	_ = env.database.QueryRow(`SELECT COUNT(*) FROM activity_ledger`).Scan(&actAfter)
	_ = env.database.QueryRow(`SELECT COUNT(*) FROM attendance_ledger`).Scan(&attAfter)
	if actAfter != actBefore || attAfter != attBefore {
		t.Fatalf("nearby-classes must not persist rows (activity %d->%d, attendance %d->%d)", actBefore, actAfter, attBefore, attAfter)
	}

	// Valid check-in with Idempotency-Key
	idemHeaders := map[string]string{"Idempotency-Key": "idem-ada-1"}
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
	}, idemHeaders)
	if code != 201 {
		t.Fatalf("valid check-in failed (%d): %s", code, raw)
	}
	s1EntryID := decodeMap(t, raw)["entry_id"].(string)

	// Nearby classes now reflects already_checked_in=true
	code, raw = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat, venueLng), s1Token, nil)
	if code != 200 {
		t.Fatalf("nearby-classes after check-in failed (%d): %s", code, raw)
	}
	if !decodeMap(t, raw)["data"].([]interface{})[0].(map[string]interface{})["already_checked_in"].(bool) {
		t.Fatalf("expected already_checked_in=true after check-in: %s", raw)
	}

	// Idempotent replay
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
	}, idemHeaders)
	if code != 200 || !decodeMap(t, raw)["idempotent_replay"].(bool) || decodeMap(t, raw)["entry_id"].(string) != s1EntryID {
		t.Fatalf("expected idempotent replay with same entry_id, got %d: %s", code, raw)
	}

	// Student2 tries to reuse Student1's device -> 409 device_already_used + FLAG
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s2Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
	})
	if code != 409 || decodeMap(t, raw)["code"] != "device_already_used" {
		t.Fatalf("expected 409 device_already_used, got %d: %s", code, raw)
	}

	// Student2 switches to own device and checks in validly
	code, _ = env.req(http.MethodPost, "/api/v1/me/device", s2Token, map[string]string{"device_id": "dev-charles-1"})
	if code != 201 {
		t.Fatalf("re-register s2 device failed: %d", code)
	}
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/check-in", s2Token, map[string]interface{}{
		"session_code":     sess1Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-charles-1",
		"lat":              venueLat,
		"lng":              venueLng,
	})
	if code != 201 {
		t.Fatalf("s2 check-in failed (%d): %s", code, raw)
	}
	s2EntryID := decodeMap(t, raw)["entry_id"].(string)

	// Live count
	code, raw = env.req(http.MethodGet, "/api/v1/sessions/"+sess1ID+"/live", lect1Token, nil)
	if code != 200 {
		t.Fatalf("live stats failed (%d): %s", code, raw)
	}
	live := decodeMap(t, raw)
	if int(live["checked_in"].(float64)) != 2 || int(live["flag_count"].(float64)) < 4 {
		t.Fatalf("unexpected live stats: %+v", live)
	}

	// Spot-check & fail Student2 -> writes VOID + FLAG + domain_events
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/spot-check", lect1Token, map[string]int{"count": 5})
	if code != 200 || len(decodeMap(t, raw)["students"].([]interface{})) != 2 {
		t.Fatalf("spot-check failed (%d): %s", code, raw)
	}
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/spot-check/result", lect1Token, map[string]interface{}{
		"results": []map[string]interface{}{
			{"student_id": s1ID, "ledger_entry_id": s1EntryID, "present": true},
			{"student_id": s2ID, "ledger_entry_id": s2EntryID, "present": false, "reason": "Left after check-in"},
		},
	})
	if code != 200 || int(decodeMap(t, raw)["voided_count"].(float64)) != 1 {
		t.Fatalf("spot-check result failed (%d): %s", code, raw)
	}

	// Close session -> Student2 (voided -> no active status) & Student3 (never checked in) become ABSENT
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess1ID+"/close", lect1Token, nil)
	if code != 200 || int(decodeMap(t, raw)["absent_marked"].(float64)) != 2 {
		t.Fatalf("close session failed (%d): %s", code, raw)
	}

	// Closed session no longer appears in nearby-classes
	code, raw = env.req(http.MethodGet, fmt.Sprintf("/api/v1/me/nearby-classes?lat=%f&lng=%f", venueLat, venueLng), s1Token, nil)
	if code != 200 || int(decodeMap(t, raw)["count"].(float64)) != 0 {
		t.Fatalf("expected 0 nearby classes after session closed, got %d: %s", code, raw)
	}

	// Verify full session ledger + hash chain integrity
	code, raw = env.req(http.MethodGet, "/api/v1/sessions/"+sess1ID+"/ledger?verify=true&limit=5", lect1Token, nil)
	if code != 200 {
		t.Fatalf("get ledger failed (%d): %s", code, raw)
	}
	ledg := decodeMap(t, raw)
	if !ledg["chain_valid"].(bool) {
		t.Fatalf("expected chain_valid=true, got: %s", raw)
	}
	if !ledg["has_more"].(bool) {
		t.Fatalf("expected cursor pagination has_more=true with limit=5")
	}

	// Student cannot view session ledger or correct own entry
	code, _ = env.req(http.MethodGet, "/api/v1/sessions/"+sess1ID+"/ledger", s1Token, nil)
	if code != 403 {
		t.Fatalf("expected 403 for student reading session ledger, got %d", code)
	}
	code, _ = env.req(http.MethodPost, "/api/v1/ledger/"+s1EntryID+"/correct", s1Token, map[string]string{
		"status": "PRESENT",
		"reason": "Self edit attempt",
	})
	if code != 403 {
		t.Fatalf("expected 403 for student self-correction, got %d", code)
	}

	// -------------------------------------------------------------------------
	// 7. Corrections (Within Window vs Expired Window -> HOD Override) & Domain Events
	// -------------------------------------------------------------------------
	code, raw = env.req(http.MethodPost, "/api/v1/ledger/"+s2EntryID+"/correct", lect1Token, map[string]string{
		"status": "EXCUSED",
		"reason": "Verified medical note",
	})
	if code != 201 {
		t.Fatalf("lecturer correction within window failed (%d): %s", code, raw)
	}

	// Verify domain_events emitted for s2
	var domCount int
	if err := env.database.QueryRow(`SELECT COUNT(*) FROM domain_events WHERE recipient_user_id = $1`, s2ID).Scan(&domCount); err != nil || domCount < 2 {
		t.Fatalf("expected domain_events for student2, got count=%d err=%v", domCount, err)
	}

	// Simulate session older than 7-day correction window
	if _, err := env.database.Exec(`UPDATE attendance_sessions SET opens_at = now() - INTERVAL '10 days' WHERE id = $1`, sess1ID); err != nil {
		t.Fatalf("backdate opens_at: %v", err)
	}
	code, raw = env.req(http.MethodPost, "/api/v1/ledger/"+s1EntryID+"/correct", lect1Token, map[string]string{
		"status": "LATE",
		"reason": "Too late to edit",
	})
	if code != 403 || decodeMap(t, raw)["code"] != "correction_window_expired" {
		t.Fatalf("expected 403 correction_window_expired for lecturer, got %d: %s", code, raw)
	}

	// HOD corrects after lecturer window expires
	code, raw = env.req(http.MethodPost, "/api/v1/ledger/"+s1EntryID+"/correct", hod1Token, map[string]string{
		"status": "LATE",
		"reason": "HOD post-window adjustment",
	})
	if code != 201 {
		t.Fatalf("HOD correction failed (%d): %s", code, raw)
	}

	// -------------------------------------------------------------------------
	// 8. Manual Mark + Auto-Close Worker + Offline Reconnect Check-in
	// -------------------------------------------------------------------------
	code, raw = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/sessions", lect1Token, map[string]interface{}{
		"duration_mins": 10,
	})
	if code != 201 {
		t.Fatalf("open session 2 failed (%d): %s", code, raw)
	}
	sess2ID := decodeMap(t, raw)["id"].(string)
	sess2Code := decodeMap(t, raw)["session_code"].(string)

	// Manual mark Student3 PRESENT
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess2ID+"/manual-marks", lect1Token, map[string]interface{}{
		"marks": []map[string]string{
			{"student_id": s3ID, "status": "PRESENT", "reason": "Dead phone battery"},
		},
	})
	if code != 201 {
		t.Fatalf("manual mark failed (%d): %s", code, raw)
	}

	// Test offline reconnection check-in: session closed 1m ago (within 5m grace), client_timestamp 2m ago (inside window)
	if _, err := env.database.Exec(`UPDATE attendance_sessions SET opens_at = now() - INTERVAL '11 minutes', closes_at = now() - INTERVAL '1 minute' WHERE id = $1`, sess2ID); err != nil {
		t.Fatalf("backdate session 2 for reconnect test: %v", err)
	}
	clientTS := time.Now().UTC().Add(-2 * time.Minute)
	code, raw = env.req(http.MethodPost, "/api/v1/sessions/"+sess2ID+"/check-in", s1Token, map[string]interface{}{
		"session_code":     sess2Code,
		"venue_qr_payload": venueQR,
		"device_id":        "dev-ada-1",
		"lat":              venueLat,
		"lng":              venueLng,
		"client_timestamp": clientTS.Format(time.RFC3339),
	})
	if code != 201 {
		t.Fatalf("offline reconnect check-in failed (%d): %s", code, raw)
	}

	// Simulate expired session 2 beyond grace and invoke auto-close
	if _, err := env.database.Exec(`UPDATE attendance_sessions SET closes_at = now() - INTERVAL '10 minutes' WHERE id = $1`, sess2ID); err != nil {
		t.Fatalf("expire session 2: %v", err)
	}
	closedCnt, err := env.services.Attendance.CloseExpiredSessions(context.Background())
	if err != nil || closedCnt != 1 {
		t.Fatalf("expected auto-close 1 session, got cnt=%d err=%v", closedCnt, err)
	}

	// -------------------------------------------------------------------------
	// 9. Reports, Exports (CSV + PDF), /me/attendance, Audit, Metrics
	// -------------------------------------------------------------------------
	code, raw = env.req(http.MethodGet, "/api/v1/reports/classes/"+class1ID, lect1Token, nil)
	if code != 200 || int(decodeMap(t, raw)["closed_sessions"].(float64)) != 2 {
		t.Fatalf("class report failed (%d): %s", code, raw)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/reports/classes/"+class1ID+"/eligibility", lect1Token, nil)
	if code != 200 {
		t.Fatalf("eligibility report failed (%d): %s", code, raw)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/reports/classes/"+class1ID+"/export?format=csv", lect1Token, nil)
	if code != 200 || !bytes.Contains(raw, []byte("CSC/2026/001")) {
		t.Fatalf("CSV export failed (%d): %s", code, raw)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/reports/classes/"+class1ID+"/export?format=pdf", lect1Token, nil)
	if code != 200 || !bytes.HasPrefix(raw, []byte("%PDF-1.4")) {
		t.Fatalf("PDF export failed (%d)", code)
	}

	// Department report + scope isolation
	code, _ = env.req(http.MethodGet, "/api/v1/reports/departments/"+dept2ID, hod1Token, nil)
	if code != 403 {
		t.Fatalf("expected 403 when HOD1 reads dept2 report, got %d", code)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/reports/departments/"+dept1ID, hod1Token, nil)
	if code != 200 {
		t.Fatalf("dept1 report failed (%d): %s", code, raw)
	}

	// School report
	code, raw = env.req(http.MethodGet, "/api/v1/reports/school", saToken, nil)
	if code != 200 || int(decodeMap(t, raw)["total_departments"].(float64)) != 2 {
		t.Fatalf("school report failed (%d): %s", code, raw)
	}

	// Student /me/attendance
	code, raw = env.req(http.MethodGet, "/api/v1/me/attendance", s1Token, nil)
	if code != 200 || len(decodeMap(t, raw)["summaries"].([]interface{})) != 1 {
		t.Fatalf("/me/attendance failed (%d): %s", code, raw)
	}

	// Audit activity
	code, raw = env.req(http.MethodGet, "/api/v1/audit/activity?limit=5", saToken, nil)
	if code != 200 || len(decodeMap(t, raw)["data"].([]interface{})) == 0 {
		t.Fatalf("audit activity failed (%d): %s", code, raw)
	}

	// -------------------------------------------------------------------------
	// 10. Database Immutability Trigger Proofs (PRD Section 12.5)
	// -------------------------------------------------------------------------
	immutabilityChecks := []struct {
		table string
		sql   string
	}{
		{"attendance_ledger UPDATE", fmt.Sprintf(`UPDATE attendance_ledger SET status = 'ABSENT' WHERE id = '%s'`, s1EntryID)},
		{"attendance_ledger DELETE", fmt.Sprintf(`DELETE FROM attendance_ledger WHERE id = '%s'`, s1EntryID)},
		{"enrolment_ledger UPDATE", fmt.Sprintf(`UPDATE enrolment_ledger SET action = 'DROP' WHERE class_id = '%s'`, class1ID)},
		{"enrolment_ledger DELETE", fmt.Sprintf(`DELETE FROM enrolment_ledger WHERE class_id = '%s'`, class1ID)},
		{"activity_ledger UPDATE", `UPDATE activity_ledger SET reason = 'tampered' WHERE seq = 1`},
		{"activity_ledger DELETE", `DELETE FROM activity_ledger WHERE seq = 1`},
		{"role_ledger UPDATE", fmt.Sprintf(`UPDATE role_ledger SET action = 'DEACTIVATE' WHERE user_id = '%s'`, s1ID)},
		{"role_ledger DELETE", fmt.Sprintf(`DELETE FROM role_ledger WHERE user_id = '%s'`, s1ID)},
		{"domain_events UPDATE", `UPDATE domain_events SET event_type = 'TAMPERED' WHERE seq = 1`},
		{"domain_events DELETE", `DELETE FROM domain_events WHERE seq = 1`},
	}
	for _, chk := range immutabilityChecks {
		if _, err := env.database.Exec(chk.sql); err == nil {
			t.Fatalf("expected immutability trigger error for %s, got nil", chk.table)
		}
	}

	// -------------------------------------------------------------------------
	// 11. Concurrent Check-in Latency Check (PRD Section 11: p95 < 500ms)
	// -------------------------------------------------------------------------
	code, raw = env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/sessions", lect1Token, map[string]interface{}{
		"duration_mins": 10,
	})
	if code != 201 {
		t.Fatalf("open session 3 failed (%d): %s", code, raw)
	}
	sess3ID := decodeMap(t, raw)["id"].(string)
	sess3Code := decodeMap(t, raw)["session_code"].(string)

	const concCount = 10
	type concUser struct {
		token    string
		deviceID string
	}
	concUsers := make([]concUser, concCount)
	for i := 0; i < concCount; i++ {
		uid, tok := signupStudent(
			fmt.Sprintf("Load%d", i),
			"Tester",
			fmt.Sprintf("load%d@student.edu", i),
			fmt.Sprintf("CSC/LOAD/%03d", i),
		)
		devID := fmt.Sprintf("dev-load-%d", i)
		completeStudentOnboarding(tok, fmt.Sprintf("+2348011111%03d", i), devID)
		c, r := env.req(http.MethodPost, "/api/v1/classes/"+class1ID+"/enrolments", lect1Token, map[string]string{
			"student_id": uid,
		})
		if c != 201 {
			t.Fatalf("enrol load student %d failed (%d): %s", i, c, r)
		}
		concUsers[i] = concUser{token: tok, deviceID: devID}
	}

	var wg sync.WaitGroup
	latencies := make([]time.Duration, concCount)
	statuses := make([]int, concCount)
	for i := 0; i < concCount; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			start := time.Now()
			c, _ := env.req(http.MethodPost, "/api/v1/sessions/"+sess3ID+"/check-in", concUsers[idx].token, map[string]interface{}{
				"session_code":     sess3Code,
				"venue_qr_payload": venueQR,
				"device_id":        concUsers[idx].deviceID,
				"lat":              venueLat,
				"lng":              venueLng,
				"idempotency_key":  uuid.NewString(),
			})
			latencies[idx] = time.Since(start)
			statuses[idx] = c
		}(i)
	}
	wg.Wait()

	for i, st := range statuses {
		if st != 201 {
			t.Fatalf("concurrent check-in %d returned status %d", i, st)
		}
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p95Idx := ((concCount - 1) * 95) / 100
	p95 := latencies[p95Idx]
	if p95 >= 500*time.Millisecond {
		t.Fatalf("check-in p95 latency %v exceeded 500ms", p95)
	}
	t.Logf("Concurrent %d check-ins p95 latency: %v (saID=%s)", concCount, p95, saID)

	// Check /metrics endpoint
	code, raw = env.req(http.MethodGet, "/metrics", "", nil)
	if code != 200 || decodeMap(t, raw)["checkins_total"].(float64) < float64(concCount) {
		t.Fatalf("unexpected /metrics response (%d): %s", code, raw)
	}

	// -------------------------------------------------------------------------
	// 12. Contradiction Fixes Verification (#3, #5, #7, #13, #14, #15)
	// -------------------------------------------------------------------------
	// #15: Venue qr_secret redacted for STUDENT & LECTURER, visible to HOD & SUPER_ADMIN
	code, raw = env.req(http.MethodGet, "/api/v1/venues/"+venueID, s1Token, nil)
	if code != 200 || decodeMap(t, raw)["qr_secret"] != nil {
		t.Fatalf("expected student venue read to omit qr_secret, got %d: %s", code, raw)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/venues/"+venueID, lect1Token, nil)
	if code != 200 || decodeMap(t, raw)["qr_secret"] != nil {
		t.Fatalf("expected lecturer venue read to omit qr_secret, got %d: %s", code, raw)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/venues/"+venueID, hod1Token, nil)
	if code != 200 || decodeMap(t, raw)["qr_secret"] == nil {
		t.Fatalf("expected HOD venue read to include qr_secret, got %d: %s", code, raw)
	}

	// #5 & #14: Student identity immutable on PUT /me & bio locked after completion; Admin/HOD can update academic profile
	code, _ = env.req(http.MethodPut, "/api/v1/me", s1Token, map[string]string{"first_name": "Hacked"})
	if code != 403 {
		t.Fatalf("expected 403 when student tries to change first_name, got %d", code)
	}
	code, _ = env.req(http.MethodPut, "/api/v1/me/bio", s1Token, map[string]interface{}{
		"phone":         "+2348000000001",
		"faculty_id":    facultyID,
		"department_id": dept2ID,
		"level":         200,
	})
	if code != 403 {
		t.Fatalf("expected 403 when student tries to change locked department/level, got %d", code)
	}
	code, raw = env.req(http.MethodPut, "/api/v1/users/"+s1ID+"/academic-profile", saToken, map[string]interface{}{
		"faculty_id":      facultyID,
		"department_id":   dept1ID,
		"level":           100,
		"enrollment_year": 2026,
	})
	if code != 200 {
		t.Fatalf("expected 200 for admin updating student academic profile, got %d: %s", code, raw)
	}

	// #3, #7, #13: Public /academic-sessions/active & 100-level academic progression formula
	code, raw = env.req(http.MethodPost, "/api/v1/academic-sessions", saToken, map[string]interface{}{
		"year":       2026,
		"semester":   1,
		"start_date": "2026-09-01T00:00:00Z",
		"end_date":   "2026-12-31T23:59:59Z",
	})
	if code != 201 {
		t.Fatalf("create academic session 2026 failed (%d): %s", code, raw)
	}
	acad2026ID := decodeMap(t, raw)["id"].(string)
	code, _ = env.req(http.MethodPut, "/api/v1/academic-sessions/"+acad2026ID+"/activate", saToken, nil)
	if code != 200 {
		t.Fatalf("activate academic session 2026 failed: %d", code)
	}

	// Public /academic-sessions/active works without Authorization header
	code, raw = env.req(http.MethodGet, "/api/v1/academic-sessions/active", "", nil)
	if code != 200 || int(decodeMap(t, raw)["year"].(float64)) != 2026 {
		t.Fatalf("expected public /academic-sessions/active year=2026, got %d: %s", code, raw)
	}

	// Student enrolled in 2026 should be level 100
	code, raw = env.req(http.MethodGet, "/api/v1/me", s1Token, nil)
	if code != 200 {
		t.Fatalf("GET /me failed: %d", code)
	}
	if int(decodeMap(t, raw)["profile"].(map[string]interface{})["level"].(float64)) != 100 {
		t.Fatalf("expected student level=100 in 2026 session, got: %s", raw)
	}

	// Activate 2027 academic session -> student level advances to 200
	code, raw = env.req(http.MethodPost, "/api/v1/academic-sessions", saToken, map[string]interface{}{
		"year":       2027,
		"semester":   1,
		"start_date": "2027-09-01T00:00:00Z",
		"end_date":   "2027-12-31T23:59:59Z",
	})
	if code != 201 {
		t.Fatalf("create academic session 2027 failed (%d): %s", code, raw)
	}
	acad2027ID := decodeMap(t, raw)["id"].(string)
	code, _ = env.req(http.MethodPut, "/api/v1/academic-sessions/"+acad2027ID+"/activate", saToken, nil)
	if code != 200 {
		t.Fatalf("activate academic session 2027 failed: %d", code)
	}
	code, raw = env.req(http.MethodGet, "/api/v1/me", s1Token, nil)
	if code != 200 || int(decodeMap(t, raw)["profile"].(map[string]interface{})["level"].(float64)) != 200 {
		t.Fatalf("expected student level=200 in 2027 session, got %d: %s", code, raw)
	}
}

func TestPostmanCollectionConsistency(t *testing.T) {
	raw, err := os.ReadFile("../../docs/Attendee_API.postman_collection.json")
	if err != nil {
		t.Fatalf("read postman collection: %v", err)
	}

	// Ensure known contradictory artifacts from earlier docs do not reappear.
	forbidden := []string{
		"Response includes reset token",
		"Soft-deletes venue",
		"credit_hours",
		"/sessions/:class_id/attendance",
		"/sessions/:id/attendance",
		"PUBLIC endpoint",
	}
	for _, phrase := range forbidden {
		if bytes.Contains(raw, []byte(phrase)) {
			t.Fatalf("postman collection still contains forbidden contradictory phrase %q", phrase)
		}
	}

	var col struct {
		Item []json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(raw, &col); err != nil {
		t.Fatalf("parse postman collection JSON: %v", err)
	}

	// Build a dummy Fiber app to inspect all registered routes.
	_ = logger.Init(false)
	app := fiber.New(fiber.Config{ErrorHandler: errors.Handler})
	dummyDB := &db.DB{}
	tm := auth.NewTokenManager("dummy", time.Minute, time.Hour)
	rbacMgr := rbac.New(dummyDB)
	SetupRoutes(app, dummyDB, tm, rbacMgr, email.New("", "noreply@attendee.local"), &config.Config{
		SigningSecret:    "dummy",
		RateLimitEnabled: false,
	})

	registered := make(map[string][]string)
	for _, r := range app.GetRoutes(true) {
		registered[r.Method] = append(registered[r.Method], r.Path)
	}

	type pmItem struct {
		Name    string            `json:"name"`
		Item    []json.RawMessage `json:"item"`
		Request *struct {
			Method string `json:"method"`
			URL    struct {
				Path []string `json:"path"`
			} `json:"url"`
		} `json:"request"`
	}

	matchRoute := func(method, reqPath string) bool {
		reqSegs := strings.Split(strings.Trim(reqPath, "/"), "/")
		for _, candidate := range registered[method] {
			candSegs := strings.Split(strings.Trim(candidate, "/"), "/")
			if len(candSegs) != len(reqSegs) {
				continue
			}
			matched := true
			for i := range candSegs {
				if strings.HasPrefix(candSegs[i], ":") {
					continue
				}
				if candSegs[i] != reqSegs[i] {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
		return false
	}

	checked := 0
	documented := make([]struct{ method, path string }, 0)
	var walk func(items []json.RawMessage)
	walk = func(items []json.RawMessage) {
		for _, rawItem := range items {
			var it pmItem
			if err := json.Unmarshal(rawItem, &it); err != nil {
				t.Fatalf("unmarshal postman item: %v", err)
			}
			if len(it.Item) > 0 {
				walk(it.Item)
			}
			if it.Request != nil {
				p := "/" + strings.Join(it.Request.URL.Path, "/")
				if !matchRoute(it.Request.Method, p) {
					t.Errorf("postman endpoint %s %s (%q) does not match any registered Fiber route", it.Request.Method, p, it.Name)
				}
				documented = append(documented, struct{ method, path string }{it.Request.Method, p})
				checked++
			}
		}
	}
	walk(col.Item)

	// Catch newly registered endpoints missing from the collection. Fiber adds
	// HEAD aliases for GET routes; middleware and catch-all routes are not API
	// endpoints and are excluded from this reverse check.
	for method, paths := range registered {
		if method == http.MethodHead || method == "USE" || method == "OPTIONS" {
			continue
		}
		for _, routePath := range paths {
			if routePath == "*" || strings.HasPrefix(routePath, "/*") {
				continue
			}
			found := false
			for _, doc := range documented {
				if doc.method != method {
					continue
				}
				routeSegs := strings.Split(strings.Trim(routePath, "/"), "/")
				docSegs := strings.Split(strings.Trim(doc.path, "/"), "/")
				if len(routeSegs) != len(docSegs) {
					continue
				}
				matches := true
				for i := range routeSegs {
					if !strings.HasPrefix(routeSegs[i], ":") && routeSegs[i] != docSegs[i] {
						matches = false
						break
					}
				}
				if matches {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("registered Fiber route %s %s is missing from Postman collection", method, routePath)
			}
		}
	}

	if checked < 40 {
		t.Fatalf("expected at least 40 documented endpoints in Postman collection, got %d", checked)
	}
	t.Logf("Verified %d Postman endpoints against registered Fiber routes", checked)
}
