package controllers

import (
	"fmt"
	"log/slog"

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
