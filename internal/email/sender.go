package email

import (
	"bytes"
	"fmt"
	"net/smtp"
	"os"
	"text/template"
	"time"

	"github.com/icekidtech/attendee/internal/logger"
)

type EmailSender struct {
	host     string
	port     string
	email    string
	password string
	from     string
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
	FirstName    string
	LastName     string
	Email        string
	ResetURL     string
	ExpiryHours  int
	Year         int
}

func New(host, port, email, password, from string) *EmailSender {
	return &EmailSender{
		host:     host,
		port:     port,
		email:    email,
		password: password,
		from:     from,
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

// sendHTML sends HTML email
func (es *EmailSender) sendHTML(to, subject, htmlBody string) error {
	auth := smtp.PlainAuth("", es.email, es.password, es.host)

	msg := fmt.Sprintf("To: %s\r\n"+
		"Subject: %s\r\n"+
		"MIME-Version: 1.0\r\n"+
		"Content-Type: text/html; charset=\"UTF-8\"\r\n"+
		"From: %s\r\n"+
		"\r\n"+
		"%s", to, subject, es.from, htmlBody)

	addr := fmt.Sprintf("%s:%s", es.host, es.port)
	if err := smtp.SendMail(addr, auth, es.email, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("failed to send email: %w", err)
	}

	return nil
}

// isEmailEnabled checks if email sending is enabled via environment variable
func isEmailEnabled() bool {
	enabled := os.Getenv("MAIL_ENABLED")
	return enabled != "false" && enabled != "0"
}
