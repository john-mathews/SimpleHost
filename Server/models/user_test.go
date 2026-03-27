package models

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestCreateUser(t *testing.T) {
	setupTestDB(t)

	err := CreateUser("alice", "alice@example.com", "Password1!")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	user, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatalf("GetUserByUsername failed: %v", err)
	}
	if user.Username != "alice" {
		t.Errorf("expected username alice, got %s", user.Username)
	}
	if user.Email != "alice@example.com" {
		t.Errorf("expected email alice@example.com, got %s", user.Email)
	}
	// Password should be bcrypt hashed, not plaintext
	if user.Password == "Password1!" {
		t.Error("password stored as plaintext")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte("Password1!")); err != nil {
		t.Error("stored password is not a valid bcrypt hash of the original")
	}
}

func TestCreateUser_DuplicateUsername(t *testing.T) {
	setupTestDB(t)

	if err := CreateUser("bob", "bob1@example.com", "Password1!"); err != nil {
		t.Fatalf("first CreateUser failed: %v", err)
	}
	err := CreateUser("bob", "bob2@example.com", "Password1!")
	if err == nil {
		t.Error("expected error for duplicate username, got nil")
	}
}

func TestCreateUser_DuplicateEmail(t *testing.T) {
	setupTestDB(t)

	if err := CreateUser("user1", "same@example.com", "Password1!"); err != nil {
		t.Fatalf("first CreateUser failed: %v", err)
	}
	err := CreateUser("user2", "same@example.com", "Password1!")
	if err == nil {
		t.Error("expected error for duplicate email, got nil")
	}
}

func TestVerifyUser(t *testing.T) {
	setupTestDB(t)

	if err := CreateUser("carol", "carol@example.com", "Password1!"); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	tests := []struct {
		name     string
		username string
		password string
		want     bool
	}{
		{"correct credentials", "carol", "Password1!", true},
		{"wrong password", "carol", "WrongPass1!", false},
		{"nonexistent user", "nobody", "Password1!", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := VerifyUser(tt.username, tt.password)
			if got != tt.want {
				t.Errorf("VerifyUser(%q, %q) = %v, want %v", tt.username, tt.password, got, tt.want)
			}
		})
	}
}

func TestGetUserByUsername_NotFound(t *testing.T) {
	setupTestDB(t)

	user, err := GetUserByUsername("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent user, got nil")
	}
	if user != nil {
		t.Error("expected nil user for nonexistent username")
	}
}
