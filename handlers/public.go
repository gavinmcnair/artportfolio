package handlers

import (
	"database/sql"
	"encoding/json"
	"html/template"
	"net/http"
	"path/filepath"

	"github.com/rs/zerolog"
)

type PublicHandler struct {
	db   *sql.DB
	tmpl *template.Template
	log  zerolog.Logger
}

func NewPublicHandler(db *sql.DB, templateDir string, log zerolog.Logger) *PublicHandler {
	tmplPath := filepath.Join(templateDir, "index.html")
	tmpl, err := template.ParseFiles(tmplPath)
	if err != nil {
		log.Fatal().Err(err).Str("path", tmplPath).Msg("failed to parse template")
	}
	return &PublicHandler{db: db, tmpl: tmpl, log: log}
}

type siteData struct {
	SiteTitle       string
	Tagline         string
	AboutHeading    string
	AboutText       string
	ContactHeading  string
	ContactText     string
	ContactEmail    string
	Theme           string
	HeroImage       string
	HeroTextVisible bool
}

func (h *PublicHandler) getSiteContent() (siteData, error) {
	rows, err := h.db.Query("SELECT key, value FROM site_content")
	if err != nil {
		return siteData{}, err
	}
	defer func() { _ = rows.Close() }()

	m := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return siteData{}, err
		}
		m[k] = v
	}
	if err := rows.Err(); err != nil {
		return siteData{}, err
	}

	theme := m["theme"]
	if theme == "" {
		theme = "warm-earth"
	}

	return siteData{
		SiteTitle:       m["site_title"],
		Tagline:         m["tagline"],
		AboutHeading:    m["about_heading"],
		AboutText:       m["about_text"],
		ContactHeading:  m["contact_heading"],
		ContactText:     m["contact_text"],
		ContactEmail:    m["contact_email"],
		Theme:           theme,
		HeroImage:       m["hero_image"],
		HeroTextVisible: m["hero_text_visible"] != "false",
	}, nil
}

func (h *PublicHandler) Index(w http.ResponseWriter, r *http.Request) {
	data, err := h.getSiteContent()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.Execute(w, data); err != nil {
		h.log.Error().Err(err).Msg("template execute failed")
	}
}

func (h *PublicHandler) GetSite(w http.ResponseWriter, r *http.Request) {
	data, err := h.getSiteContent()
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, data)
}

func (h *PublicHandler) GetCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.Query("SELECT id, name, slug, sort_order FROM categories WHERE hidden = 0 ORDER BY sort_order, id")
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
	}

	cats := []category{}
	for rows.Next() {
		var c category
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.SortOrder); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		cats = append(cats, c)
	}
	if err := rows.Err(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, cats)
}

func (h *PublicHandler) GetImages(w http.ResponseWriter, r *http.Request) {
	categorySlug := r.URL.Query().Get("category")

	type image struct {
		ID           int    `json:"id"`
		Title        string `json:"title"`
		Filename     string `json:"filename"`
		CategorySlug string `json:"category_slug"`
	}

	var rows *sql.Rows
	var err error

	if categorySlug != "" {
		rows, err = h.db.Query(`
			SELECT i.id, i.title, i.filename, c.slug
			FROM images i
			JOIN categories c ON c.id = i.category_id
			WHERE c.slug = ? AND c.hidden = 0 AND i.hidden = 0
			ORDER BY i.sort_order, i.id`, categorySlug)
	} else {
		rows, err = h.db.Query(`
			SELECT i.id, i.title, i.filename, c.slug
			FROM images i
			JOIN categories c ON c.id = i.category_id
			WHERE c.hidden = 0 AND i.hidden = 0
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
		if err := rows.Scan(&img.ID, &img.Title, &img.Filename, &img.CategorySlug); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		imgs = append(imgs, img)
	}
	if err := rows.Err(); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, imgs)
}

func jsonResponse(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		// Client likely disconnected; nothing more we can do
		_ = err
	}
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(map[string]string{"error": msg}); err != nil {
		_ = err
	}
}
