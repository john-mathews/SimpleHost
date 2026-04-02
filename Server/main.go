package main

import (
	"database/sql"
	"html/template"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"time"

	"simplehost-server/config"
	"simplehost-server/controllers"
	"simplehost-server/models"
	"simplehost-server/shared"

	_ "modernc.org/sqlite"
)

const templateFolderPath = "templates"

var templates map[string]*template.Template

func initTemplates() {
	templates = make(map[string]*template.Template)
	pages := []string{
		"login.html",
		"register.html",
		"simplehost.html",
		"success.html",
		"404.html",
		"forgot_password.html",
		"reset_password.html",
		"admin_create_user.html",
	}
	for _, page := range pages {
		tmpl, err := template.New("").ParseFS(shared.TemplatesFS,
			templateFolderPath+"/"+page,
			templateFolderPath+"/base.html",
		)
		if err != nil {
			log.Fatalf("Failed to parse template %s: %v", page, err)
		}
		templates[page] = tmpl
	}
}

func initDB(dbDir string) *sql.DB {
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		log.Fatalf("Failed to create database directory: %v", err)
	}
	db, err := sql.Open("sqlite", dbDir+"/simplehost.db")
	if err != nil {
		log.Fatal(err)
	}
	createTable := `CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		username TEXT UNIQUE NOT NULL,
		email TEXT UNIQUE NOT NULL,
		password TEXT NOT NULL
	);`
	_, err = db.Exec(createTable)
	if err != nil {
		log.Fatal(err)
	}

	createResetTokensTable := `CREATE TABLE IF NOT EXISTS password_reset_tokens (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		token TEXT UNIQUE NOT NULL,
		expires_at DATETIME NOT NULL,
		used BOOLEAN DEFAULT FALSE,
		FOREIGN KEY (user_id) REFERENCES users(id)
	);`
	_, err = db.Exec(createResetTokensTable)
	if err != nil {
		log.Fatal(err)
	}

	// Migration: add is_admin column if it doesn't exist (ignore error if already present)
	db.Exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN DEFAULT FALSE")

	createInvitationsTable := `CREATE TABLE IF NOT EXISTS pending_invitations (
		id TEXT PRIMARY KEY,
		email TEXT NOT NULL,
		token TEXT UNIQUE NOT NULL,
		expires_at DATETIME NOT NULL,
		invited_by TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (invited_by) REFERENCES users(id)
	);`
	_, err = db.Exec(createInvitationsTable)
	if err != nil {
		log.Fatal(err)
	}

	return db
}

func getUploaderJSVersion() string {
	// Try to get the mod time of uploader.js from the embedded FS
	info, err := fs.Stat(shared.StaticFS, "templates/uploader.js")
	if err == nil {
		return info.ModTime().Format("20060102150405") // yyyymmddhhmmss
	}
	return time.Now().Format("20060102150405") // fallback: current time
}

func mergeData(data any, extra map[string]any) map[string]any {
	m, ok := data.(map[string]any)
	if !ok {
		m = map[string]any{"Data": data}
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func render(w http.ResponseWriter, r *http.Request, name string, data any) {
	tmpl, ok := templates[name]
	if !ok {
		slog.Error("template not found", "template", name)
		http.Error(w, "Template not found", http.StatusInternalServerError)
		return
	}
	version := getUploaderJSVersion()
	merged := mergeData(data, map[string]any{
		"UploaderJSVersion":  version,
		"PublicRegistration": config.Get().PublicRegistration,
		"IsAdmin":            controllers.IsAdminFromRequest(r),
	})
	if err := tmpl.ExecuteTemplate(w, "base", merged); err != nil {
		slog.Error("failed to execute template", "template", name, "error", err)
		http.Error(w, "Error executing template", http.StatusInternalServerError)
	}
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"duration", time.Since(start),
		)
	})
}

func main() {
	cfg := config.Load()
	initTemplates()

	db := initDB(cfg.DatabaseDir)
	defer db.Close()
	models.SetDB(db)

	// Initialize virtual filesystem tables
	if err := models.InitVirtualFileSystemTables(); err != nil {
		log.Fatalf("Failed to initialize virtual filesystem tables: %v", err)
	}
	// Ensure root folder exists
	if err := models.EnsureRootFolder(); err != nil {
		log.Fatalf("Failed to create root folder: %v", err)
	}

	controllers.SetRender(render)

	router := http.NewServeMux()

	// Public routes
	router.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, "login.html", nil)
	})
	router.HandleFunc("POST /login", controllers.LoginHandler)
	router.HandleFunc("GET /register", func(w http.ResponseWriter, r *http.Request) {
		if config.Get().PublicRegistration {
			render(w, r, "register.html", nil)
			return
		}
		// Private mode: require a valid invitation token
		token := r.URL.Query().Get("token")
		if token == "" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		invitation, err := models.ValidateInvitation(token)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		render(w, r, "register.html", map[string]any{
			"Token":      token,
			"Email":      invitation.Email,
			"InviteMode": true,
		})
	})
	router.HandleFunc("POST /register", controllers.RegisterHandler)
	router.HandleFunc("POST /logout", controllers.LogoutHandler)
	router.HandleFunc("GET /forgot-password", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, "forgot_password.html", nil)
	})
	router.HandleFunc("POST /forgot-password", controllers.ForgotPasswordHandler)
	router.HandleFunc("GET /reset-password", controllers.ResetPasswordHandler)
	router.HandleFunc("POST /reset-password", controllers.ResetPasswordSubmitHandler)
	router.HandleFunc("GET /favicon.ico", http.NotFound)
	router.HandleFunc("GET /404", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		render(w, r, "404.html", nil)
	})

	// Static files
	staticFiles, _ := fs.Sub(shared.StaticFS, "templates")
	router.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFiles))))

	// Protected routes
	router.HandleFunc("GET /simplehost", controllers.AuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		render(w, r, "simplehost.html", nil)
	}))
	router.HandleFunc("GET /success", controllers.AuthMiddleware(controllers.SuccessPageHandler))
	router.HandleFunc("GET /success-message", controllers.AuthMiddleware(controllers.SuccessMessageHandler))

	// Admin routes
	router.HandleFunc("GET /admin/create-user", controllers.AdminMiddleware(controllers.AdminCreateUserPageHandler))
	router.HandleFunc("POST /admin/create-user", controllers.AdminMiddleware(controllers.AdminCreateUserHandler))

	// Protected API routes
	router.HandleFunc("POST /api/upload", controllers.AuthMiddleware(controllers.UploadHandler))
	router.HandleFunc("GET /api/files-list", controllers.AuthMiddleware(controllers.FolderListPartialHandler))
	router.HandleFunc("POST /api/create-folder", controllers.AuthMiddleware(controllers.CreateFolderAPIHandler))
	router.HandleFunc("GET /api/download", controllers.AuthMiddleware(controllers.DownloadHandler))
	router.HandleFunc("GET /api/breadcrumbs", controllers.AuthMiddleware(controllers.BreadcrumbsHandler))
	router.HandleFunc("DELETE /api/file/{id}", controllers.AuthMiddleware(controllers.DeleteFileHandler))
	router.HandleFunc("PATCH /api/file/{id}", controllers.AuthMiddleware(controllers.RenameFileHandler))
	router.HandleFunc("POST /api/file/move", controllers.AuthMiddleware(controllers.MoveFileHandler))
	router.HandleFunc("POST /api/folder/delete", controllers.AuthMiddleware(controllers.DeleteFolderHandler))
	router.HandleFunc("PATCH /api/folder/{id}", controllers.AuthMiddleware(controllers.RenameFolderHandler))
	router.HandleFunc("POST /api/folder/move", controllers.AuthMiddleware(controllers.MoveFolderHandler))
	router.HandleFunc("GET /api/folders", controllers.AuthMiddleware(controllers.FolderListForMoveHandler))

	// Catch-all for unknown routes
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		render(w, r, "404.html", nil)
	})

	addr := ":" + cfg.Port
	slog.Info("Server running", "addr", addr)
	http.ListenAndServe(addr, requestLogger(router))
}
