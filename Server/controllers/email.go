package controllers

import (
	"fmt"
	"log/slog"
	"time"

	"simplehost-server/config"

	"github.com/resend/resend-go/v2"
)

func SendPasswordResetEmail(toEmail, token string) error {
	cfg := config.Get()
	client := resend.NewClient(cfg.ResendAPIKey)

	resetLink := fmt.Sprintf("%s/reset-password?token=%s", cfg.AppDomain, token)

	params := &resend.SendEmailRequest{
		From:    cfg.FromEmail,
		To:      []string{toEmail},
		Subject: "Password Reset - SimpleHost",
		Html: fmt.Sprintf(`<h2>Password Reset</h2>
<p>You requested a password reset for your SimpleHost account.</p>
<p><a href="%s">Click here to reset your password</a></p>
<p>This link expires in 15 minutes.</p>
<p>If you did not request this, you can safely ignore this email.</p>`, resetLink),
	}

	_, err := client.Emails.Send(params)
	if err != nil {
		slog.Error("failed to send password reset email", "error", err, "to", toEmail)
		return err
	}

	slog.Info("password reset email sent", "to", toEmail)
	return nil
}

func SendInvitationEmail(toEmail, token string, lifetime time.Duration) error {
	cfg := config.Get()
	client := resend.NewClient(cfg.ResendAPIKey)

	inviteLink := fmt.Sprintf("%s/register?token=%s", cfg.AppDomain, token)
	expiryText := fmt.Sprintf("%.0f hours", lifetime.Hours())

	params := &resend.SendEmailRequest{
		From:    cfg.FromEmail,
		To:      []string{toEmail},
		Subject: "You're Invited - SimpleHost",
		Html: fmt.Sprintf(`<h2>Welcome to SimpleHost</h2>
<p>You've been invited to create an account.</p>
<p><a href="%s">Click here to set up your account</a></p>
<p>This link expires in %s.</p>`, inviteLink, expiryText),
	}

	_, err := client.Emails.Send(params)
	if err != nil {
		slog.Error("failed to send invitation email", "error", err, "to", toEmail)
		return err
	}

	slog.Info("invitation email sent", "to", toEmail)
	return nil
}
