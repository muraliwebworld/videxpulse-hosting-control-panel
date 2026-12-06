package files

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const MaxEditableFileSize = 2 * 1024 * 1024 // 2 MB cap for browser code editor

type FileEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
}

type Manager struct {
	AllowedRoots []string
}

func NewManager(roots ...string) *Manager {
	if len(roots) == 0 {
		roots = []string{"/var/www", "/var/lib/vxpanel/stacks", "/etc/vxpanel"}
	}
	var cleaned []string
	for _, r := range roots {
		_ = os.MkdirAll(r, 0755)
		if resolved, err := filepath.EvalSymlinks(r); err == nil {
			cleaned = append(cleaned, resolved)
		} else {
			cleaned = append(cleaned, filepath.Clean(r))
		}
	}
	return &Manager{AllowedRoots: cleaned}
}

// resolveSafePath verifies the target path sits strictly inside one of AllowedRoots.
func (m *Manager) resolveSafePath(rawPath string, mustExist bool) (string, error) {
	if rawPath == "" {
		return "", fmt.Errorf("path is required")
	}
	cleanTarget := filepath.Clean(rawPath)

	var resolved string
	if mustExist {
		var err error
		resolved, err = filepath.EvalSymlinks(cleanTarget)
		if err != nil {
			return "", fmt.Errorf("path not found: %w", err)
		}
	} else {
		// For new files, resolve the parent directory first to defeat parent symlink escapes
		parentResolved, err := filepath.EvalSymlinks(filepath.Dir(cleanTarget))
		if err != nil {
			return "", fmt.Errorf("parent directory invalid: %w", err)
		}
		resolved = filepath.Join(parentResolved, filepath.Base(cleanTarget))
	}

	for _, root := range m.AllowedRoots {
		rel, err := filepath.Rel(root, resolved)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return resolved, nil
		}
	}

	return "", fmt.Errorf("access denied: path outside allowed VXPanel directories")
}

// HandleList lists directory contents (GET /api/v1/files/list?path=/var/www).
func (m *Manager) HandleList(w http.ResponseWriter, r *http.Request) {
	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = m.AllowedRoots[0]
	}

	safeDir, err := m.resolveSafePath(dirPath, true)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}

	entries, err := os.ReadDir(safeDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	var result []FileEntry
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		result = append(result, FileEntry{
			Name:    entry.Name(),
			Path:    filepath.Join(safeDir, entry.Name()),
			IsDir:   entry.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().UTC(),
		})
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].IsDir != result[j].IsDir {
			return result[i].IsDir
		}
		return result[i].Name < result[j].Name
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":     safeDir,
		"roots":   m.AllowedRoots,
		"entries": result,
	})
}

// HandleRead returns file contents for the browser editor (GET /api/v1/files/read?path=...).
func (m *Manager) HandleRead(w http.ResponseWriter, r *http.Request) {
	safeFile, err := m.resolveSafePath(r.URL.Query().Get("path"), true)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}

	info, err := os.Stat(safeFile)
	if err != nil || info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "target is not a readable file"})
		return
	}
	if info.Size() > MaxEditableFileSize {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file exceeds 2 MB editor limit"})
		return
	}

	data, err := os.ReadFile(safeFile)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":    safeFile,
		"size":    info.Size(),
		"content": string(data),
	})
}

// HandleWrite atomically saves edited file content (POST /api/v1/files/write).
func (m *Manager) HandleWrite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}

	safeFile, err := m.resolveSafePath(req.Path, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}

	tmpPath := safeFile + ".vxtmp"
	if err := os.WriteFile(tmpPath, []byte(req.Content), 0644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := os.Rename(tmpPath, safeFile); err != nil {
		_ = os.Remove(tmpPath)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "saved", "path": safeFile})
}

// HandleUpload streams multipart file uploads safely (POST /api/v1/files/upload).
func (m *Manager) HandleUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil { // 64 MB memory buffer
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart upload"})
		return
	}

	targetDir := r.FormValue("dir")
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing file field"})
		return
	}
	defer file.Close()

	safeDest, err := m.resolveSafePath(filepath.Join(targetDir, filepath.Base(header.Filename)), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}

	out, err := os.OpenFile(safeDest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer out.Close()

	written, err := io.Copy(out, file)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "uploaded",
		"path":   safeDest,
		"bytes":  written,
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
