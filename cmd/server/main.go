package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httprate"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/config"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/database"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/handlers"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/jellyfin"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/middleware"
	"github.com/jellyfin-share/jellyfin-share-backend/internal/proxy"
)

func main() {
	cfg := config.Load()

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(cfg.LogLevel),
	})))

	if cfg.JellyfinAPIKey == "" {
		slog.Error("JFSHARE_JELLYFIN_API_KEY is required")
		os.Exit(1)
	}
	if cfg.BackendAPIKey == "" {
		slog.Error("JFSHARE_BACKEND_API_KEY is required")
		os.Exit(1)
	}

	db, err := database.New(cfg.DatabaseDSN)
	if err != nil {
		slog.Error("failed to connect to database", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.RunMigrationsFromPath("migrations"); err != nil {
		slog.Error("failed to run migrations", "err", err)
		os.Exit(1)
	}

	jf := jellyfin.NewClient(cfg.JellyfinBaseURL, cfg.JellyfinAPIKey)
	if err := jf.VerifyConnection(context.Background()); err != nil {
		slog.Warn("could not verify jellyfin connection", "err", err)
	} else {
		slog.Info("connected to jellyfin", "url", cfg.JellyfinBaseURL)
	}

	if err := jf.FetchAndSetUserID(context.Background()); err != nil {
		slog.Error("failed to fetch jellyfin user", "err", err)
		os.Exit(1)
	}

	// Initialize session manager
	sessionManager := middleware.NewShareSessionManager(cfg.BackendAPIKey)

	// Jellyfin session reporting: mirrors share viewers into Jellyfin's
	// session list so the dashboard and tools like Tracearr see them.
	var reporter *jellyfin.Reporter
	if cfg.ReportSessions {
		reporter = jellyfin.NewReporter(jf, jellyfin.ReporterConfig{
			Username:        cfg.JellyfinUsername,
			Password:        cfg.JellyfinPassword,
			ForwardViewerIP: cfg.ForwardViewerIP,
			IdleStop:        cfg.SessionIdleStop,
		})
		identity := "api key (no user)"
		if cfg.JellyfinUsername != "" {
			identity = "user " + cfg.JellyfinUsername
		}
		slog.Info("jellyfin session reporting enabled", "as", identity, "idleStop", cfg.SessionIdleStop.String(), "forwardViewerIP", cfg.ForwardViewerIP)
	} else {
		slog.Info("jellyfin session reporting disabled")
	}

	// Initialize handlers
	adminHandler := handlers.NewAdminHandler(db, jf, cfg, sessionManager, reporter)
	publicHandler := handlers.NewPublicHandler(db, jf, cfg, sessionManager, reporter)
	streamProxy := proxy.NewStreamProxy(db, jf, cfg, reporter)

	// Create router
	r := chi.NewRouter()

	// Global middleware
	r.Use(chimiddleware.Logger)
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(middleware.ClientIPMiddleware)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Backend-Key"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	// Admin API (requires backend API key)
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(middleware.AdminAuth(cfg.BackendAPIKey))

		r.Post("/shares", adminHandler.CreateShare)
		r.Get("/shares", adminHandler.ListShares)
		r.Get("/shares/{id}", adminHandler.GetShare)
		r.Post("/shares/{id}/revoke", adminHandler.RevokeShare)
		r.Patch("/shares/{id}", adminHandler.UpdateShare)
		r.Post("/shares/{id}/prolong", adminHandler.ProlongShare)
		r.Get("/shares/{id}/analytics", adminHandler.GetShareAnalytics)
		r.Get("/prolongation-requests", adminHandler.ListProlongationRequests)
		r.Post("/prolongation-requests/{id}/apply", adminHandler.ApplyProlongationRequest)
		r.Delete("/prolongation-requests/{id}", adminHandler.DeclineProlongationRequest)
		r.Get("/stats", adminHandler.GetStats)
	})

	// Public API
	mountPublicRoutes(r, cfg, publicRoutes{
		GetShareInfo:         publicHandler.GetShareInfo,
		RequestProlongation:  publicHandler.RequestProlongation,
		ValidatePassword:     publicHandler.ValidatePassword,
		StartPlayback:        publicHandler.StartPlayback,
		GetShareEpisodes:     publicHandler.GetShareEpisodes,
		StartEpisodePlayback: publicHandler.StartEpisodePlayback,
		ServeImage:           streamProxy.ServeImage,
		Heartbeat:            publicHandler.Heartbeat,
		FinishPlayback:       publicHandler.FinishPlayback,
		ServeStream:          streamProxy.ServeStream,
	})

	// Serve static frontend
	r.Get("/s/{token}", serveIndex)
	r.Get("/s/{token}/*", serveIndex)

	// Admin UI
	r.Get("/admin", serveIndex)
	r.Get("/admin/*", serveIndex)

	// Serve static assets from filesystem
	r.Handle("/assets/*", http.StripPrefix("/assets/", http.FileServer(http.Dir("web/dist/assets"))))

	// Start background cleanup task
	go startCleanupTask(db, cfg)

	// Sweep idle sessions out of Jellyfin's session list
	reporterCtx, stopReporter := context.WithCancel(context.Background())
	defer stopReporter()
	go reporter.Run(reporterCtx)

	// Create server
	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 0, // No timeout for streaming
		IdleTimeout:  120 * time.Second,
	}

	// Graceful shutdown
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan

		slog.Info("shutting down server")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Tell Jellyfin the viewers are gone; they re-register on the first
		// heartbeat or segment fetch after restart.
		stopReporter()
		reporter.StopAll(5 * time.Second)

		if err := server.Shutdown(ctx); err != nil {
			slog.Error("server shutdown error", "err", err)
		}
	}()

	slog.Info("server starting", "port", cfg.Port, "publicURL", cfg.PublicBaseURL)

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		slog.Error("server error", "err", err)
		os.Exit(1)
	}

	slog.Info("server stopped")
}

// publicRoutes holds the handlers mounted under /api/public. Kept as plain
// handler funcs so the route layout (and its rate limiting) can be tested
// without a database.
type publicRoutes struct {
	GetShareInfo         http.HandlerFunc
	RequestProlongation  http.HandlerFunc
	ValidatePassword     http.HandlerFunc
	StartPlayback        http.HandlerFunc
	GetShareEpisodes     http.HandlerFunc
	StartEpisodePlayback http.HandlerFunc
	ServeImage           http.HandlerFunc
	Heartbeat            http.HandlerFunc
	FinishPlayback       http.HandlerFunc
	ServeStream          http.HandlerFunc
}

func mountPublicRoutes(r chi.Router, cfg *config.Config, h publicRoutes) {
	r.Route("/api/public", func(r chi.Router) {
		// Share-token endpoints are guessable and cheap to abuse, so they are
		// rate limited per client IP.
		r.Group(func(r chi.Router) {
			r.Use(httprate.LimitByIP(cfg.RateLimitRequests, cfg.RateLimitWindow))

			r.Get("/shares/{token}", h.GetShareInfo)
			r.Post("/shares/{token}/prolongation-request", h.RequestProlongation)
			r.Post("/shares/{token}/password", h.ValidatePassword)
			r.Post("/shares/{token}/play", h.StartPlayback)
			r.Get("/shares/{token}/episodes", h.GetShareEpisodes)
			r.Post("/shares/{token}/episodes/{episodeId}/play", h.StartEpisodePlayback)

			// Image proxy
			r.Get("/images/{token}/{type}", h.ServeImage)
		})

		// Session endpoints are keyed by an unguessable session UUID and are
		// NOT rate limited: an HLS player fetches a burst of segments after a
		// seek or on startup (easily 20+ requests per second), which blew
		// through the per-IP budget and returned 429s mid-playback. Heartbeats
		// share the viewer's IP with those segment fetches, so they must be
		// exempt too or the session times out while the player is busy.
		r.Post("/sessions/{sessionId}/heartbeat", h.Heartbeat)
		r.Post("/sessions/{sessionId}/finish", h.FinishPlayback)
		r.Get("/stream/{sessionId}/*", h.ServeStream)
	})
}

func parseLogLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func serveIndex(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "web/dist/index.html")
}

func startCleanupTask(db *database.DB, cfg *config.Config) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		ctx := context.Background()

		deleted, err := db.CleanupOldSessions(ctx, 7*24*time.Hour)
		if err != nil {
			slog.Error("failed to cleanup old sessions", "err", err)
		} else if deleted > 0 {
			slog.Info("cleaned up old sessions", "count", deleted)
		}
	}
}
