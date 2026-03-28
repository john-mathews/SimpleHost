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

type User struct {
	ID       string
	Username string
	Email    string
	Password string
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
	err := db.QueryRow("SELECT id, username, email, password FROM users WHERE username = ?", username).Scan(&user.ID, &user.Username, &user.Email, &user.Password)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func GetUserByEmail(email string) (*User, error) {
	var user User
	err := db.QueryRow("SELECT id, username, email, password FROM users WHERE email = ?", email).Scan(&user.ID, &user.Username, &user.Email, &user.Password)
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
