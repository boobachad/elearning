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

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/peterldowns/pgtestdb"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/boobachad/elearning/migrations"
)

var (
	baseOnce sync.Once
	baseCfg  pgtestdb.Config
	errBase  error
)

// embeddedMigrator adapts migrations.UpWithDB and migrations.Hash to pgtestdb.Migrator.
type embeddedMigrator struct{}

func (embeddedMigrator) Hash() (string, error) {
	return migrations.Hash()
}

func (embeddedMigrator) Migrate(ctx context.Context, db *sql.DB, _ pgtestdb.Config) error {
	return migrations.UpWithDB(ctx, db)
}

// NewPool provisions an isolated, migrated PostgreSQL 17 database cloned from a template
// via pgtestdb and returns a live pgxpool.Pool closed automatically when the test finishes.
func NewPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	cfg := newConfig(t)
	pool, err := pgxpool.New(t.Context(), cfg.URL())
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// newConfig provisions an isolated, migrated PostgreSQL 17 database cloned via pgtestdb.
func newConfig(t testing.TB) *pgtestdb.Config {
	t.Helper()
	conf := getBaseConfig(t)
	conf.ForceTerminateConnections = true
	return pgtestdb.Custom(t, conf, embeddedMigrator{})
}

func getBaseConfig(t testing.TB) pgtestdb.Config {
	t.Helper()
	baseOnce.Do(func() {
		if rawURL := os.Getenv("TEST_POSTGRES_ADMIN_URL"); rawURL != "" {
			baseCfg, errBase = parsePostgresURL(rawURL)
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
			errBase = fmt.Errorf("start pgtestdb postgres:17-alpine container: %w", err)
			return
		}
		// Keep container running for the lifetime of the test process; Ryuk cleans it up on exit.
		rawURL, err := ctr.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			errBase = fmt.Errorf("get postgres container connection string: %w", err)
			return
		}
		baseCfg, errBase = parsePostgresURL(rawURL)
	})
	if errBase != nil {
		t.Fatalf("initialize pgtestdb base postgres: %v", errBase)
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
