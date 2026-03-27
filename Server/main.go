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

func render(w http.ResponseWriter, _ *http.Request, name string, data any) {
	tmpl, err := template.New("").ParseFS(shared.TemplatesFS, templateFolderPath+"/"+name, templateFolderPath+"/base.html")
	if err != nil {
		slog.Error("failed to parse template", "template", name, "error", err)
		http.Error(w, "Error parsing template", http.StatusInternalServerError)
		return
	}
	version := getUploaderJSVersion()
	merged := mergeData(data, map[string]any{"UploaderJSVersion": version})
	err = tmpl.ExecuteTemplate(w, "base", merged)
	if err != nil {
		slog.Error("failed to execute template", "template", name, "error", err)
		http.Error(w, "Error executing template", http.StatusInternalServerError)
		return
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

	db := initDB(cfg.DatabaseDir)
	defer db.Close()
	models.SetUserDB(db)
	models.SetFSDB(db)

	// Initialize virtual filesystem tables
	if err := models.InitVirtualFileSystemTables(); err != nil {
		log.Fatalf("Failed to initialize virtual filesystem tables: %v", err)
	}
	// Ensure root folder exists
	if err := models.EnsureRootFolder(); err != nil {
		log.Fatalf("Failed to create root folder: %v", err)
	}

	router := http.NewServeMux()

	// Public routes
	router.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, "login.html", nil)
	})
	router.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		controllers.LoginHandler(w, r, render)
	})
	router.HandleFunc("GET /register", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, "register.html", nil)
	})
	router.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		controllers.RegisterHandler(w, r, render)
	})
	router.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		controllers.LogoutHandler(w, r, render)
	})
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
	router.HandleFunc("GET /success", controllers.AuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		controllers.SuccessPageHandler(w, r, render)
	}))
	router.HandleFunc("GET /success-message", controllers.AuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		controllers.SuccessMessageHandler(w, r, render)
	}))

	// Protected API routes
	router.HandleFunc("POST /api/upload", controllers.AuthMiddleware(controllers.UploadHandler))
	router.HandleFunc("GET /api/files-list", controllers.AuthMiddleware(controllers.FolderListPartialHandler))
	router.HandleFunc("POST /api/create-folder", controllers.AuthMiddleware(controllers.CreateFolderAPIHandler))
	router.HandleFunc("GET /api/download", controllers.AuthMiddleware(controllers.DownloadHandler))
	router.HandleFunc("GET /api/breadcrumbs", controllers.AuthMiddleware(controllers.BreadcrumbsHandler))
	router.HandleFunc("DELETE /api/file/{id}", controllers.AuthMiddleware(controllers.DeleteFileHandler))
	router.HandleFunc("POST /api/folder/delete", controllers.AuthMiddleware(controllers.DeleteFolderHandler))

	// Catch-all for unknown routes
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		render(w, r, "404.html", nil)
	})

	addr := ":" + cfg.Port
	slog.Info("Server running", "addr", addr)
	http.ListenAndServe(addr, requestLogger(router))
}
