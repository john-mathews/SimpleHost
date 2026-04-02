package models

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var ErrTokenInvalid = errors.New("reset token is invalid or expired")
var ErrInvitationInvalid = errors.New("invitation token is invalid or expired")

type PendingInvitation struct {
	ID        string
	Email     string
	Token     string
	ExpiresAt time.Time
	InvitedBy string
	CreatedAt time.Time
}

type User struct {
	ID       string
	Username string
	Email    string
	Password string
	IsAdmin  bool
}

func CreateUser(username, email, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	id := uuid.NewString()
	_, err = db.Exec("INSERT INTO users (id, username, email, password) VALUES (?, ?, ?, ?)", id, username, email, string(hash))
	if err != nil {
		return err
	}
	return nil
}

func VerifyUser(username, password string) bool {
	var hash string
	err := db.QueryRow("SELECT password FROM users WHERE username = ?", username).Scan(&hash)
	if err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func GetUserByUsername(username string) (*User, error) {
	var user User
	err := db.QueryRow("SELECT id, username, email, password, is_admin FROM users WHERE username = ?", username).Scan(&user.ID, &user.Username, &user.Email, &user.Password, &user.IsAdmin)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func GetUserByEmail(email string) (*User, error) {
	var user User
	err := db.QueryRow("SELECT id, username, email, password, is_admin FROM users WHERE email = ?", email).Scan(&user.ID, &user.Username, &user.Email, &user.Password, &user.IsAdmin)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func CreatePasswordResetToken(userID string) (string, error) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tokenBytes)
	id := uuid.NewString()
	expiresAt := time.Now().Add(15 * time.Minute)

	_, err := db.Exec(
		"INSERT INTO password_reset_tokens (id, user_id, token, expires_at) VALUES (?, ?, ?, ?)",
		id, userID, token, expiresAt,
	)
	if err != nil {
		return "", err
	}
	return token, nil
}

func ValidateResetToken(token string) (string, error) {
	var userID string
	var expiresAt time.Time
	var used bool
	err := db.QueryRow(
		"SELECT user_id, expires_at, used FROM password_reset_tokens WHERE token = ?",
		token,
	).Scan(&userID, &expiresAt, &used)
	if err != nil {
		return "", err
	}
	if used || time.Now().After(expiresAt) {
		return "", ErrTokenInvalid
	}
	return userID, nil
}

func InvalidateResetToken(token string) error {
	_, err := db.Exec("UPDATE password_reset_tokens SET used = TRUE WHERE token = ?", token)
	return err
}

func ResetPassword(userID, newPassword string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.Exec("UPDATE users SET password = ? WHERE id = ?", string(hash), userID)
	return err
}

func CreateInvitation(email, invitedBy string, lifetime time.Duration) (string, error) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tokenBytes)
	id := uuid.NewString()
	expiresAt := time.Now().Add(lifetime)

	_, err := db.Exec(
		"INSERT INTO pending_invitations (id, email, token, expires_at, invited_by) VALUES (?, ?, ?, ?, ?)",
		id, email, token, expiresAt, invitedBy,
	)
	if err != nil {
		return "", err
	}
	return token, nil
}

func GetPendingInvitationByEmail(email string) (*PendingInvitation, error) {
	var inv PendingInvitation
	err := db.QueryRow(
		"SELECT id, email, token, expires_at, invited_by, created_at FROM pending_invitations WHERE email = ? AND expires_at > ?",
		email, time.Now(),
	).Scan(&inv.ID, &inv.Email, &inv.Token, &inv.ExpiresAt, &inv.InvitedBy, &inv.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func ValidateInvitation(token string) (*PendingInvitation, error) {
	var inv PendingInvitation
	err := db.QueryRow(
		"SELECT id, email, token, expires_at, invited_by, created_at FROM pending_invitations WHERE token = ?",
		token,
	).Scan(&inv.ID, &inv.Email, &inv.Token, &inv.ExpiresAt, &inv.InvitedBy, &inv.CreatedAt)
	if err != nil {
		return nil, err
	}
	if time.Now().After(inv.ExpiresAt) {
		return nil, ErrInvitationInvalid
	}
	return &inv, nil
}

func InvalidateInvitation(token string) error {
	_, err := db.Exec("DELETE FROM pending_invitations WHERE token = ?", token)
	return err
}
