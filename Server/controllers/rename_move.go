package controllers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"simplehost-server/models"
)

// RenameFileHandler renames a file. PATCH /api/file/{id}
// Body: { "name": "new-name.txt" }
func RenameFileHandler(w http.ResponseWriter, r *http.Request) {
	fileID := r.PathValue("id")
	userID := GetUserIDFromRequest(r)

	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	file, err := models.GetFileByID(fileID)
	if err != nil || file == nil {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}
	if file.OwnerID != userID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	if err := models.RenameFile(fileID, name, userID); err != nil {
		slog.Error("failed to rename file", "error", err)
		http.Error(w, "Failed to rename file", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "renamed"})
}

// RenameFolderHandler renames a folder. PATCH /api/folder/{id}
// Body: { "name": "New Name" }
func RenameFolderHandler(w http.ResponseWriter, r *http.Request) {
	folderID := r.PathValue("id")
	userID := GetUserIDFromRequest(r)

	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	folder, err := models.GetFolderByID(folderID)
	if err != nil || folder == nil {
		http.Error(w, "Folder not found", http.StatusNotFound)
		return
	}
	if folder.OwnerID != userID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	if err := models.RenameFolder(folderID, name, userID); err != nil {
		slog.Error("failed to rename folder", "error", err)
		http.Error(w, "Failed to rename folder", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "renamed"})
}

// MoveFileHandler moves a file to a different folder. POST /api/file/move
// Body: { "file_id": "...", "target_folder_id": "..." }
func MoveFileHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileID         string `json:"file_id"`
		TargetFolderID string `json:"target_folder_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.FileID) == "" || strings.TrimSpace(body.TargetFolderID) == "" {
		http.Error(w, "file_id and target_folder_id are required", http.StatusBadRequest)
		return
	}

	userID := GetUserIDFromRequest(r)
	file, err := models.GetFileByID(body.FileID)
	if err != nil || file == nil {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}
	if file.OwnerID != userID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	target, err := models.GetFolderByID(body.TargetFolderID)
	if err != nil || target == nil {
		http.Error(w, "Target folder not found", http.StatusNotFound)
		return
	}

	if err := models.MoveFile(body.FileID, body.TargetFolderID, userID); err != nil {
		slog.Error("failed to move file", "error", err)
		http.Error(w, "Failed to move file", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "moved"})
}

// MoveFolderHandler moves a folder to a different parent. POST /api/folder/move
// Body: { "folder_id": "...", "target_folder_id": "..." }
func MoveFolderHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FolderID       string `json:"folder_id"`
		TargetFolderID string `json:"target_folder_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.FolderID) == "" || strings.TrimSpace(body.TargetFolderID) == "" {
		http.Error(w, "folder_id and target_folder_id are required", http.StatusBadRequest)
		return
	}

	userID := GetUserIDFromRequest(r)
	folder, err := models.GetFolderByID(body.FolderID)
	if err != nil || folder == nil {
		http.Error(w, "Folder not found", http.StatusNotFound)
		return
	}
	if folder.OwnerID != userID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	if err := models.MoveFolder(body.FolderID, body.TargetFolderID, userID); err != nil {
		if errors.Is(err, models.ErrCyclicMove) {
			http.Error(w, "Cannot move a folder into itself or its own subfolder", http.StatusBadRequest)
			return
		}
		slog.Error("failed to move folder", "error", err)
		http.Error(w, "Failed to move folder", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "moved"})
}

// FolderListForMoveHandler returns all folders owned by the current user. GET /api/folders
func FolderListForMoveHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromRequest(r)
	folders, err := models.GetAllFoldersForUser(userID)
	if err != nil {
		slog.Error("failed to list folders for move", "error", err)
		http.Error(w, "Failed to load folders", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(folders)
}
