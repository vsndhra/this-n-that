package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"ledger/internal/categorizer"
	"ledger/internal/db"
	"ledger/internal/parser"
)

// Server holds HTTP dependencies.
type Server struct {
	store       db.Store
	parser      *parser.Registry
	categorizer *categorizer.Service
	logger      *slog.Logger
}

// NewServer constructs an API Server.
func NewServer(store db.Store, p *parser.Registry, cat *categorizer.Service, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		store:       store,
		parser:      p,
		categorizer: cat,
		logger:      logger,
	}
}

// Router configures all chi routes and middlewares.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)
	r.Use(middleware.Timeout(60 * time.Second))

	r.Get("/health", s.handleHealth)
	r.Get("/categories", s.handleListCategories)

	r.Post("/statements", s.handleUploadStatement)
	r.Get("/transactions", s.handleListTransactions)
	r.Patch("/transactions/{id}", s.handlePatchTransaction)
	r.Get("/analytics/summary", s.handleMonthlySummary)
	r.Get("/analytics/trends", s.handleTrends)

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
