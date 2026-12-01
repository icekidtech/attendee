package email

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"text/template"
	"time"

	"github.com/icekidtech/attendee/internal/logger"
)

type EmailSender struct {
	apiKey string
	from   string
}

type WelcomeData struct {
	FirstName    string
	LastName     string
	Email        string
	Role         string
	MatricNo     string
	DashboardURL string
	Year         int
}

type PasswordResetData struct {
	FirstName   string
	LastName    string
	Email       string
	ResetURL    string
	ExpiryHours int
	Year        int
}

// Resend API request structure
type ResendEmailRequest struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Html    string `json:"html"`
}

// Resend API response structure
type ResendEmailResponse struct {
	Id    string `json:"id"`
	From  string `json:"from"`
	To    string `json:"to"`
	Error string `json:"message"`
}

func New(apiKey, from string) *EmailSender {
	return &EmailSender{
		apiKey: apiKey,
		from:   from,
	}
}

// SendWelcomeEmail sends a welcome email after signup
func (es *EmailSender) SendWelcomeEmail(to string, data WelcomeData) error {
	if !isEmailEnabled() {
		logger.Debug("Email sending disabled in environment", "to", to)
		return nil
	}

	templatePath := "templates/emails/welcome.html"
	tmpl, err := template.ParseFiles(templatePath)
	if err != nil {
		logger.Error("Failed to parse welcome email template", "error", err.Error(), "path", templatePath)
		return fmt.Errorf("failed to parse email template: %w", err)
	}

	data.Year = time.Now().Year()

	var body bytes.Buffer
	if err := tmpl.Execute(&body, data); err != nil {
		logger.Error("Failed to execute welcome email template", "error", err.Error())
		return fmt.Errorf("failed to execute email template: %w", err)
	}

	subject := fmt.Sprintf("Welcome to Attendee, %s!", data.FirstName)
	if err := es.sendHTML(to, subject, body.String()); err != nil {
		logger.Error("Failed to send welcome email", "to", to, "error", err.Error())
		return err
	}

	logger.Info("Welcome email sent", "to", to, "user", fmt.Sprintf("%s %s", data.FirstName, data.LastName))
	return nil
}

// SendPasswordResetEmail sends password reset email
func (es *EmailSender) SendPasswordResetEmail(to string, data PasswordResetData) error {
	if !isEmailEnabled() {
		logger.Debug("Email sending disabled in environment", "to", to)
		return nil
	}

	templatePath := "templates/emails/password_reset.html"
	tmpl, err := template.ParseFiles(templatePath)
	if err != nil {
		logger.Error("Failed to parse password reset email template", "error", err.Error(), "path", templatePath)
		return fmt.Errorf("failed to parse email template: %w", err)
	}

	data.Year = time.Now().Year()

	var body bytes.Buffer
	if err := tmpl.Execute(&body, data); err != nil {
		logger.Error("Failed to execute password reset email template", "error", err.Error())
		return fmt.Errorf("failed to execute email template: %w", err)
	}

	subject := "Reset Your Attendee Password"
	if err := es.sendHTML(to, subject, body.String()); err != nil {
		logger.Error("Failed to send password reset email", "to", to, "error", err.Error())
		return err
	}

	logger.Info("Password reset email sent", "to", to, "user", fmt.Sprintf("%s %s", data.FirstName, data.LastName))
	return nil
}

// sendHTML sends HTML email via Resend API
func (es *EmailSender) sendHTML(to, subject, htmlBody string) error {
	payload := ResendEmailRequest{
		From:    es.from,
		To:      to,
		Subject: subject,
		Html:    htmlBody,
	}

	jsonPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequest("POST", "https://api.resend.com/emails", bytes.NewBuffer(jsonPayload))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", es.apiKey))

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send email request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	// Check response status
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		var resendResp ResendEmailResponse
		if err := json.Unmarshal(body, &resendResp); err == nil && resendResp.Error != "" {
			return fmt.Errorf("resend api error: %s", resendResp.Error)
		}
		return fmt.Errorf("resend api returned status %d", resp.StatusCode)
	}

	var resendResp ResendEmailResponse
	if err := json.Unmarshal(body, &resendResp); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if resendResp.Id == "" {
		return fmt.Errorf("no email id in response")
	}

	logger.Debug("Email sent via Resend", "email_id", resendResp.Id, "to", to)
	return nil
}

// isEmailEnabled checks if email sending is enabled via environment variable
func isEmailEnabled() bool {
	enabled := os.Getenv("MAIL_ENABLED")
	return enabled != "false" && enabled != "0"
}
