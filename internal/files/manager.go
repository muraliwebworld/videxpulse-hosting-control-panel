package files

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const MaxEditableFileSize = 2 * 1024 * 1024 // 2 MB cap for browser code editor

type FileEntry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	IsDir     bool      `json:"is_dir"`
	Size      int64     `json:"size"`
	Mode      string    `json:"mode"`
	ModeOctal string    `json:"mode_octal"`
	ModTime   time.Time `json:"mod_time"`
}

type actorContextKey struct{}

// WithActor attaches the authenticated panel actor to the request context for file audit logging.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

// ActorFromContext extracts the authenticated panel actor from the request context.
func ActorFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(actorContextKey{}).(string); ok {
		return v
	}
	return ""
}

func (m *Manager) audit(r *http.Request, action, target, detail string) {
	if m.AuditFn != nil {
		m.AuditFn(ActorFromContext(r.Context()), action, target, detail)
	}
}

type Manager struct {
	AllowedRoots []string
	AuditFn      func(actor, action, target, detail string)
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
		// Reject pre-existing symlinks at the leaf path so O_CREATE|O_WRONLY cannot overwrite outside AllowedRoots.
		if lst, lErr := os.Lstat(resolved); lErr == nil && lst.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("access denied: target path is a symlink")
		}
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
			Name:      entry.Name(),
			Path:      filepath.Join(safeDir, entry.Name()),
			IsDir:     entry.IsDir(),
			Size:      info.Size(),
			Mode:      info.Mode().String(),
			ModeOctal: fmt.Sprintf("%04o", info.Mode().Perm()),
			ModTime:   info.ModTime().UTC(),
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
	m.audit(r, "files.write", safeFile, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved", "path": safeFile})
}

// HandleUpload streams multipart file uploads safely (POST /api/v1/files/upload).
func (m *Manager) HandleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20) // 512 MB max upload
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
	_ = out.Close()

	extractedCount := 0
	if strings.EqualFold(r.FormValue("extract"), "true") && strings.HasSuffix(strings.ToLower(safeDest), ".zip") {
		extractDir := strings.TrimSpace(r.FormValue("extract_dir"))
		if extractDir == "" {
			extractDir = targetDir
		}
		safeExtractDir, rErr := m.resolveSafePath(extractDir, false)
		if rErr != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "uploaded but extract path rejected: " + rErr.Error()})
			return
		}
		if err := os.MkdirAll(safeExtractDir, 0755); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "uploaded but failed to create extract folder: " + err.Error()})
			return
		}
		cnt, uErr := unzipArchive(safeDest, safeExtractDir)
		if uErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "uploaded but extract failed: " + uErr.Error()})
			return
		}
		extractedCount = cnt
	}

	m.audit(r, "files.upload", safeDest, fmt.Sprintf("%d bytes", written))
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "uploaded",
		"path":            safeDest,
		"bytes":           written,
		"extracted_files": extractedCount,
	})
}

func unzipArchive(zipPath, destDir string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir)
	resolvedDest, err := filepath.EvalSymlinks(cleanDest)
	if err != nil {
		resolvedDest = cleanDest
	}
	count := 0
	var totalBytes int64
	const maxExtractedFiles = 100000
	const maxExtractedTotalBytes = 4 << 30 // 4 GiB
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if count >= maxExtractedFiles {
			return count, fmt.Errorf("zip archive exceeds max entry limit (%d files)", maxExtractedFiles)
		}
		targetPath := filepath.Clean(filepath.Join(resolvedDest, f.Name))
		rel, rErr := filepath.Rel(resolvedDest, targetPath)
		if rErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return count, fmt.Errorf("illegal path in zip: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			count++ // Count directory entries to prevent inode-exhaustion zip bombs
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return count, err
			}
			continue
		}
		parentDir := filepath.Dir(targetPath)
		if err := os.MkdirAll(parentDir, 0755); err != nil {
			return count, err
		}
		if resolvedParent, pErr := filepath.EvalSymlinks(parentDir); pErr == nil {
			pRel, prErr := filepath.Rel(resolvedDest, resolvedParent)
			if prErr != nil || pRel == ".." || strings.HasPrefix(pRel, ".."+string(filepath.Separator)) {
				return count, fmt.Errorf("zip parent symlink escapes destination: %s", f.Name)
			}
		}
		rc, err := f.Open()
		if err != nil {
			return count, err
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0644
		}
		outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, perm)
		if err != nil {
			_ = rc.Close()
			return count, err
		}
		const maxExtractedFileBytes = 256 << 20
		n, copyErr := io.Copy(outFile, io.LimitReader(rc, maxExtractedFileBytes+1))
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return count, copyErr
		}
		if n > maxExtractedFileBytes {
			_ = os.Remove(targetPath)
			return count, fmt.Errorf("zip entry %s exceeds 256 MB safety limit", f.Name)
		}
		totalBytes += n
		if totalBytes > maxExtractedTotalBytes {
			_ = os.Remove(targetPath)
			return count, fmt.Errorf("zip archive exceeds 1 GiB total extraction limit")
		}
		count++
	}
	return count, nil
}

// HandleExtract unzips an existing .zip file into target_dir (POST /api/v1/files/extract).
func (m *Manager) HandleExtract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		TargetDir string `json:"target_dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "path is required"})
		return
	}
	safeZip, err := m.resolveSafePath(req.Path, true)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	targetDir := strings.TrimSpace(req.TargetDir)
	if targetDir == "" {
		targetDir = filepath.Dir(safeZip)
	}
	safeTarget, err := m.resolveSafePath(targetDir, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if err := os.MkdirAll(safeTarget, 0755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	count, err := unzipArchive(safeZip, safeTarget)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	m.audit(r, "files.extract", safeZip, safeTarget)
	writeJSON(w, http.StatusOK, map[string]any{"status": "extracted", "target_dir": safeTarget, "files": count})
}

// HandleCompress creates a .zip archive from selected files/folders (POST /api/v1/files/compress).
func (m *Manager) HandleCompress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths      []string `json:"paths"`
		Dir        string   `json:"dir"`
		OutputName string   `json:"output_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Paths) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "paths are required"})
		return
	}
	outName := strings.TrimSpace(filepath.Base(req.OutputName))
	if outName == "" || outName == "." {
		outName = "archive.zip"
	}
	if !strings.HasSuffix(strings.ToLower(outName), ".zip") {
		outName += ".zip"
	}
	dir := strings.TrimSpace(req.Dir)
	if dir == "" {
		dir = filepath.Dir(req.Paths[0])
	}
	safeOut, err := m.resolveSafePath(filepath.Join(dir, outName), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}

	zf, err := os.OpenFile(safeOut, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	zw := zip.NewWriter(zf)

	for _, rawP := range req.Paths {
		safeItem, pErr := m.resolveSafePath(rawP, true)
		if pErr != nil {
			_ = zw.Close()
			_ = zf.Close()
			writeJSON(w, http.StatusForbidden, map[string]string{"error": pErr.Error()})
			return
		}
		baseParent := filepath.Dir(safeItem)
		walkErr := filepath.Walk(safeItem, func(path string, info os.FileInfo, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil // Skip symlinks so files outside AllowedRoots can never be zipped
			}
			rel, rErr := filepath.Rel(baseParent, path)
			if rErr != nil {
				return rErr
			}
			rel = filepath.ToSlash(rel)
			if info.IsDir() {
				_, err := zw.Create(rel + "/")
				return err
			}
			hdr, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			hdr.Name = rel
			hdr.Method = zip.Deflate
			writer, err := zw.CreateHeader(hdr)
			if err != nil {
				return err
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(writer, f)
			_ = f.Close()
			return copyErr
		})
		if walkErr != nil {
			_ = zw.Close()
			_ = zf.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": walkErr.Error()})
			return
		}
	}

	_ = zw.Close()
	_ = zf.Close()
	m.audit(r, "files.compress", safeOut, fmt.Sprintf("%d items", len(req.Paths)))
	writeJSON(w, http.StatusOK, map[string]string{"status": "compressed", "path": safeOut, "name": filepath.Base(safeOut)})
}

// HandleDownload streams a file as an attachment (GET /api/v1/files/download?path=...).
func (m *Manager) HandleDownload(w http.ResponseWriter, r *http.Request) {
	safeFile, err := m.resolveSafePath(r.URL.Query().Get("path"), true)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	info, err := os.Stat(safeFile)
	if err != nil || info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot download directory directly; compress it first"})
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(safeFile)))
	m.audit(r, "files.download", safeFile, fmt.Sprintf("%d bytes", info.Size()))
	http.ServeFile(w, r, safeFile)
}

// HandleChmod updates Unix file/directory permissions (POST /api/v1/files/chmod).
func (m *Manager) HandleChmod(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		Mode      string `json:"mode"`
		Recursive bool   `json:"recursive"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" || req.Mode == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "path and octal mode (e.g. 0644) are required"})
		return
	}
	safeTarget, err := m.resolveSafePath(req.Path, true)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(req.Mode), 8, 32)
	if err != nil || parsed > 0777 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid octal permission mode (expected e.g. 0644 or 0755)"})
		return
	}
	perm := os.FileMode(parsed)
	if req.Recursive {
		if err := filepath.Walk(safeTarget, func(p string, info os.FileInfo, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil // Never chmod symlink targets outside AllowedRoots
			}
			return os.Chmod(p, perm)
		}); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	} else {
		if err := os.Chmod(safeTarget, perm); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	m.audit(r, "files.chmod", safeTarget, fmt.Sprintf("%04o recursive=%v", perm, req.Recursive))
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated", "path": safeTarget, "mode": fmt.Sprintf("%04o", perm)})
}

// HandleDelete removes one or more files or folders strictly inside AllowedRoots (POST /api/v1/files/delete).
func (m *Manager) HandleDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Paths) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least one path is required"})
		return
	}

	deleted := 0
	for _, rawPath := range req.Paths {
		safeTarget, err := m.resolveSafePath(rawPath, true)
		if err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		for _, root := range m.AllowedRoots {
			if filepath.Clean(safeTarget) == filepath.Clean(root) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "cannot delete root directory: " + root})
				return
			}
		}
		if err := os.RemoveAll(safeTarget); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to delete " + filepath.Base(safeTarget) + ": " + err.Error()})
			return
		}
		m.audit(r, "files.delete", safeTarget, "")
		deleted++
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "deleted": deleted})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
