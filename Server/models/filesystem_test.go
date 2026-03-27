package models

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestEnsureRootFolder(t *testing.T) {
	setupTestDB(t)

	// Called once by setupTestDB, call again to verify idempotency
	if err := EnsureRootFolder(); err != nil {
		t.Fatalf("second EnsureRootFolder failed: %v", err)
	}

	folder, err := GetFolderByID("root")
	if err != nil {
		t.Fatalf("GetFolderByID(root) failed: %v", err)
	}
	if folder == nil {
		t.Fatal("root folder is nil")
	}
	if folder.Name != "Root" {
		t.Errorf("expected root folder name 'Root', got %q", folder.Name)
	}
	if folder.OwnerID != "system" {
		t.Errorf("expected root owner 'system', got %q", folder.OwnerID)
	}
	if folder.ParentID.Valid {
		t.Error("root folder should have nil parent")
	}
}

func TestInsertAndGetFolder(t *testing.T) {
	setupTestDB(t)

	folder := Folder{
		ID:        "folder-1",
		Name:      "Documents",
		ParentID:  sql.NullString{String: "root", Valid: true},
		OwnerID:   "user-1",
		IsPrivate: false,
	}
	if err := InsertFolder(folder); err != nil {
		t.Fatalf("InsertFolder failed: %v", err)
	}

	got, err := GetFolderByID("folder-1")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if got.Name != "Documents" {
		t.Errorf("expected name 'Documents', got %q", got.Name)
	}
	if got.OwnerID != "user-1" {
		t.Errorf("expected owner 'user-1', got %q", got.OwnerID)
	}
	if !got.ParentID.Valid || got.ParentID.String != "root" {
		t.Errorf("expected parent 'root', got %v", got.ParentID)
	}
}

func TestInsertAndGetFile(t *testing.T) {
	setupTestDB(t)

	now := time.Now().Truncate(time.Second)
	file := File{
		ID:           "file-1",
		Name:         "readme.txt",
		FolderID:     "root",
		StoragePath:  "/tmp/file-1",
		OwnerID:      "user-1",
		UploadedDate: now,
		IsPrivate:    false,
	}
	if err := InsertFile(file); err != nil {
		t.Fatalf("InsertFile failed: %v", err)
	}

	got, err := GetFileByID("file-1")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if got.Name != "readme.txt" {
		t.Errorf("expected name 'readme.txt', got %q", got.Name)
	}
	if got.FolderID != "root" {
		t.Errorf("expected folder 'root', got %q", got.FolderID)
	}
	if got.OwnerID != "user-1" {
		t.Errorf("expected owner 'user-1', got %q", got.OwnerID)
	}
}

func TestGetFileByFolderAndName(t *testing.T) {
	setupTestDB(t)

	file := File{
		ID:           "file-2",
		Name:         "notes.txt",
		FolderID:     "root",
		StoragePath:  "/tmp/file-2",
		OwnerID:      "user-1",
		UploadedDate: time.Now(),
		IsPrivate:    false,
	}
	if err := InsertFile(file); err != nil {
		t.Fatalf("InsertFile failed: %v", err)
	}

	// Found case
	got, err := GetFileByFolderAndName("root", "notes.txt")
	if err != nil {
		t.Fatalf("GetFileByFolderAndName failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected file, got nil")
	}
	if got.ID != "file-2" {
		t.Errorf("expected ID 'file-2', got %q", got.ID)
	}

	// Not found case
	got, err = GetFileByFolderAndName("root", "nonexistent.txt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Error("expected nil for nonexistent file")
	}
}

func TestGetFolderChildren(t *testing.T) {
	setupTestDB(t)

	// Create folders: public (owner1), private (owner2)
	InsertFolder(Folder{ID: "pub-folder", Name: "Public", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "owner1", IsPrivate: false})
	InsertFolder(Folder{ID: "priv-folder", Name: "Private", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "owner2", IsPrivate: true})

	// Create files: public (owner1), private (owner2)
	InsertFile(File{ID: "pub-file", Name: "public.txt", FolderID: "root", StoragePath: "/tmp/pub", OwnerID: "owner1", UploadedDate: time.Now(), IsPrivate: false})
	InsertFile(File{ID: "priv-file", Name: "private.txt", FolderID: "root", StoragePath: "/tmp/priv", OwnerID: "owner2", UploadedDate: time.Now(), IsPrivate: true})

	tests := []struct {
		name        string
		userID      string
		wantFolders int
		wantFiles   int
	}{
		{"owner1 sees public items only", "owner1", 1, 1},
		{"owner2 sees all (owns private)", "owner2", 2, 2},
		{"anonymous sees public only", "", 1, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			folders, files, err := GetFolderChildren("root", tt.userID)
			if err != nil {
				t.Fatalf("GetFolderChildren failed: %v", err)
			}
			if len(folders) != tt.wantFolders {
				t.Errorf("expected %d folders, got %d", tt.wantFolders, len(folders))
			}
			if len(files) != tt.wantFiles {
				t.Errorf("expected %d files, got %d", tt.wantFiles, len(files))
			}
		})
	}

	// Verify CanDelete for owner1
	folders, _, _ := GetFolderChildren("root", "owner1")
	for _, f := range folders {
		if f.ID == "pub-folder" && !f.CanDelete {
			t.Error("owner1 should be able to delete pub-folder")
		}
	}
}

func TestGetFolderPath(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "a", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "b", Name: "B", ParentID: sql.NullString{String: "a", Valid: true}, OwnerID: "user-1"})

	path, err := GetFolderPath("b")
	if err != nil {
		t.Fatalf("GetFolderPath failed: %v", err)
	}
	if len(path) != 3 {
		t.Fatalf("expected 3 folders in path, got %d", len(path))
	}
	if path[0].ID != "root" {
		t.Errorf("path[0] should be root, got %q", path[0].ID)
	}
	if path[1].ID != "a" {
		t.Errorf("path[1] should be a, got %q", path[1].ID)
	}
	if path[2].ID != "b" {
		t.Errorf("path[2] should be b, got %q", path[2].ID)
	}
}

func TestDeleteFileByID(t *testing.T) {
	setupTestDB(t)

	InsertFile(File{ID: "del-file", Name: "delete-me.txt", FolderID: "root", StoragePath: "/nonexistent/path", OwnerID: "user-1", UploadedDate: time.Now()})

	if err := DeleteFileByID("del-file", "user-1"); err != nil {
		t.Fatalf("DeleteFileByID failed: %v", err)
	}

	got, err := GetFileByID("del-file")
	if err == nil {
		t.Error("expected error after deletion")
	}
	if got != nil {
		t.Error("expected nil file after deletion")
	}
}

func TestDeleteFileByID_Forbidden(t *testing.T) {
	setupTestDB(t)

	InsertFile(File{ID: "owned-file", Name: "owned.txt", FolderID: "root", StoragePath: "/nonexistent/path", OwnerID: "user-1", UploadedDate: time.Now()})

	err := DeleteFileByID("owned-file", "user-2")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestDeleteFolderByID(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "del-folder", Name: "DeleteMe", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	if err := DeleteFolderByID("del-folder", "user-1"); err != nil {
		t.Fatalf("DeleteFolderByID failed: %v", err)
	}

	got, err := GetFolderByID("del-folder")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Error("expected nil folder after deletion")
	}
}

func TestDeleteFolderByID_Forbidden(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "owned-folder", Name: "Owned", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	err := DeleteFolderByID("owned-folder", "user-2")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestMoveFilesToParent(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "src-folder", Name: "Source", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFile(File{ID: "move-file", Name: "moveme.txt", FolderID: "src-folder", StoragePath: "/tmp/move", OwnerID: "user-1", UploadedDate: time.Now()})

	if err := MoveFilesToParent("src-folder", "root"); err != nil {
		t.Fatalf("MoveFilesToParent failed: %v", err)
	}

	file, err := GetFileByID("move-file")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if file.FolderID != "root" {
		t.Errorf("expected file in root, got %q", file.FolderID)
	}
}

func TestMoveFoldersToParent(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "parent-a", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "child-b", Name: "B", ParentID: sql.NullString{String: "parent-a", Valid: true}, OwnerID: "user-1"})

	if err := MoveFoldersToParent("parent-a", "root"); err != nil {
		t.Fatalf("MoveFoldersToParent failed: %v", err)
	}

	folder, err := GetFolderByID("child-b")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if !folder.ParentID.Valid || folder.ParentID.String != "root" {
		t.Errorf("expected parent 'root', got %v", folder.ParentID)
	}
}

func TestGetAllFilesInFolderRecursive(t *testing.T) {
	setupTestDB(t)

	// root -> folderA -> folderB
	InsertFolder(Folder{ID: "rec-a", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "rec-b", Name: "B", ParentID: sql.NullString{String: "rec-a", Valid: true}, OwnerID: "user-1"})

	// Files at each level
	InsertFile(File{ID: "rec-file-a", Name: "a.txt", FolderID: "rec-a", StoragePath: "/tmp/a", OwnerID: "user-1", UploadedDate: time.Now()})
	InsertFile(File{ID: "rec-file-b", Name: "b.txt", FolderID: "rec-b", StoragePath: "/tmp/b", OwnerID: "user-1", UploadedDate: time.Now()})

	files, folders, err := GetAllFilesInFolderRecursive("rec-a")
	if err != nil {
		t.Fatalf("GetAllFilesInFolderRecursive failed: %v", err)
	}
	if len(files) != 2 {
		t.Errorf("expected 2 files, got %d", len(files))
	}
	if len(folders) != 1 {
		t.Errorf("expected 1 subfolder, got %d", len(folders))
	}
}

func TestRenameFile(t *testing.T) {
	setupTestDB(t)

	InsertFile(File{ID: "rf-file", Name: "old.txt", FolderID: "root", StoragePath: "/tmp/rf", OwnerID: "user-1", UploadedDate: time.Now()})

	if err := RenameFile("rf-file", "new.txt", "user-1"); err != nil {
		t.Fatalf("RenameFile failed: %v", err)
	}
	file, err := GetFileByID("rf-file")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if file.Name != "new.txt" {
		t.Errorf("expected name 'new.txt', got %q", file.Name)
	}
}

func TestRenameFile_Forbidden(t *testing.T) {
	setupTestDB(t)

	InsertFile(File{ID: "rf-file2", Name: "old.txt", FolderID: "root", StoragePath: "/tmp/rf2", OwnerID: "user-1", UploadedDate: time.Now()})

	err := RenameFile("rf-file2", "new.txt", "user-2")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestRenameFolder(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "rf-folder", Name: "OldName", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	if err := RenameFolder("rf-folder", "NewName", "user-1"); err != nil {
		t.Fatalf("RenameFolder failed: %v", err)
	}
	folder, err := GetFolderByID("rf-folder")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if folder.Name != "NewName" {
		t.Errorf("expected name 'NewName', got %q", folder.Name)
	}
}

func TestRenameFolder_Forbidden(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "rf-folder2", Name: "OldName", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	err := RenameFolder("rf-folder2", "NewName", "user-2")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestMoveFile(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "mf-target", Name: "Target", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFile(File{ID: "mf-file", Name: "move.txt", FolderID: "root", StoragePath: "/tmp/mf", OwnerID: "user-1", UploadedDate: time.Now()})

	if err := MoveFile("mf-file", "mf-target", "user-1"); err != nil {
		t.Fatalf("MoveFile failed: %v", err)
	}
	file, err := GetFileByID("mf-file")
	if err != nil {
		t.Fatalf("GetFileByID failed: %v", err)
	}
	if file.FolderID != "mf-target" {
		t.Errorf("expected FolderID 'mf-target', got %q", file.FolderID)
	}
}

func TestMoveFile_Forbidden(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "mf-target2", Name: "Target", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFile(File{ID: "mf-file2", Name: "move.txt", FolderID: "root", StoragePath: "/tmp/mf2", OwnerID: "user-1", UploadedDate: time.Now()})

	err := MoveFile("mf-file2", "mf-target2", "user-2")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestMoveFolder(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "mv-a", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "mv-b", Name: "B", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	if err := MoveFolder("mv-a", "mv-b", "user-1"); err != nil {
		t.Fatalf("MoveFolder failed: %v", err)
	}
	folder, err := GetFolderByID("mv-a")
	if err != nil {
		t.Fatalf("GetFolderByID failed: %v", err)
	}
	if !folder.ParentID.Valid || folder.ParentID.String != "mv-b" {
		t.Errorf("expected parent 'mv-b', got %v", folder.ParentID)
	}
}

func TestMoveFolder_CyclicSelf(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "cyc-a", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	err := MoveFolder("cyc-a", "cyc-a", "user-1")
	if !errors.Is(err, ErrCyclicMove) {
		t.Errorf("expected ErrCyclicMove, got %v", err)
	}
}

func TestMoveFolder_CyclicDescendant(t *testing.T) {
	setupTestDB(t)

	// root -> cyc2-a -> cyc2-b -> cyc2-c
	InsertFolder(Folder{ID: "cyc2-a", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "cyc2-b", Name: "B", ParentID: sql.NullString{String: "cyc2-a", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "cyc2-c", Name: "C", ParentID: sql.NullString{String: "cyc2-b", Valid: true}, OwnerID: "user-1"})

	// Try to move A into C (C is a descendant of A)
	err := MoveFolder("cyc2-a", "cyc2-c", "user-1")
	if !errors.Is(err, ErrCyclicMove) {
		t.Errorf("expected ErrCyclicMove, got %v", err)
	}
}

func TestMoveFolder_Forbidden(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "mv-forbidden", Name: "A", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "mv-forbidden-tgt", Name: "B", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})

	err := MoveFolder("mv-forbidden", "mv-forbidden-tgt", "user-2")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestGetAllFoldersForUser(t *testing.T) {
	setupTestDB(t)

	InsertFolder(Folder{ID: "gaf-1", Name: "Alpha", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "gaf-2", Name: "Beta", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-1"})
	InsertFolder(Folder{ID: "gaf-3", Name: "Other", ParentID: sql.NullString{String: "root", Valid: true}, OwnerID: "user-2"})

	folders, err := GetAllFoldersForUser("user-1")
	if err != nil {
		t.Fatalf("GetAllFoldersForUser failed: %v", err)
	}
	if len(folders) != 2 {
		t.Errorf("expected 2 folders, got %d", len(folders))
	}
	for _, f := range folders {
		if f.OwnerID != "user-1" {
			t.Errorf("expected only user-1 folders, got owner %q", f.OwnerID)
		}
	}
}
