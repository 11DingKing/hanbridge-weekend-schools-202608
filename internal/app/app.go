package app

import (
	"context"
	"hanbridge/internal/audit"
	"hanbridge/internal/auth"
	"hanbridge/internal/booking"
	"hanbridge/internal/carecase"
	"hanbridge/internal/clock"
	"hanbridge/internal/config"
	"hanbridge/internal/enrollment"
	"hanbridge/internal/exchange"
	"hanbridge/internal/httpapi"
	"hanbridge/internal/idempotency"
	"hanbridge/internal/jobqueue"
	"hanbridge/internal/material"
	"hanbridge/internal/outbox"
	"hanbridge/internal/placement"
	"hanbridge/internal/platformdb"
	"hanbridge/internal/school"
	"hanbridge/internal/training"
	"hanbridge/internal/worker"
	"log/slog"
	"os"
	"time"
)

type App struct {
	Config    config.Config
	DB        *platformdb.DB
	Auth      *auth.Service
	School    *school.Service
	Bookings  *booking.Service
	Jobs      *jobqueue.Repository
	HTTP      *httpapi.Server
	Worker    *worker.Worker
	JobRunner *jobqueue.Runner
	Logger    *slog.Logger
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	level := slog.LevelInfo
	if cfg.LogLevel == "debug" {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	db, err := platformdb.Open(ctx, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	clk := clock.Real{}
	if err := auth.SeedUsers(ctx, db.SQL, clk.Now()); err != nil {
		db.Close()
		return nil, err
	}
	if err := school.Seed(ctx, db.SQL, clk.Now()); err != nil {
		db.Close()
		return nil, err
	}
	authService := auth.NewService(db.SQL, clk, cfg.SessionTTL)
	auditRepo := audit.NewRepository(db.SQL)
	idem := idempotency.NewRepository(db.SQL)
	_ = idem
	events := outbox.NewRepository(db.SQL)
	schoolRepo := school.NewRepository(db.SQL)
	schoolService := school.NewService(db.SQL, schoolRepo, auditRepo, events, clk)
	bookingRepo := booking.NewRepository(db.SQL)
	bookingService := booking.NewService(db.SQL, bookingRepo, auditRepo, events, clk)
	jobs := jobqueue.NewRepository(db.SQL)
	business := httpapi.BusinessServices{
		Enrollment: enrollment.NewService(db.SQL, enrollment.NewRepository(db.SQL), auditRepo, idem, events, clk),
		Material:   material.NewService(db.SQL, material.NewRepository(db.SQL), auditRepo, idem, events, clk),
		Exchange:   exchange.NewService(db.SQL, exchange.NewRepository(db.SQL), auditRepo, idem, events, clk),
		Placement:  placement.NewService(db.SQL, placement.NewRepository(db.SQL), auditRepo, idem, events, clk),
		CareCase:   carecase.NewService(db.SQL, carecase.NewRepository(db.SQL), auditRepo, idem, events, clk),
		Training:   training.NewService(db.SQL, training.NewRepository(db.SQL), auditRepo, idem, events, clk),
	}
	publisher := worker.NewLogPublisher(logger)
	background := worker.New(events, publisher, clk, cfg.WorkerPoll, cfg.WorkerAttempts, logger)
	jobRunner := jobqueue.NewRunner(jobs, jobqueue.NewDispatchHandler(logger), clk, "hanbridge-local", cfg.WorkerPoll, 30*time.Second, 4, logger)
	server := httpapi.New(db, authService, business, logger)
	return &App{Config: cfg, DB: db, Auth: authService, School: schoolService, Bookings: bookingService, Jobs: jobs, HTTP: server, Worker: background, JobRunner: jobRunner, Logger: logger}, nil
}
func (a *App) Close() error { return a.DB.Close() }
