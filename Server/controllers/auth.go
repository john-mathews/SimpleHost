package controllers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"simplehost-server/config"
	"simplehost-server/models"

	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const claimsKey contextKey = "claims"

func jwtKeyBytes() []byte {
	return []byte(config.Get().JWTSecret)
}

func GenerateJWT(userId, username string, isAdmin bool) (string, error) {
	claims := jwt.MapClaims{
		"userId":   userId,
		"username": username,
		"isAdmin":  isAdmin,
		"exp":      time.Now().Add(24 * time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtKeyBytes())
}

func ValidateJWT(tokenString string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		return jwtKeyBytes(), nil
	})
	if err != nil || !token.Valid {
		return nil, err
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, jwt.ErrTokenMalformed
	}
	return claims, nil
}

func LoginHandler(w http.ResponseWriter, r *http.Request) {
	username := r.FormValue("username")
	password := r.FormValue("password")
	if models.VerifyUser(username, password) {
		user, err := models.GetUserByUsername(username)
		if err != nil {
			render(w, r, "login.html", map[string]any{"Error": "Server error"})
			return
		}
		token, err := GenerateJWT(user.ID, username, user.IsAdmin)
		if err != nil {
			render(w, r, "login.html", map[string]any{"Error": "Server error"})
			return
		}
		cookie := &http.Cookie{
			Name:     "jwt",
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			Secure:   config.Get().SecureCookies,
			SameSite: http.SameSiteLaxMode,
		}
		http.SetCookie(w, cookie)
		http.Redirect(w, r, "/simplehost", http.StatusSeeOther)
	} else {
		render(w, r, "login.html", map[string]any{"Error": "Invalid username or password"})
	}
}

func RegisterHandler(w http.ResponseWriter, r *http.Request) {
	token := r.FormValue("token")
	username := r.FormValue("username")
	password := r.FormValue("password")
	retype := r.FormValue("retype")

	// Determine email source and validate access
	var email string
	var invitation *models.PendingInvitation
	if token != "" {
		// Invitation-based registration
		var err error
		invitation, err = models.ValidateInvitation(token)
		if err != nil {
			render(w, r, "register.html", map[string]any{"Error": "This invitation link is invalid or has expired."})
			return
		}
		email = invitation.Email
	} else if config.Get().PublicRegistration {
		// Public registration
		email = r.FormValue("email")
	} else {
		http.Error(w, "Registration is disabled", http.StatusForbidden)
		return
	}

	// Re-render helper for validation errors
	errData := func(msg string) map[string]any {
		data := map[string]any{"Error": msg}
		if invitation != nil {
			data["Token"] = token
			data["Email"] = email
			data["InviteMode"] = true
		}
		return data
	}

	if password != retype {
		render(w, r, "register.html", errData("Passwords do not match"))
		return
	}
	if !validatePassword(password) {
		render(w, r, "register.html", errData("Password must be at least 8 characters and include uppercase, lowercase, number, and special character."))
		return
	}
	if err := models.CreateUser(username, email, password); err != nil {
		render(w, r, "register.html", errData("Username or email already exists."))
		return
	}

	if invitation != nil {
		models.InvalidateInvitation(token)
	}

	render(w, r, "login.html", map[string]any{"Message": "Account created! Please log in."})
}

func validatePassword(pw string) bool {
	if len(pw) < 8 {
		return false
	}
	hasUpper := false
	hasLower := false
	hasNumber := false
	hasSpecial := false
	for _, c := range pw {
		switch {
		case 'A' <= c && c <= 'Z':
			hasUpper = true
		case 'a' <= c && c <= 'z':
			hasLower = true
		case '0' <= c && c <= '9':
			hasNumber = true
		case (c >= 33 && c <= 47) || (c >= 58 && c <= 64) || (c >= 91 && c <= 96) || (c >= 123 && c <= 126):
			hasSpecial = true
		}
	}
	return hasUpper && hasLower && hasNumber && hasSpecial
}

func SuccessPageHandler(w http.ResponseWriter, r *http.Request) {
	claims, err := getUserClaims(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	data := map[string]any{"Username": claims["username"], "Message": ""}
	render(w, r, "success.html", data)
}

func LogoutHandler(w http.ResponseWriter, r *http.Request) {
	cookie := &http.Cookie{
		Name:     "jwt",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
		SameSite: http.SameSiteLaxMode,
	}
	http.SetCookie(w, cookie)
	render(w, r, "login.html", map[string]any{"Message": "Logged out."})
}

// AuthMiddleware wraps a handler and ensures the user is authenticated
func AuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uc, err := getUserClaims(r)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), claimsKey, uc)
		next(w, r.WithContext(ctx))
	}
}

func getUserClaims(r *http.Request) (map[string]any, error) {
	cookie, err := r.Cookie("jwt")
	if err != nil {
		return nil, err
	}
	claims, err := ValidateJWT(cookie.Value)
	if err != nil {
		return nil, err
	}
	return claims, nil
}

func GetUserIDFromRequest(r *http.Request) string {
	claims, _ := r.Context().Value(claimsKey).(map[string]any)
	userID := ""
	if claims != nil {
		if id, ok := claims["userId"].(string); ok {
			userID = id
		}
	}
	return userID
}

func IsAdminFromRequest(r *http.Request) bool {
	claims, _ := r.Context().Value(claimsKey).(map[string]any)
	if claims == nil {
		return false
	}
	isAdmin, _ := claims["isAdmin"].(bool)
	return isAdmin
}

// AdminMiddleware wraps a handler and ensures the user is authenticated and an admin
func AdminMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return AuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if !IsAdminFromRequest(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

func ForgotPasswordHandler(w http.ResponseWriter, r *http.Request) {
	email := r.FormValue("email")

	// Always show the same message to avoid revealing whether an email exists
	successMsg := "If an account with that email exists, we've sent a password reset link."

	user, err := models.GetUserByEmail(email)
	if err != nil {
		// User not found — still show success message
		render(w, r, "forgot_password.html", map[string]any{"Message": successMsg})
		return
	}

	token, err := models.CreatePasswordResetToken(user.ID)
	if err != nil {
		slog.Error("failed to create reset token", "error", err)
		render(w, r, "forgot_password.html", map[string]any{"Message": successMsg})
		return
	}

	if err := SendPasswordResetEmail(user.Email, token); err != nil {
		slog.Error("failed to send reset email", "error", err)
	}

	render(w, r, "forgot_password.html", map[string]any{"Message": successMsg})
}

func ResetPasswordHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		render(w, r, "reset_password.html", map[string]any{"Error": "Invalid or missing reset token."})
		return
	}

	_, err := models.ValidateResetToken(token)
	if err != nil {
		render(w, r, "reset_password.html", map[string]any{"Error": "This reset link is invalid or has expired."})
		return
	}

	render(w, r, "reset_password.html", map[string]any{"Token": token})
}

func ResetPasswordSubmitHandler(w http.ResponseWriter, r *http.Request) {
	token := r.FormValue("token")
	password := r.FormValue("password")
	retype := r.FormValue("retype")

	if password != retype {
		render(w, r, "reset_password.html", map[string]any{"Error": "Passwords do not match.", "Token": token})
		return
	}

	if !validatePassword(password) {
		render(w, r, "reset_password.html", map[string]any{
			"Error": "Password must be at least 8 characters and include uppercase, lowercase, number, and special character.",
			"Token": token,
		})
		return
	}

	userID, err := models.ValidateResetToken(token)
	if err != nil {
		render(w, r, "reset_password.html", map[string]any{"Error": "This reset link is invalid or has expired."})
		return
	}

	if err := models.ResetPassword(userID, password); err != nil {
		slog.Error("failed to reset password", "error", err)
		render(w, r, "reset_password.html", map[string]any{"Error": "Failed to reset password. Please try again.", "Token": token})
		return
	}

	if err := models.InvalidateResetToken(token); err != nil {
		slog.Error("failed to invalidate reset token", "error", err)
	}

	render(w, r, "login.html", map[string]any{"Message": "Password reset successfully! Please log in."})
}
