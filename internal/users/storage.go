package users

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/icekidtech/attendee/internal/errors"
)

const maxPictureSizeBytes = 5 * 1024 * 1024 // 5MB

type PictureStorage struct {
	baseDir       string
	signingSecret string
}

func NewPictureStorage(uploadDir, signingSecret string) *PictureStorage {
	if uploadDir == "" {
		uploadDir = "./storage"
	}
	return &PictureStorage{
		baseDir:       filepath.Join(uploadDir, "pictures"),
		signingSecret: signingSecret,
	}
}

func (ps *PictureStorage) Save(userID uuid.UUID, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.BadRequest("picture file is empty", nil)
	}
	if len(data) > maxPictureSizeBytes {
		return "", errors.BadRequest("picture exceeds 5MB limit", nil)
	}

	contentType := http.DetectContentType(data)
	var ext string
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		return "", errors.BadRequest("unsupported image format; allowed: jpeg, png, webp", map[string]string{
			"detected_content_type": contentType,
		})
	}

	if err := os.MkdirAll(ps.baseDir, 0o750); err != nil {
		return "", errors.InternalError("failed to prepare picture storage")
	}

	filename := fmt.Sprintf("%s-%s%s", userID.String(), uuid.NewString(), ext)
	fullPath := filepath.Join(ps.baseDir, filename)
	if err := os.WriteFile(fullPath, data, 0o640); err != nil {
		return "", errors.InternalError("failed to store picture")
	}

	return filename, nil
}

func (ps *PictureStorage) DiskPath(filename string) (string, error) {
	clean := filepath.Base(filename)
	if clean == "." || clean == ".." || strings.ContainsAny(filename, `/\`) {
		return "", errors.BadRequest("invalid filename", nil)
	}
	return filepath.Join(ps.baseDir, clean), nil
}

func (ps *PictureStorage) SignURL(filename string, ttl time.Duration) string {
	if filename == "" {
		return ""
	}
	// If already a full external URL, return as-is.
	if strings.HasPrefix(filename, "http://") || strings.HasPrefix(filename, "https://") {
		return filename
	}
	clean := filepath.Base(filename)
	expires := time.Now().UTC().Add(ttl).Unix()
	sig := ps.computeSignature(clean, expires)
	return fmt.Sprintf("/api/v1/media/pictures/%s?expires=%d&sig=%s", clean, expires, sig)
}

func (ps *PictureStorage) VerifySignature(filename string, expiresStr, sig string) bool {
	if filename == "" || expiresStr == "" || sig == "" {
		return false
	}
	expires, err := strconv.ParseInt(expiresStr, 10, 64)
	if err != nil || time.Now().UTC().Unix() > expires {
		return false
	}
	expected := ps.computeSignature(filepath.Base(filename), expires)
	return hmac.Equal([]byte(expected), []byte(sig))
}

func (ps *PictureStorage) computeSignature(filename string, expires int64) string {
	mac := hmac.New(sha256.New, []byte(ps.signingSecret))
	mac.Write([]byte(fmt.Sprintf("%s:%d", filename, expires)))
	return hex.EncodeToString(mac.Sum(nil))
}
