package controllers

import (
	"log/slog"
	"net/http"

	"simplehost-server/config"
	"simplehost-server/models"
)

func AdminCreateUserPageHandler(w http.ResponseWriter, r *http.Request) {
	render(w, r, "admin_create_user.html", nil)
}

func AdminCreateUserHandler(w http.ResponseWriter, r *http.Request) {
	email := r.FormValue("email")

	if email == "" {
		render(w, r, "admin_create_user.html", map[string]any{"Error": "Email is required."})
		return
	}

	// Check if a user already exists with this email
	if _, err := models.GetUserByEmail(email); err == nil {
		render(w, r, "admin_create_user.html", map[string]any{"Error": "A user with that email already exists."})
		return
	}

	cfg := config.Get()
	adminUserID := GetUserIDFromRequest(r)

	// Check for existing pending invitation — if found, replace it
	if existing, err := models.GetPendingInvitationByEmail(email); err == nil {
		models.InvalidateInvitation(existing.Token)
	}

	token, err := models.CreateInvitation(email, adminUserID, cfg.InvitationTokenLifetime)
	if err != nil {
		slog.Error("failed to create invitation", "error", err)
		render(w, r, "admin_create_user.html", map[string]any{"Error": "Failed to create invitation."})
		return
	}

	if err := SendInvitationEmail(email, token, cfg.InvitationTokenLifetime); err != nil {
		slog.Error("failed to send invitation email", "error", err)
	}

	render(w, r, "admin_create_user.html", map[string]any{"Message": "Invitation sent to " + email + "."})
}
