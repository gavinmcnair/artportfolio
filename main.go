package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gavinmcnair/artportfolio/db"
	"github.com/gavinmcnair/artportfolio/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rs/zerolog"
)

//go:embed db/migrations/*.sql
var migrationsFS embed.FS

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func randomSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed")
	}
	return hex.EncodeToString(b)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func maxBodySize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ct := r.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "multipart/") {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	port := env("PORT", "8080")
	dataDir := env("DATA_DIR", "./data")
	sessionSecret := env("SESSION_SECRET", "")

	log := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr}).With().Timestamp().Logger()

	if sessionSecret == "" {
		sessionSecret = randomSecret()
		log.Warn().Msg("Generated random session secret (sessions won't persist across restarts)")
	}

	// Ensure upload directories exist
	if err := os.MkdirAll(filepath.Join(dataDir, "uploads", "thumbs"), 0755); err != nil {
		log.Fatal().Err(err).Msg("Failed to create upload directories")
	}

	// Open database and run migrations
	database, err := db.Open(dataDir)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to open database")
	}

	migrationsDir, err := fs.Sub(migrationsFS, "db/migrations")
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to access embedded migrations")
	}

	if err := db.Migrate(database, migrationsDir); err != nil {
		log.Fatal().Err(err).Msg("Failed to run migrations")
	}

	// Initialize handlers
	publicHandler := handlers.NewPublicHandler(database, "templates", log)
	adminHandler := handlers.NewAdminHandler(database, dataDir, log)
	authHandler := handlers.NewAuthHandler(database, sessionSecret, log)

	// Router
	r := chi.NewRouter()
	r.Use(securityHeaders)
	r.Use(maxBodySize)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// Public routes
	r.Get("/", publicHandler.Index)
	r.Get("/api/site", publicHandler.GetSite)
	r.Get("/api/categories", publicHandler.GetCategories)
	r.Get("/api/images", publicHandler.GetImages)

	// Static files
	staticDir := http.Dir("static")
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(staticDir)))

	// Upload files
	uploadsDir := http.Dir(filepath.Join(dataDir, "uploads"))
	r.Handle("/uploads/*", http.StripPrefix("/uploads/", http.FileServer(uploadsDir)))

	// Admin redirect
	r.Get("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/admin.html", http.StatusFound)
	})

	// Auth routes (not behind middleware)
	r.Post("/admin/login", authHandler.Login)
	r.Post("/admin/logout", authHandler.Logout)
	r.Post("/admin/setup", authHandler.SetupPassword)
	r.Get("/api/admin/session", authHandler.CheckSession)

	// Admin API (behind auth + CSRF middleware)
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.Use(authHandler.RequireCSRF)

		r.Put("/site", adminHandler.UpdateSite)

		r.Get("/categories", adminHandler.ListAllCategories)
		r.Post("/categories", adminHandler.CreateCategory)
		r.Put("/categories/{id}", adminHandler.UpdateCategory)
		r.Delete("/categories/{id}", adminHandler.DeleteCategory)
		r.Put("/categories/reorder", adminHandler.ReorderCategories)

		r.Get("/images", adminHandler.ListAllImages)
		r.Post("/images", adminHandler.UploadImage)
		r.Put("/images/{id}", adminHandler.UpdateImage)
		r.Delete("/images/{id}", adminHandler.DeleteImage)
		r.Put("/images/reorder", adminHandler.ReorderImages)

		r.Put("/password", authHandler.ChangePassword)
	})

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%s", port),
		Handler: r,
	}

	// Start server in a goroutine
	go func() {
		log.Info().Str("port", port).Msg("artportfolio starting")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal().Err(err).Msg("server failed")
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	log.Info().Str("signal", sig.String()).Msg("shutting down")

	// Give in-flight requests 10 seconds to complete
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Error().Err(err).Msg("forced shutdown")
	}

	if err := database.Close(); err != nil {
		log.Error().Err(err).Msg("database close failed")
	}
	log.Info().Msg("shutdown complete")
}
