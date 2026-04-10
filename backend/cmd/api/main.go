package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"taskflow/internal/config"
	"taskflow/internal/db"
	"taskflow/internal/handler"
	"taskflow/internal/middleware"
	"taskflow/internal/repository"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()

	pool, err := db.Connect(cfg.DatabaseURL)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	slog.Info("running database migrations")
	if err := db.RunMigrations(cfg.DatabaseURL); err != nil {
		slog.Error("migration failed", "error", err)
		os.Exit(1)
	}
	slog.Info("migrations complete")

	userRepo := repository.NewUserRepo(pool)
	projectRepo := repository.NewProjectRepo(pool)
	taskRepo := repository.NewTaskRepo(pool)

	if cfg.SeedOnStart {
		if err := seedDatabase(userRepo, projectRepo, taskRepo); err != nil {
			slog.Error("seed failed", "error", err)
		} else {
			slog.Info("seed data ready")
		}
	}

	authHandler := handler.NewAuthHandler(userRepo, cfg.JWTSecret)
	projectHandler := handler.NewProjectHandler(projectRepo, taskRepo)
	taskHandler := handler.NewTaskHandler(taskRepo, projectRepo)

	r := chi.NewRouter()
	r.Use(chimiddleware.RequestID)
	r.Use(chimiddleware.RealIP)
	r.Use(chimiddleware.Logger)
	r.Use(chimiddleware.Recoverer)

	r.Post("/auth/register", authHandler.Register)
	r.Post("/auth/login", authHandler.Login)

	r.Group(func(r chi.Router) {
		r.Use(middleware.Auth(cfg.JWTSecret))

		r.Get("/projects", projectHandler.List)
		r.Post("/projects", projectHandler.Create)
		r.Get("/projects/{id}", projectHandler.Get)
		r.Patch("/projects/{id}", projectHandler.Update)
		r.Delete("/projects/{id}", projectHandler.Delete)

		r.Get("/projects/{id}/tasks", taskHandler.List)
		r.Post("/projects/{id}/tasks", taskHandler.Create)
		r.Patch("/tasks/{id}", taskHandler.Update)
		r.Delete("/tasks/{id}", taskHandler.Delete)
	})

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("server started", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	<-quit

	slog.Info("shutting down gracefully")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("forced shutdown", "error", err)
	}
	slog.Info("server stopped")
}

// seedDatabase creates seed data only if no users exist (idempotent).
func seedDatabase(users *repository.UserRepo, projects *repository.ProjectRepo, tasks *repository.TaskRepo) error {
	ctx := context.Background()

	exists, err := users.ExistsByEmail(ctx, "alice@taskflow.dev")
	if err != nil || exists {
		return err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte("Password123!"), 12)
	if err != nil {
		return err
	}

	user, err := users.Create(ctx, "Alice Johnson", "alice@taskflow.dev", string(hashed))
	if err != nil {
		return err
	}

	project, err := projects.Create(ctx, "Website Redesign", "Q2 redesign project for the main marketing site", user.ID)
	if err != nil {
		return err
	}

	type seedTask struct {
		title, desc, status, priority string
		withAssignee                   bool
	}
	seedTasks := []seedTask{
		{"Design homepage mockup", "Create initial Figma mockups for the new homepage layout", "done", "high", true},
		{"Implement responsive navigation", "Build the new nav component with mobile hamburger menu", "in_progress", "high", true},
		{"Write integration tests for API", "Cover auth and project endpoints with integration tests", "todo", "medium", false},
	}

	for _, st := range seedTasks {
		var aid *uuid.UUID
		if st.withAssignee {
			id := user.ID
			aid = &id
		}
		_, _ = tasks.Create(ctx, project.ID, user.ID, st.title, st.desc, st.status, st.priority, aid, nil)
	}
	return nil
}
