package pgtest

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/boobachad/elearning/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/peterldowns/pgtestdb"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

var (
	baseOnce sync.Once
	baseCfg  pgtestdb.Config
	baseErr  error
)

// embeddedMigrator adapts migrations.Up and migrations.Hash to pgtestdb.Migrator.
type embeddedMigrator struct{}

func (embeddedMigrator) Hash() (string, error) {
	return migrations.Hash()
}

func (embeddedMigrator) Migrate(ctx context.Context, _ *sql.DB, cfg pgtestdb.Config) error {
	return migrations.Up(ctx, cfg.URL())
}

// NewPool provisions an isolated, migrated PostgreSQL 17 database cloned from a template
// via pgtestdb and returns a live pgxpool.Pool closed automatically when the test finishes.
func NewPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	cfg := NewConfig(t)
	pool, err := pgxpool.New(context.Background(), cfg.URL())
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// NewConfig provisions an isolated, migrated PostgreSQL 17 database cloned via pgtestdb.
func NewConfig(t testing.TB) *pgtestdb.Config {
	t.Helper()
	conf := getBaseConfig(t)
	conf.ForceTerminateConnections = true
	return pgtestdb.Custom(t, conf, embeddedMigrator{})
}

func getBaseConfig(t testing.TB) pgtestdb.Config {
	t.Helper()
	baseOnce.Do(func() {
		if rawURL := os.Getenv("TEST_POSTGRES_ADMIN_URL"); rawURL != "" {
			baseCfg, baseErr = parsePostgresURL(rawURL)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		ctr, err := postgres.Run(
			ctx,
			"postgres:17-alpine",
			postgres.WithDatabase("postgres"),
			postgres.WithUsername("postgres"),
			postgres.WithPassword("postgres"),
			postgres.BasicWaitStrategies(),
		)
		if err != nil {
			baseErr = fmt.Errorf("start pgtestdb postgres:17-alpine container: %w", err)
			return
		}
		// Keep container running for the lifetime of the test process; Ryuk cleans it up on exit.
		rawURL, err := ctr.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			baseErr = fmt.Errorf("get postgres container connection string: %w", err)
			return
		}
		baseCfg, baseErr = parsePostgresURL(rawURL)
	})
	if baseErr != nil {
		t.Fatalf("initialize pgtestdb base postgres: %v", baseErr)
	}
	return baseCfg
}

func parsePostgresURL(raw string) (pgtestdb.Config, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return pgtestdb.Config{}, err
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		host = u.Host
		port = "5432"
	}
	password, ok := u.User.Password()
	if !ok {
		password = ""
	}
	dbName := "postgres"
	if len(u.Path) > 1 {
		dbName = u.Path[1:]
	}
	return pgtestdb.Config{
		DriverName: "pgx",
		Host:       host,
		Port:       port,
		User:       u.User.Username(),
		Password:   password,
		Database:   dbName,
		Options:    u.RawQuery,
	}, nil
}
