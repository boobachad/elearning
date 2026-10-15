package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/boobachad/elearning/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	serviceName          = "elearning"
	readinessTimeout     = 2 * time.Second
	errCodeDBUnavailable = "DATABASE_UNAVAILABLE"
)

// Server implements StrictServerInterface over concrete PostgreSQL dependencies.
type Server struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	logger  *slog.Logger
}

// NewServer constructs an API strict-server handler.
func NewServer(pool *pgxpool.Pool, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		pool:    pool,
		queries: db.New(pool),
		logger:  logger,
	}
}

func (s *Server) GetHealth(_ context.Context, _ GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{
		Status:    HealthResponseStatusOk,
		Service:   serviceName,
		Timestamp: time.Now().UTC(),
	}, nil
}

func (s *Server) GetHealthLive(_ context.Context, _ GetHealthLiveRequestObject) (GetHealthLiveResponseObject, error) {
	return GetHealthLive200JSONResponse{
		Status:    HealthResponseStatusOk,
		Service:   serviceName,
		Timestamp: time.Now().UTC(),
	}, nil
}

func (s *Server) GetHealthReady(ctx context.Context, _ GetHealthReadyRequestObject) (GetHealthReadyResponseObject, error) {
	if err := s.checkDatabase(ctx); err != nil {
		s.logger.Error("readiness check failed", "error", err)
		return GetHealthReady503JSONResponse{
			Code:    errCodeDBUnavailable,
			Message: "Database readiness check failed",
		}, nil
	}
	return GetHealthReady200JSONResponse{
		Status:    Ready,
		Database:  ReadinessResponseDatabaseOk,
		Timestamp: time.Now().UTC(),
	}, nil
}

func (s *Server) GetAPIHealth(ctx context.Context, _ GetAPIHealthRequestObject) (GetAPIHealthResponseObject, error) {
	if err := s.checkDatabase(ctx); err != nil {
		s.logger.Error("api readiness check failed", "error", err)
		return GetAPIHealth503JSONResponse{
			Code:    errCodeDBUnavailable,
			Message: "Database readiness check failed",
		}, nil
	}
	return GetAPIHealth200JSONResponse{
		Status:    Ready,
		Database:  ReadinessResponseDatabaseOk,
		Timestamp: time.Now().UTC(),
	}, nil
}

func (s *Server) checkDatabase(ctx context.Context) error {
	if s.pool == nil {
		return errors.New("database pool is nil")
	}
	checkCtx, cancel := context.WithTimeout(ctx, readinessTimeout)
	defer cancel()

	if err := s.pool.Ping(checkCtx); err != nil {
		return err
	}
	val, err := s.queries.CheckReady(checkCtx)
	if err != nil {
		return err
	}
	if val != 1 {
		return errors.New("unexpected readiness check value")
	}
	return nil
}
