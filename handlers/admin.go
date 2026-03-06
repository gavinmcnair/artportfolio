package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gavinmcnair/artportfolio/imaging"
	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
)

type AdminHandler struct {
	db      *sql.DB
	dataDir string
	log     zerolog.Logger
}

func NewAdminHandler(db *sql.DB, dataDir string, log zerolog.Logger) *AdminHandler {
	return &AdminHandler{db: db, dataDir: dataDir, log: log}
}

// validateLength checks a string field against a max length and returns an error message if exceeded.
func validateLength(field, value string, max int) string {
	if len(value) > max {
		return fmt.Sprintf("%s must be at most %d characters", field, max)
	}
	return ""
}

func (h *AdminHandler) UpdateSite(w http.ResponseWriter, r *http.Request) {
	var updates map[string]string
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	validKeys := map[string]bool{
		"site_title": true, "tagline": true,
		"about_heading": true, "about_text": true,
		"contact_heading": true, "contact_text": true,
		"contact_email": true, "theme": true,
		"hero_image": true, "hero_text_visible": true,
	}

	textFields := map[string]bool{"about_text": true, "contact_text": true}

	for k, v := range updates {
		if !validKeys[k] {
			continue
		}
		if textFields[k] {
			if msg := validateLength(k, v, 5000); msg != "" {
				jsonError(w, msg, http.StatusBadRequest)
				return
			}
		} else {
			if msg := validateLength(k, v, 128); msg != "" {
				jsonError(w, msg, http.StatusBadRequest)
				return
			}
		}
	}

	tx, err := h.db.Begin()
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback() }()

	for k, v := range updates {
		if !validKeys[k] {
			continue
		}
		if _, err := tx.Exec("UPDATE site_content SET value = ? WHERE key = ?", v, k); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.log.Info().Msg("site content updated")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AdminHandler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.Slug == "" {
		jsonError(w, "name and slug required", http.StatusBadRequest)
		return
	}

	if msg := validateLength("name", req.Name, 128); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}
	if msg := validateLength("slug", req.Slug, 128); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}

	var maxOrder int
	if err := h.db.QueryRow("SELECT COALESCE(MAX(sort_order), 0) FROM categories").Scan(&maxOrder); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	result, err := h.db.Exec(
		"INSERT INTO categories (name, slug, sort_order) VALUES (?, ?, ?)",
		req.Name, req.Slug, maxOrder+1,
	)
	if err != nil {
		jsonError(w, "slug already exists or invalid data", http.StatusBadRequest)
		return
	}

	id, _ := result.LastInsertId()
	h.log.Info().Str("name", req.Name).Str("slug", req.Slug).Msg("category created")
	jsonResponse(w, map[string]interface{}{
		"id": id, "name": req.Name, "slug": req.Slug, "sort_order": maxOrder + 1,
	})
}

func (h *AdminHandler) UpdateCategory(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		jsonError(w, "invalid id", http.StatusBadRequest)
		return
	}

	var req struct {
		Name   string `json:"name"`
		Slug   string `json:"slug"`
		Hidden *bool  `json:"hidden,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.Slug == "" {
		jsonError(w, "name and slug required", http.StatusBadRequest)
		return
	}

	if msg := validateLength("name", req.Name, 128); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}
	if msg := validateLength("slug", req.Slug, 128); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}

	if req.Hidden != nil {
		hidden := 0
		if *req.Hidden {
			hidden = 1
		}
		if _, err := h.db.Exec(
			"UPDATE categories SET name = ?, slug = ?, hidden = ? WHERE id = ?",
			req.Name, req.Slug, hidden, id,
		); err != nil {
			jsonError(w, "update failed", http.StatusInternalServerError)
			return
		}
	} else {
		if _, err := h.db.Exec(
			"UPDATE categories SET name = ?, slug = ? WHERE id = ?",
			req.Name, req.Slug, id,
		); err != nil {
			jsonError(w, "update failed", http.StatusInternalServerError)
			return
		}
	}

	h.log.Info().Int("id", id).Str("name", req.Name).Msg("category updated")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AdminHandler) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		jsonError(w, "invalid id", http.StatusBadRequest)
		return
	}

	var count int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM images WHERE category_id = ?", id).Scan(&count); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	if count > 0 {
		jsonError(w, "cannot delete category with images", http.StatusConflict)
		return
	}

	if _, err := h.db.Exec("DELETE FROM categories WHERE id = ?", id); err != nil {
		jsonError(w, "delete failed", http.StatusInternalServerError)
		return
	}

	h.log.Info().Int("id", id).Msg("category deleted")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AdminHandler) ReorderCategories(w http.ResponseWriter, r *http.Request) {
	var items []struct {
		ID        int `json:"id"`
		SortOrder int `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	tx, err := h.db.Begin()
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback() }()

	for _, item := range items {
		if _, err := tx.Exec("UPDATE categories SET sort_order = ? WHERE id = ?", item.SortOrder, item.ID); err != nil {
			jsonError(w, "reorder failed", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, map[string]bool{"ok": true})
}

var nonAlphanumeric = regexp.MustCompile(`[^a-z0-9.\-]`)
var multiDash = regexp.MustCompile(`-+`)

func sanitizeFilename(name string) string {
	name = strings.ToLower(name)
	name = strings.ReplaceAll(name, " ", "-")
	name = nonAlphanumeric.ReplaceAllString(name, "")
	name = multiDash.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-")
	if name == "" || name == "." {
		name = fmt.Sprintf("upload-%d", time.Now().UnixNano())
	}
	return name
}

func (h *AdminHandler) deduplicateFilename(filename string) string {
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	candidate := filename
	counter := 1

	for {
		uploadPath := filepath.Join(h.dataDir, "uploads", candidate)
		if _, err := os.Stat(uploadPath); os.IsNotExist(err) {
			return candidate
		}
		counter++
		candidate = fmt.Sprintf("%s-%d%s", base, counter, ext)
	}
}

var allowedImageTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
}

func (h *AdminHandler) UploadImage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		jsonError(w, "file too large (max 10MB)", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		jsonError(w, "file required", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()

	// Magic byte validation
	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		jsonError(w, "failed to read file", http.StatusBadRequest)
		return
	}

	contentType := http.DetectContentType(buf[:n])
	if !allowedImageTypes[contentType] {
		jsonError(w, "file must be a JPEG, PNG, GIF, or WebP image", http.StatusBadRequest)
		return
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	title := r.FormValue("title")
	categoryIDStr := r.FormValue("category_id")
	if title == "" || categoryIDStr == "" {
		jsonError(w, "title and category_id required", http.StatusBadRequest)
		return
	}

	if msg := validateLength("title", title, 128); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}

	categoryID, err := strconv.Atoi(categoryIDStr)
	if err != nil {
		jsonError(w, "invalid category_id", http.StatusBadRequest)
		return
	}

	// Verify category exists
	var catExists int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM categories WHERE id = ?", categoryID).Scan(&catExists); err != nil || catExists == 0 {
		jsonError(w, "category not found", http.StatusBadRequest)
		return
	}

	filename := sanitizeFilename(header.Filename)
	filename = h.deduplicateFilename(filename)

	uploadsDir := filepath.Join(h.dataDir, "uploads")
	thumbsDir := filepath.Join(h.dataDir, "uploads", "thumbs")
	_ = os.MkdirAll(uploadsDir, 0755)
	_ = os.MkdirAll(thumbsDir, 0755)

	destPath := filepath.Join(uploadsDir, filename)
	dest, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, os.ErrExist) {
		// Race with another request — re-deduplicate and retry once
		filename = h.deduplicateFilename(filename)
		destPath = filepath.Join(uploadsDir, filename)
		dest, err = os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	}
	if err != nil {
		jsonError(w, "save failed", http.StatusInternalServerError)
		return
	}
	defer func() {
		if err := dest.Close(); err != nil {
			h.log.Warn().Err(err).Str("path", destPath).Msg("deferred close failed")
		}
	}()

	if _, err := io.Copy(dest, file); err != nil {
		jsonError(w, "save failed", http.StatusInternalServerError)
		return
	}
	if err := dest.Close(); err != nil {
		h.log.Error().Err(err).Str("path", destPath).Msg("close after write failed")
		jsonError(w, "save failed", http.StatusInternalServerError)
		return
	}

	if err := imaging.GenerateThumbnail(destPath, thumbsDir, 600); err != nil {
		if rerr := os.Remove(destPath); rerr != nil {
			h.log.Warn().Err(rerr).Str("path", destPath).Msg("cleanup failed")
		}
		jsonError(w, "thumbnail generation failed", http.StatusInternalServerError)
		return
	}

	var maxOrder int
	if err := h.db.QueryRow("SELECT COALESCE(MAX(sort_order), 0) FROM images WHERE category_id = ?", categoryID).Scan(&maxOrder); err != nil {
		if rerr := os.Remove(destPath); rerr != nil {
			h.log.Warn().Err(rerr).Str("path", destPath).Msg("cleanup failed")
		}
		if rerr := os.Remove(filepath.Join(thumbsDir, filename)); rerr != nil {
			h.log.Warn().Err(rerr).Str("file", filename).Msg("thumb cleanup failed")
		}
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	result, err := h.db.Exec(
		"INSERT INTO images (category_id, title, filename, sort_order) VALUES (?, ?, ?, ?)",
		categoryID, title, filename, maxOrder+1,
	)
	if err != nil {
		if rerr := os.Remove(destPath); rerr != nil {
			h.log.Warn().Err(rerr).Str("path", destPath).Msg("cleanup failed")
		}
		if rerr := os.Remove(filepath.Join(thumbsDir, filename)); rerr != nil {
			h.log.Warn().Err(rerr).Str("file", filename).Msg("thumb cleanup failed")
		}
		jsonError(w, "database insert failed", http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()
	h.log.Info().Int64("id", id).Str("filename", filename).Msg("image uploaded")
	jsonResponse(w, map[string]interface{}{
		"id": id, "title": title, "filename": filename, "category_id": categoryID,
	})
}

func (h *AdminHandler) UpdateImage(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		jsonError(w, "invalid id", http.StatusBadRequest)
		return
	}

	var req struct {
		Title      string `json:"title"`
		CategoryID int    `json:"category_id"`
		SortOrder  int    `json:"sort_order"`
		Hidden     *bool  `json:"hidden,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if msg := validateLength("title", req.Title, 128); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}

	if req.Hidden != nil {
		hidden := 0
		if *req.Hidden {
			hidden = 1
		}
		if _, err := h.db.Exec(
			"UPDATE images SET title = ?, category_id = ?, sort_order = ?, hidden = ? WHERE id = ?",
			req.Title, req.CategoryID, req.SortOrder, hidden, id,
		); err != nil {
			jsonError(w, "update failed", http.StatusInternalServerError)
			return
		}
	} else {
		if _, err := h.db.Exec(
			"UPDATE images SET title = ?, category_id = ?, sort_order = ? WHERE id = ?",
			req.Title, req.CategoryID, req.SortOrder, id,
		); err != nil {
			jsonError(w, "update failed", http.StatusInternalServerError)
			return
		}
	}

	h.log.Info().Int("id", id).Str("title", req.Title).Msg("image updated")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AdminHandler) DeleteImage(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		jsonError(w, "invalid id", http.StatusBadRequest)
		return
	}

	var filename string
	err = h.db.QueryRow("SELECT filename FROM images WHERE id = ?", id).Scan(&filename)
	if err != nil {
		jsonError(w, "image not found", http.StatusNotFound)
		return
	}

	if _, err := h.db.Exec("DELETE FROM images WHERE id = ?", id); err != nil {
		jsonError(w, "delete failed", http.StatusInternalServerError)
		return
	}

	if err := os.Remove(filepath.Join(h.dataDir, "uploads", filename)); err != nil {
		h.log.Warn().Err(err).Str("filename", filename).Msg("failed to remove image file")
	}
	if err := os.Remove(filepath.Join(h.dataDir, "uploads", "thumbs", filename)); err != nil {
		h.log.Warn().Err(err).Str("filename", filename).Msg("failed to remove thumbnail")
	}

	h.log.Info().Int("id", id).Str("filename", filename).Msg("image deleted")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AdminHandler) ReorderImages(w http.ResponseWriter, r *http.Request) {
	var items []struct {
		ID        int `json:"id"`
		SortOrder int `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	tx, err := h.db.Begin()
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback() }()

	for _, item := range items {
		if _, err := tx.Exec("UPDATE images SET sort_order = ? WHERE id = ?", item.SortOrder, item.ID); err != nil {
			jsonError(w, "reorder failed", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AdminHandler) ListAllCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.Query("SELECT id, name, slug, sort_order, hidden FROM categories ORDER BY sort_order, id")
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = rows.Close() }()

	type category struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		Slug      string `json:"slug"`
		SortOrder int    `json:"sort_order"`
		Hidden    bool   `json:"hidden"`
	}

	cats := []category{}
	for rows.Next() {
		var c category
		var hidden int
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.SortOrder, &hidden); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		c.Hidden = hidden != 0
		cats = append(cats, c)
	}
	if err := rows.Err(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, cats)
}

func (h *AdminHandler) ListAllImages(w http.ResponseWriter, r *http.Request) {
	categorySlug := r.URL.Query().Get("category")

	type image struct {
		ID           int    `json:"id"`
		Title        string `json:"title"`
		Filename     string `json:"filename"`
		CategoryID   int    `json:"category_id"`
		CategorySlug string `json:"category_slug"`
		Hidden       bool   `json:"hidden"`
	}

	var rows *sql.Rows
	var err error

	if categorySlug != "" {
		rows, err = h.db.Query(`
			SELECT i.id, i.title, i.filename, i.category_id, c.slug, i.hidden
			FROM images i
			JOIN categories c ON c.id = i.category_id
			WHERE c.slug = ?
			ORDER BY i.sort_order, i.id`, categorySlug)
	} else {
		rows, err = h.db.Query(`
			SELECT i.id, i.title, i.filename, i.category_id, c.slug, i.hidden
			FROM images i
			JOIN categories c ON c.id = i.category_id
			ORDER BY i.sort_order, i.id`)
	}

	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = rows.Close() }()

	imgs := []image{}
	for rows.Next() {
		var img image
		var hidden int
		if err := rows.Scan(&img.ID, &img.Title, &img.Filename, &img.CategoryID, &img.CategorySlug, &hidden); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		img.Hidden = hidden != 0
		imgs = append(imgs, img)
	}
	if err := rows.Err(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, imgs)
}
