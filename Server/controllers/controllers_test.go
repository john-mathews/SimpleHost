package controllers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"simplehost-server/config"
	"simplehost-server/models"

	_ "modernc.org/sqlite"
)

func setupControllerTest(t *testing.T) {
	t.Helper()

	// Set required env vars for config
	t.Setenv("JWT_SECRET", "test-secret-key-for-testing")
	t.Setenv("PORT", "8080")
	t.Setenv("DATABASE_DIR", t.TempDir())
	t.Setenv("UPLOAD_DIR", t.TempDir())
	t.Setenv("SECURE_COOKIES", "false")
	t.Setenv("RESEND_API_KEY", "re_test_key")
	t.Setenv("APP_DOMAIN", "http://localhost:8080")
	t.Setenv("FROM_EMAIL", "test@localhost")
	t.Setenv("PUBLIC_REGISTRATION", "true")
	config.Load()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory db: %v", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		username TEXT UNIQUE NOT NULL,
		email TEXT UNIQUE NOT NULL,
		password TEXT NOT NULL,
		is_admin BOOLEAN DEFAULT FALSE
	);`)
	if err != nil {
		t.Fatalf("failed to create users table: %v", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS password_reset_tokens (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		token TEXT UNIQUE NOT NULL,
		expires_at DATETIME NOT NULL,
		used BOOLEAN DEFAULT FALSE,
		FOREIGN KEY (user_id) REFERENCES users(id)
	);`)
	if err != nil {
		t.Fatalf("failed to create password_reset_tokens table: %v", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS pending_invitations (
		id TEXT PRIMARY KEY,
		email TEXT NOT NULL,
		token TEXT UNIQUE NOT NULL,
		expires_at DATETIME NOT NULL,
		invited_by TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (invited_by) REFERENCES users(id)
	);`)
	if err != nil {
		t.Fatalf("failed to create pending_invitations table: %v", err)
	}

	models.SetDB(db)

	if err := models.InitVirtualFileSystemTables(); err != nil {
		t.Fatalf("failed to init filesystem tables: %v", err)
	}
	if err := models.EnsureRootFolder(); err != nil {
		t.Fatalf("failed to ensure root folder: %v", err)
	}

	// Stub render to return JSON with template name + data
	SetRender(func(w http.ResponseWriter, r *http.Request, tmpl string, data any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"template": tmpl,
			"data":     data,
		})
	})

	t.Cleanup(func() { db.Close() })
}

// addAuthCookie generates a JWT and adds it as a cookie to the request
func addAuthCookie(t *testing.T, r *http.Request, userID, username string) {
	t.Helper()
	token, err := GenerateJWT(userID, username, false)
	if err != nil {
		t.Fatalf("GenerateJWT failed: %v", err)
	}
	r.AddCookie(&http.Cookie{Name: "jwt", Value: token})
}

// addClaimsContext adds auth claims directly to the request context (for handlers behind AuthMiddleware)
func addClaimsContext(r *http.Request, userID, username string) *http.Request {
	claims := map[string]any{
		"userId":   userID,
		"username": username,
	}
	ctx := context.WithValue(r.Context(), claimsKey, claims)
	return r.WithContext(ctx)
}

// --- JWT Tests ---

func TestGenerateAndValidateJWT(t *testing.T) {
	setupControllerTest(t)

	token, err := GenerateJWT("user-123", "alice", false)
	if err != nil {
		t.Fatalf("GenerateJWT failed: %v", err)
	}

	claims, err := ValidateJWT(token)
	if err != nil {
		t.Fatalf("ValidateJWT failed: %v", err)
	}
	if claims["userId"] != "user-123" {
		t.Errorf("expected userId 'user-123', got %v", claims["userId"])
	}
	if claims["username"] != "alice" {
		t.Errorf("expected username 'alice', got %v", claims["username"])
	}
}

// --- AuthMiddleware Tests ---

func TestAuthMiddleware_NoCookie(t *testing.T) {
	setupControllerTest(t)

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})

	req := httptest.NewRequest("GET", "/protected", nil)
	rr := httptest.NewRecorder()
	AuthMiddleware(inner).ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("expected 303, got %d", rr.Code)
	}
	loc := rr.Header().Get("Location")
	if loc != "/login" {
		t.Errorf("expected redirect to /login, got %q", loc)
	}
}

func TestAuthMiddleware_InvalidToken(t *testing.T) {
	setupControllerTest(t)

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})

	req := httptest.NewRequest("GET", "/protected", nil)
	req.AddCookie(&http.Cookie{Name: "jwt", Value: "invalid-token"})
	rr := httptest.NewRecorder()
	AuthMiddleware(inner).ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("expected 303, got %d", rr.Code)
	}
}

func TestAuthMiddleware_ValidToken(t *testing.T) {
	setupControllerTest(t)

	reached := false
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest("GET", "/protected", nil)
	addAuthCookie(t, req, "user-1", "alice")
	rr := httptest.NewRecorder()
	AuthMiddleware(inner).ServeHTTP(rr, req)

	if !reached {
		t.Error("inner handler was not called")
	}
	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
}

// --- Login Tests ---

func TestLoginHandler_Success(t *testing.T) {
	setupControllerTest(t)

	if err := models.CreateUser("loginuser", "login@example.com", "Password1!"); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	form := url.Values{"username": {"loginuser"}, "password": {"Password1!"}}
	req := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()

	LoginHandler(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("expected 303 redirect, got %d", rr.Code)
	}
	loc := rr.Header().Get("Location")
	if loc != "/simplehost" {
		t.Errorf("expected redirect to /simplehost, got %q", loc)
	}
	// Check Set-Cookie header
	cookies := rr.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == "jwt" && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Error("expected jwt cookie to be set")
	}
}

func TestLoginHandler_BadPassword(t *testing.T) {
	setupControllerTest(t)

	if err := models.CreateUser("badpwuser", "badpw@example.com", "Password1!"); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	form := url.Values{"username": {"badpwuser"}, "password": {"WrongPass1!"}}
	req := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()

	LoginHandler(rr, req)

	// Should render login.html with error (via stub render = JSON)
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	if resp["template"] != "login.html" {
		t.Errorf("expected template 'login.html', got %v", resp["template"])
	}
	data, _ := resp["data"].(map[string]any)
	if data["Error"] == nil || data["Error"] == "" {
		t.Error("expected error message in render data")
	}
}

// --- Register Tests ---

func TestRegisterHandler(t *testing.T) {
	setupControllerTest(t)

	tests := []struct {
		name         string
		username     string
		email        string
		password     string
		retype       string
		wantTemplate string
		wantError    bool
	}{
		{"success", "newuser", "new@example.com", "Password1!", "Password1!", "login.html", false},
		{"password mismatch", "user2", "u2@example.com", "Password1!", "Different1!", "register.html", true},
		{"weak password", "user3", "u3@example.com", "weak", "weak", "register.html", true},
		{"duplicate username", "newuser", "other@example.com", "Password1!", "Password1!", "register.html", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form := url.Values{
				"username": {tt.username},
				"email":    {tt.email},
				"password": {tt.password},
				"retype":   {tt.retype},
			}
			req := httptest.NewRequest("POST", "/register", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()

			RegisterHandler(rr, req)

			var resp map[string]any
			json.NewDecoder(rr.Body).Decode(&resp)
			if resp["template"] != tt.wantTemplate {
				t.Errorf("expected template %q, got %v", tt.wantTemplate, resp["template"])
			}
			data, _ := resp["data"].(map[string]any)
			hasError := data["Error"] != nil && data["Error"] != ""
			if hasError != tt.wantError {
				t.Errorf("expected error=%v, got error=%v (data=%v)", tt.wantError, hasError, data)
			}
		})
	}
}

// --- Logout Tests ---

func TestLogoutHandler(t *testing.T) {
	setupControllerTest(t)

	req := httptest.NewRequest("POST", "/logout", nil)
	rr := httptest.NewRecorder()

	LogoutHandler(rr, req)

	cookies := rr.Result().Cookies()
	for _, c := range cookies {
		if c.Name == "jwt" && c.MaxAge != -1 {
			t.Errorf("expected jwt cookie MaxAge=-1, got %d", c.MaxAge)
		}
	}
}

// --- GetUserIDFromRequest Tests ---

func TestGetUserIDFromRequest(t *testing.T) {
	setupControllerTest(t)

	// With claims in context
	req := httptest.NewRequest("GET", "/", nil)
	req = addClaimsContext(req, "user-42", "testuser")
	id := GetUserIDFromRequest(req)
	if id != "user-42" {
		t.Errorf("expected 'user-42', got %q", id)
	}

	// Without claims
	req2 := httptest.NewRequest("GET", "/", nil)
	id2 := GetUserIDFromRequest(req2)
	if id2 != "" {
		t.Errorf("expected empty string, got %q", id2)
	}
}

// --- Delete File Tests ---

func TestDeleteFileHandler(t *testing.T) {
	setupControllerTest(t)

	// Create a temp file on disk so DeleteFileByID doesn't fail on os.Remove
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "testfile.txt")
	os.WriteFile(tmpFile, []byte("hello"), 0644)

	models.InsertFile(models.File{
		ID: "del-f1", Name: "testfile.txt", FolderID: "root",
		StoragePath: tmpFile, OwnerID: "user-1", UploadedDate: time.Now(),
	})

	req := httptest.NewRequest("DELETE", "/api/file/del-f1", nil)
	req.SetPathValue("id", "del-f1")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	DeleteFileHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}

	// Verify file is gone from DB
	got, err := models.GetFileByID("del-f1")
	if err == nil && got != nil {
		t.Error("expected file to be deleted from DB")
	}
}

func TestDeleteFileHandler_Forbidden(t *testing.T) {
	setupControllerTest(t)

	models.InsertFile(models.File{
		ID: "del-f2", Name: "owned.txt", FolderID: "root",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})

	req := httptest.NewRequest("DELETE", "/api/file/del-f2", nil)
	req.SetPathValue("id", "del-f2")
	req = addClaimsContext(req, "user-2", "notowner")
	rr := httptest.NewRecorder()

	DeleteFileHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

// --- Delete Folder Tests ---

func TestDeleteFolderHandler_ModeFolder(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "df-folder", Name: "ToDelete",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFile(models.File{
		ID: "df-file", Name: "child.txt", FolderID: "df-folder",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})
	models.InsertFolder(models.Folder{
		ID: "df-subfolder", Name: "SubFolder",
		ParentID: sql.NullString{String: "df-folder", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"folder_id": "df-folder", "mode": "folder"})
	req := httptest.NewRequest("POST", "/api/folder/delete", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	DeleteFolderHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}

	// Folder should be gone
	folder, _ := models.GetFolderByID("df-folder")
	if folder != nil {
		t.Error("expected folder to be deleted")
	}

	// File should be moved to root
	file, err := models.GetFileByID("df-file")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if file.FolderID != "root" {
		t.Errorf("expected file moved to root, got %q", file.FolderID)
	}

	// Subfolder should be moved to root
	sub, err := models.GetFolderByID("df-subfolder")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if !sub.ParentID.Valid || sub.ParentID.String != "root" {
		t.Errorf("expected subfolder parent to be root, got %v", sub.ParentID)
	}
}

func TestDeleteFolderHandler_ModeAll(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "da-folder", Name: "DeleteAll",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "da-sub", Name: "Sub",
		ParentID: sql.NullString{String: "da-folder", Valid: true},
		OwnerID:  "user-1",
	})

	// Create temp files so os.Remove doesn't fail
	tmpDir := t.TempDir()
	f1 := filepath.Join(tmpDir, "f1.txt")
	f2 := filepath.Join(tmpDir, "f2.txt")
	os.WriteFile(f1, []byte("a"), 0644)
	os.WriteFile(f2, []byte("b"), 0644)

	models.InsertFile(models.File{
		ID: "da-file1", Name: "f1.txt", FolderID: "da-folder",
		StoragePath: f1, OwnerID: "user-1", UploadedDate: time.Now(),
	})
	models.InsertFile(models.File{
		ID: "da-file2", Name: "f2.txt", FolderID: "da-sub",
		StoragePath: f2, OwnerID: "user-1", UploadedDate: time.Now(),
	})

	body, _ := json.Marshal(map[string]string{"folder_id": "da-folder", "mode": "all"})
	req := httptest.NewRequest("POST", "/api/folder/delete", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	DeleteFolderHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}

	// Everything should be gone
	folder, _ := models.GetFolderByID("da-folder")
	if folder != nil {
		t.Error("expected folder to be deleted")
	}
	sub, _ := models.GetFolderByID("da-sub")
	if sub != nil {
		t.Error("expected subfolder to be deleted")
	}
	file1, _ := models.GetFileByID("da-file1")
	if file1 != nil {
		t.Error("expected file1 to be deleted")
	}
	file2, _ := models.GetFileByID("da-file2")
	if file2 != nil {
		t.Error("expected file2 to be deleted")
	}
}

// --- Create Folder Tests ---

func TestCreateFolderAPIHandler(t *testing.T) {
	setupControllerTest(t)

	form := url.Values{"parent_id": {"root"}, "name": {"NewFolder"}}
	req := httptest.NewRequest("POST", "/api/folder/create", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = addClaimsContext(req, "user-1", "creator")
	rr := httptest.NewRecorder()

	CreateFolderAPIHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}

	// Verify folder exists in DB
	folders, _, err := models.GetFolderChildren("root", "user-1")
	if err != nil {
		t.Fatalf("GetFolderChildren failed: %v", err)
	}
	found := false
	for _, f := range folders {
		if f.Name == "NewFolder" {
			found = true
		}
	}
	if !found {
		t.Error("expected 'NewFolder' to exist in root")
	}
}

// --- Breadcrumbs Tests ---

func TestBreadcrumbsHandler(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "bc-a", Name: "FolderA",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "bc-b", Name: "FolderB",
		ParentID: sql.NullString{String: "bc-a", Valid: true},
		OwnerID:  "user-1",
	})

	req := httptest.NewRequest("GET", "/api/breadcrumbs?folderId=bc-b", nil)
	rr := httptest.NewRecorder()

	BreadcrumbsHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}

	var path []map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&path); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(path) != 3 {
		t.Fatalf("expected 3 items in path, got %d", len(path))
	}
	if path[0]["ID"] != "root" {
		t.Errorf("path[0] should be root, got %v", path[0]["ID"])
	}
	if path[1]["ID"] != "bc-a" {
		t.Errorf("path[1] should be bc-a, got %v", path[1]["ID"])
	}
	if path[2]["ID"] != "bc-b" {
		t.Errorf("path[2] should be bc-b, got %v", path[2]["ID"])
	}
}

// --- Download Tests ---

func TestDownloadHandler(t *testing.T) {
	setupControllerTest(t)

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "download.txt")
	os.WriteFile(tmpFile, []byte("file content here"), 0644)

	models.InsertFile(models.File{
		ID: "dl-file", Name: "download.txt", FolderID: "root",
		StoragePath: tmpFile, OwnerID: "user-1", UploadedDate: time.Now(),
		IsPrivate: false,
	})

	req := httptest.NewRequest("GET", "/download?fileId=dl-file", nil)
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	DownloadHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Header().Get("Content-Disposition"), "attachment") {
		t.Error("expected Content-Disposition to contain 'attachment'")
	}
	if !strings.Contains(rr.Header().Get("Content-Disposition"), "download.txt") {
		t.Error("expected Content-Disposition to contain filename")
	}
	body := rr.Body.String()
	if body != "file content here" {
		t.Errorf("expected file content, got %q", body)
	}
}

func TestDownloadHandler_PrivateFile(t *testing.T) {
	setupControllerTest(t)

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "private.txt")
	os.WriteFile(tmpFile, []byte("secret"), 0644)

	models.InsertFile(models.File{
		ID: "priv-dl", Name: "private.txt", FolderID: "root",
		StoragePath: tmpFile, OwnerID: "user-1", UploadedDate: time.Now(),
		IsPrivate: true,
	})

	req := httptest.NewRequest("GET", "/download?fileId=priv-dl", nil)
	req = addClaimsContext(req, "user-2", "notowner")
	rr := httptest.NewRecorder()

	DownloadHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

// --- Rename File Tests ---

func TestRenameFileHandler(t *testing.T) {
	setupControllerTest(t)

	models.InsertFile(models.File{
		ID: "ren-f1", Name: "old.txt", FolderID: "root",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})

	body, _ := json.Marshal(map[string]string{"name": "new.txt"})
	req := httptest.NewRequest("PATCH", "/api/file/ren-f1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "ren-f1")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	RenameFileHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
	file, err := models.GetFileByID("ren-f1")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if file.Name != "new.txt" {
		t.Errorf("expected name 'new.txt', got %q", file.Name)
	}
}

func TestRenameFileHandler_Forbidden(t *testing.T) {
	setupControllerTest(t)

	models.InsertFile(models.File{
		ID: "ren-f2", Name: "old.txt", FolderID: "root",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})

	body, _ := json.Marshal(map[string]string{"name": "new.txt"})
	req := httptest.NewRequest("PATCH", "/api/file/ren-f2", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "ren-f2")
	req = addClaimsContext(req, "user-2", "notowner")
	rr := httptest.NewRecorder()

	RenameFileHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

func TestRenameFileHandler_EmptyName(t *testing.T) {
	setupControllerTest(t)

	models.InsertFile(models.File{
		ID: "ren-f3", Name: "old.txt", FolderID: "root",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})

	body, _ := json.Marshal(map[string]string{"name": "   "})
	req := httptest.NewRequest("PATCH", "/api/file/ren-f3", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "ren-f3")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	RenameFileHandler(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

// --- Rename Folder Tests ---

func TestRenameFolderHandler(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "ren-d1", Name: "OldFolder",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"name": "NewFolder"})
	req := httptest.NewRequest("PATCH", "/api/folder/ren-d1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "ren-d1")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	RenameFolderHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
	folder, err := models.GetFolderByID("ren-d1")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if folder.Name != "NewFolder" {
		t.Errorf("expected name 'NewFolder', got %q", folder.Name)
	}
}

func TestRenameFolderHandler_Forbidden(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "ren-d2", Name: "OldFolder",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"name": "NewFolder"})
	req := httptest.NewRequest("PATCH", "/api/folder/ren-d2", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "ren-d2")
	req = addClaimsContext(req, "user-2", "notowner")
	rr := httptest.NewRecorder()

	RenameFolderHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

func TestRenameFolderHandler_EmptyName(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "ren-d3", Name: "OldFolder",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"name": ""})
	req := httptest.NewRequest("PATCH", "/api/folder/ren-d3", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "ren-d3")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	RenameFolderHandler(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

// --- Move File Tests ---

func TestMoveFileHandler(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "mv-target", Name: "Target",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFile(models.File{
		ID: "mv-f1", Name: "move.txt", FolderID: "root",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})

	body, _ := json.Marshal(map[string]string{"file_id": "mv-f1", "target_folder_id": "mv-target"})
	req := httptest.NewRequest("POST", "/api/file/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	MoveFileHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
	file, err := models.GetFileByID("mv-f1")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if file.FolderID != "mv-target" {
		t.Errorf("expected FolderID 'mv-target', got %q", file.FolderID)
	}
}

func TestMoveFileHandler_Forbidden(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "mv-target2", Name: "Target",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFile(models.File{
		ID: "mv-f2", Name: "move.txt", FolderID: "root",
		StoragePath: "/nonexistent", OwnerID: "user-1", UploadedDate: time.Now(),
	})

	body, _ := json.Marshal(map[string]string{"file_id": "mv-f2", "target_folder_id": "mv-target2"})
	req := httptest.NewRequest("POST", "/api/file/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-2", "notowner")
	rr := httptest.NewRecorder()

	MoveFileHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

func TestMoveFileHandler_MissingFields(t *testing.T) {
	setupControllerTest(t)

	body, _ := json.Marshal(map[string]string{"file_id": ""})
	req := httptest.NewRequest("POST", "/api/file/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	MoveFileHandler(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

// --- Move Folder Tests ---

func TestMoveFolderHandler(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "mvd-a", Name: "A",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "mvd-b", Name: "B",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"folder_id": "mvd-a", "target_folder_id": "mvd-b"})
	req := httptest.NewRequest("POST", "/api/folder/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	MoveFolderHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
	folder, err := models.GetFolderByID("mvd-a")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if !folder.ParentID.Valid || folder.ParentID.String != "mvd-b" {
		t.Errorf("expected parent 'mvd-b', got %v", folder.ParentID)
	}
}

func TestMoveFolderHandler_Cyclic(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "cyc-d1", Name: "A",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"folder_id": "cyc-d1", "target_folder_id": "cyc-d1"})
	req := httptest.NewRequest("POST", "/api/folder/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	MoveFolderHandler(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestMoveFolderHandler_CyclicDescendant(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "cyc-d2", Name: "A",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "cyc-d3", Name: "B",
		ParentID: sql.NullString{String: "cyc-d2", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"folder_id": "cyc-d2", "target_folder_id": "cyc-d3"})
	req := httptest.NewRequest("POST", "/api/folder/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	MoveFolderHandler(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestMoveFolderHandler_Forbidden(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "mvd-forbidden", Name: "A",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "mvd-forbidden-tgt", Name: "B",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})

	body, _ := json.Marshal(map[string]string{"folder_id": "mvd-forbidden", "target_folder_id": "mvd-forbidden-tgt"})
	req := httptest.NewRequest("POST", "/api/folder/move", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = addClaimsContext(req, "user-2", "notowner")
	rr := httptest.NewRecorder()

	MoveFolderHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

// --- FolderListForMove Tests ---

func TestFolderListForMoveHandler(t *testing.T) {
	setupControllerTest(t)

	models.InsertFolder(models.Folder{
		ID: "lm-1", Name: "Alpha",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "lm-2", Name: "Beta",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-1",
	})
	models.InsertFolder(models.Folder{
		ID: "lm-3", Name: "Other",
		ParentID: sql.NullString{String: "root", Valid: true},
		OwnerID:  "user-2",
	})

	req := httptest.NewRequest("GET", "/api/folders", nil)
	req = addClaimsContext(req, "user-1", "owner")
	rr := httptest.NewRecorder()

	FolderListForMoveHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
	var folders []map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&folders); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(folders) != 2 {
		t.Errorf("expected 2 folders, got %d", len(folders))
	}
	for _, f := range folders {
		if f["OwnerID"] != "user-1" {
			t.Errorf("expected only user-1 folders, got owner %v", f["OwnerID"])
		}
	}
}

// --- Registration Gating Tests ---

func TestRegisterHandler_Disabled(t *testing.T) {
	setupControllerTest(t)

	// Override to disable public registration
	t.Setenv("PUBLIC_REGISTRATION", "false")
	config.Load()

	form := url.Values{
		"username": {"newuser"},
		"email":    {"new@example.com"},
		"password": {"Password1!"},
		"retype":   {"Password1!"},
	}
	req := httptest.NewRequest("POST", "/register", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()

	RegisterHandler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d", rr.Code)
	}
}

// --- Admin Middleware Tests ---

func TestAdminMiddleware_NonAdmin(t *testing.T) {
	setupControllerTest(t)

	handler := AdminMiddleware(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest("GET", "/admin/create-user", nil)
	addAuthCookie(t, req, "user-1", "regularuser")
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected status 403 for non-admin, got %d", rr.Code)
	}
}

func TestAdminMiddleware_Admin(t *testing.T) {
	setupControllerTest(t)

	handler := AdminMiddleware(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest("GET", "/admin/create-user", nil)
	token, err := GenerateJWT("admin-1", "adminuser", true)
	if err != nil {
		t.Fatalf("GenerateJWT failed: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: "jwt", Value: token})
	rr := httptest.NewRecorder()

	handler(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200 for admin, got %d", rr.Code)
	}
}
