package email

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

type InviteData struct {
	Email          string
	Role           string
	DepartmentName string
	InviteURL      string
	ExpiryHours    int
	Year           int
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

func (es *EmailSender) isDisabled() bool {
	return es.apiKey == "" || es.apiKey == "your-resend-api-key"
}

// SendWelcomeEmail sends a welcome email after signup
func (es *EmailSender) SendWelcomeEmail(to string, data WelcomeData) error {
	if es.isDisabled() {
		logger.Info("Email disabled/unconfigured; skipping welcome email", "to", to)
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
	if es.isDisabled() {
		logger.Info("Email disabled/unconfigured; skipping password reset email", "to", to, "reset_url", data.ResetURL)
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

// SendInviteEmail sends an account invitation email for HODs or Lecturers.
func (es *EmailSender) SendInviteEmail(to string, data InviteData) error {
	if es.isDisabled() {
		logger.Info("Email disabled/unconfigured; skipping invite email", "to", to, "role", data.Role, "invite_url", data.InviteURL)
		return nil
	}

	templatePath := "templates/emails/invite.html"
	tmpl, err := template.ParseFiles(templatePath)
	if err != nil {
		logger.Error("Failed to parse invite email template", "error", err.Error(), "path", templatePath)
		return fmt.Errorf("failed to parse email template: %w", err)
	}

	data.Year = time.Now().Year()

	var body bytes.Buffer
	if err := tmpl.Execute(&body, data); err != nil {
		logger.Error("Failed to execute invite email template", "error", err.Error())
		return fmt.Errorf("failed to execute email template: %w", err)
	}

	subject := fmt.Sprintf("You're invited to Attendee as %s", data.Role)
	if err := es.sendHTML(to, subject, body.String()); err != nil {
		logger.Error("Failed to send invite email", "to", to, "error", err.Error())
		return err
	}

	logger.Info("Invite email sent", "to", to, "role", data.Role)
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
