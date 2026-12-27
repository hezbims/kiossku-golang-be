// Package testutils provides shared integration-test infrastructure.
package testutils

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
)

const (
	postgresImage = "postgres:17"
	testDatabase  = "kiossku_test"
	testUser      = "postgres"
	testPassword  = "postgres"
)

var (
	startOnce    sync.Once
	container    *postgres.PostgresContainer
	containerDSN string
	startErr     error
	cleanupOnce  sync.Once
)

// Main runs a package's tests and terminates the shared test container when
// the package finishes. Integration-test packages using testutils should call
// os.Exit(testutils.Main(m)) from TestMain.
func Main(m *testing.M) int {
	code := m.Run()
	terminate()
	return code
}

// Postgres returns a database connection to the package's shared PostgreSQL
// container after truncating mutable application tables. The container is
// started lazily once per test binary and migrations are applied once.
func Postgres(t testing.TB) *database.DB {
	t.Helper()

	startContainer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := database.New(ctx, containerDSN)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Logf("close test database: %v", err)
		}
	})

	if err := resetDatabase(ctx, db); err != nil {
		t.Fatalf("reset test database: %v", err)
	}
	return db
}

func startContainer(t testing.TB) {
	t.Helper()
	startOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		ctr, err := postgres.Run(
			ctx,
			postgresImage,
			postgres.WithDatabase(testDatabase),
			postgres.WithUsername(testUser),
			postgres.WithPassword(testPassword),
			postgres.BasicWaitStrategies(),
		)
		if err != nil {
			startErr = fmt.Errorf("start postgres container: %w", err)
			return
		}
		container = ctr

		dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			startErr = fmt.Errorf("get postgres connection string: %w", err)
			return
		}
		containerDSN = dsn

		if err := prepareAuthSchema(ctx, dsn); err != nil {
			startErr = err
			return
		}
		if err := applyMigrations(ctx, dsn); err != nil {
			startErr = err
			return
		}
		if err := applySupabaseMigrations(ctx, dsn); err != nil {
			startErr = err
			return
		}
	})
	if startErr != nil {
		t.Fatalf("prepare test database: %v", startErr)
	}
}

func prepareAuthSchema(ctx context.Context, dsn string) error {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open postgres for auth fixture: %w", err)
	}
	defer sqlDB.Close()

	const authSchema = `
CREATE SCHEMA IF NOT EXISTS auth;
CREATE TABLE IF NOT EXISTS auth.users (
  id uuid PRIMARY KEY,
  email text,
  email_confirmed_at timestamptz,
  raw_user_meta_data jsonb NOT NULL DEFAULT '{}'::jsonb,
  raw_app_meta_data jsonb NOT NULL DEFAULT '{}'::jsonb,
  is_anonymous boolean NOT NULL DEFAULT false
);`

	if _, err := sqlDB.ExecContext(ctx, authSchema); err != nil {
		return fmt.Errorf("create auth.users fixture: %w", err)
	}
	return nil
}

func applyMigrations(ctx context.Context, dsn string) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	migrationsDir := filepath.Join(root, "migrations")
	cmd := exec.CommandContext(
		ctx,
		"atlas",
		"migrate",
		"apply",
		"--url",
		dsn,
		"--dir",
		"file://"+filepath.ToSlash(migrationsDir),
		// The minimal auth.users fixture intentionally exists before migrations
		// run so migrations guarded on the Supabase-managed auth schema execute.
		"--allow-dirty",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("atlas migrate apply: %w: %s", err, output)
	}
	return nil
}

// applySupabaseMigrations replays Supabase CLI migrations after Atlas
// migrations when the directory exists. Supabase migrations are plain SQL files
// applied in filename order on the same database.
func applySupabaseMigrations(ctx context.Context, dsn string) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "supabase", "migrations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read supabase migrations: %w", err)
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		files = append(files, entry.Name())
	}
	if len(files) == 0 {
		return nil
	}
	sort.Strings(files)

	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open postgres for supabase migrations: %w", err)
	}
	defer sqlDB.Close()

	for _, name := range files {
		migration, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("read supabase migration %s: %w", name, err)
		}
		if _, err := sqlDB.ExecContext(ctx, string(migration)); err != nil {
			return fmt.Errorf("apply supabase migration %s: %w", name, err)
		}
	}
	return nil
}

func repoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("locate repository root: runtime caller unavailable")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	if _, err := exec.LookPath("atlas"); err != nil {
		return "", fmt.Errorf("atlas CLI is required for integration tests: %w", err)
	}
	return root, nil
}

func resetDatabase(ctx context.Context, db *database.DB) error {
	const truncate = `
TRUNCATE TABLE
  product_facilities,
  product_images,
  products,
  idempotency_records,
  public.users,
  auth.users
RESTART IDENTITY CASCADE`
	if _, err := db.SQL.ExecContext(ctx, truncate); err != nil {
		return err
	}
	return nil
}

func terminate() {
	cleanupOnce.Do(func() {
		if container == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := container.Terminate(ctx); err != nil {
			fmt.Printf("terminate postgres container: %v\n", err)
		}
	})
}
