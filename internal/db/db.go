package db

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/topi314/gomigrate"
	"github.com/topi314/gomigrate/drivers/postgres"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationLockID is the postgres advisory lock key held while migrating. It is an int64, since it doesn't fit an
// int on 32-bit builds like arm/v7.
const migrationLockID int64 = 7_237_427_041

type Config struct {
	Host     string `toml:"host"`
	Port     int    `toml:"port"`
	Username string `toml:"username"`
	Password string `toml:"password"`
	Database string `toml:"database"`
	SSLMode  string `toml:"ssl_mode"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n   Host: %s\n   Port: %d\n   Username: %s\n   Password: %s\n   Database: %s\n   SSLMode: %s",
		c.Host,
		c.Port,
		c.Username,
		strings.Repeat("*", len(c.Password)),
		c.Database,
		c.SSLMode,
	)
}

func (c Config) PostgresDataSourceName() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.Host,
		c.Port,
		c.Username,
		c.Password,
		c.Database,
		c.SSLMode,
	)
}

func New(cfg Config) (*DB, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	poolCfg, err := pgxpool.ParseConfig(cfg.PostgresDataSourceName())
	if err != nil {
		return nil, err
	}
	poolCfg.ConnConfig.Tracer = otelpgx.NewTracer()
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}
	if err = migrate(ctx, cfg.PostgresDataSourceName()); err != nil {
		pool.Close()
		return nil, err
	}

	return &DB{
		pool:    pool,
		Queries: dbsqlc.New(pool),
	}, nil
}

func migrate(ctx context.Context, dsn string) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	// The initial migration is one script with several statements.
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	sqlDB := stdlib.OpenDB(*cfg)
	defer sqlDB.Close()

	// The bot and the backend both migrate on start. The lock lets one migrate while the other waits,
	// since gomigrate doesn't lock by itself. It belongs to the connection, so everything runs on one.
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("failed to get migration connection: %w", err)
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("failed to lock migrations: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockID)
	}()

	if err = gomigrate.Migrate(ctx, conn, postgres.New, migrations,
		gomigrate.WithDirectory("migrations"),
		gomigrate.WithLogger(slog.Default()),
	); err != nil {
		return fmt.Errorf("failed to migrate database: %w", err)
	}
	return nil
}

// startLockID is the postgres advisory lock key held while a bot registers what all bots share, see WhileLocked.
const startLockID int64 = 7_237_427_042

// WhileLocked runs run while no other bot does, for what several bots starting at once would do twice.
func (d *DB) WhileLocked(ctx context.Context, run func() error) error {
	// The lock belongs to the connection.
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", startLockID); err != nil {
		return fmt.Errorf("failed to lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", startLockID)
	}()
	return run()
}

type DB struct {
	pool *pgxpool.Pool
	*dbsqlc.Queries
}

func (d *DB) Close() error {
	d.pool.Close()
	return nil
}
