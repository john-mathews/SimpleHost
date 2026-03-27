package controllers

import (
	"database/sql"
	"encoding/json"
	"html/template"
	"log"
	"log/slog"
	"net/http"
	"simplehost-server/models"
	"strings"

	"simplehost-server/shared"

	"github.com/google/uuid"
)

type NullString = sql.NullString

var (
	filesListTmpl  *template.Template
	folderItemTmpl *template.Template
)

func init() {
	var err error
	filesListTmpl, err = template.ParseFS(shared.TemplatesFS, "templates/files_list_partial.html", "templates/folder_item_partial.html")
	if err != nil {
		log.Fatalf("Failed to parse files_list_partial template: %v", err)
	}
	folderItemTmpl, err = template.ParseFS(shared.TemplatesFS, "templates/folder_item_partial.html")
	if err != nil {
		log.Fatalf("Failed to parse folder_item_partial template: %v", err)
	}
}

// FolderChildrenAPIHandler returns all child folders and files for a given folder id (or root if not provided)
func FolderChildrenAPIHandler(w http.ResponseWriter, r *http.Request) {
	folderID := r.URL.Query().Get("folder")
	if folderID == "" {
		folderID = "root"
	}
	userID := GetUserIDFromRequest(r)
	folders, files, err := models.GetFolderChildren(folderID, userID)
	if err != nil {
		slog.Error("failed to get folder children", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "Failed to load folder contents"})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{
		"folders": folders,
		"files":   files,
	})
}

// FolderListPartialHandler renders the files/folders list as HTML for htmx
func FolderListPartialHandler(w http.ResponseWriter, r *http.Request) {
	folderID := r.URL.Query().Get("folderId")
	if folderID == "" {
		folderID = "root"
	}
	userID := GetUserIDFromRequest(r)
	folders, files, err := models.GetFolderChildren(folderID, userID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("<div class='error'>Error loading files</div>"))
		return
	}
	data := map[string]any{
		"Folders":         folders,
		"Files":           files,
		"CurrentFolderID": folderID,
	}
	if err = filesListTmpl.Execute(w, data); err != nil {
		slog.Error("failed to execute files list template", "error", err)
	}
}

// CreateFolderAPIHandler creates a new folder as a child of the given parent folder
func CreateFolderAPIHandler(w http.ResponseWriter, r *http.Request) {
	parentID := r.FormValue("parent_id")
	if parentID == "" {
		parentID = "root"
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Folder name required"})
		return
	}
	ownerID := GetUserIDFromRequest(r)
	folder := models.Folder{
		ID:        uuid.New().String(),
		Name:      name,
		ParentID:  NullString{String: parentID, Valid: parentID != ""},
		OwnerID:   ownerID,
		IsPrivate: false,
	}
	err := models.InsertFolder(folder)
	if err != nil {
		slog.Error("failed to create folder", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "Failed to create folder"})
		return
	}
	folder.CanDelete = true // If you created it you are the owner so you can delete it
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err = folderItemTmpl.Execute(w, folder); err != nil {
		slog.Error("failed to execute folder item template", "error", err)
	}
}
