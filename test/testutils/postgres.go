// Package testutils provides shared integration-test infrastructure.
package testutils

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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
	startOnce        sync.Once
	container        *postgres.PostgresContainer
	containerDSN     string
	startErr         error
	baseDatabaseOnce sync.Once
	baseDatabaseErr  error
	migrationDBSeq   atomic.Uint64
	cleanupOnce      sync.Once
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

	ensureContainer(t)
	ensureBaseDatabase(t)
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

func ensureContainer(t testing.TB) {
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
	})
	if startErr != nil {
		t.Fatalf("prepare test database: %v", startErr)
	}
}

// ensureBaseDatabase prepares the shared database used by Postgres. It is
// applied lazily so migration tests can start from an empty database without
// forcing a full-chain replay first.
func ensureBaseDatabase(t testing.TB) {
	t.Helper()
	baseDatabaseOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		if err := prepareAuthSchema(ctx, containerDSN); err != nil {
			baseDatabaseErr = err
			return
		}
		if err := applyMigrations(ctx, containerDSN, ""); err != nil {
			baseDatabaseErr = err
			return
		}
		if err := applySupabaseMigrations(ctx, containerDSN, ""); err != nil {
			baseDatabaseErr = err
			return
		}
	})
	if baseDatabaseErr != nil {
		t.Fatalf("prepare test database: %v", baseDatabaseErr)
	}
}

// MigrationTestDB is an isolated database provisioned for a migration test. It
// has the minimal auth.users fixture but no migrations applied.
type MigrationTestDB struct {
	*database.DB
	dsn string
}

// MigrationDB creates a fresh, isolated database on the shared PostgreSQL
// container. The minimal Supabase auth fixture (auth.users) is created, but no
// Atlas or Supabase migrations are applied. The database is dropped when the
// test finishes. Use ApplyMigrations / ApplySupabaseMigrations to move it to
// the state required by the test.
func MigrationDB(t testing.TB) *MigrationTestDB {
	t.Helper()
	ensureContainer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	name := fmt.Sprintf("kiossku_migration_%d_%d", os.Getpid(), migrationDBSeq.Add(1))
	admin, err := sql.Open("pgx", containerDSN)
	if err != nil {
		t.Fatalf("open admin database: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		admin.Close()
		t.Fatalf("create migration database %s: %v", name, err)
	}
	if err := admin.Close(); err != nil {
		t.Fatalf("close admin database: %v", err)
	}

	// Registered before the database connection cleanup so the connection is
	// closed before the database is dropped (t.Cleanup runs last-in-first-out).
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := sql.Open("pgx", containerDSN)
		if err != nil {
			t.Logf("open admin database for cleanup: %v", err)
			return
		}
		defer admin.Close()
		if _, err := admin.ExecContext(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`); err != nil {
			t.Logf("drop migration database %s: %v", name, err)
		}
	})

	dsn, err := databaseDSN(containerDSN, name)
	if err != nil {
		t.Fatalf("build migration database DSN: %v", err)
	}

	if err := prepareAuthSchema(ctx, dsn); err != nil {
		t.Fatalf("prepare auth schema: %v", err)
	}

	db, err := database.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open migration database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Logf("close migration database: %v", err)
		}
	})

	return &MigrationTestDB{DB: db, dsn: dsn}
}

// ApplyMigrations applies Atlas migrations from migrations/ through version
// (inclusive). An empty version applies every pending migration.
func (db *MigrationTestDB) ApplyMigrations(t testing.TB, version string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := applyMigrations(ctx, db.dsn, version); err != nil {
		t.Fatalf("apply migrations through %q: %v", version, err)
	}
}

// ApplySupabaseMigrations applies supabase/migrations/*.sql files in filename
// order through filename (inclusive). An empty filename applies every file.
func (db *MigrationTestDB) ApplySupabaseMigrations(t testing.TB, filename string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := applySupabaseMigrations(ctx, db.dsn, filename); err != nil {
		t.Fatalf("apply supabase migrations through %q: %v", filename, err)
	}
}

func databaseDSN(baseDSN, database string) (string, error) {
	u, err := url.Parse(baseDSN)
	if err != nil {
		return "", fmt.Errorf("parse postgres DSN: %w", err)
	}
	u.Path = "/" + database
	return u.String(), nil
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

func applyMigrations(ctx context.Context, dsn, toVersion string) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	migrationsDir := filepath.Join(root, "migrations")
	args := []string{
		"migrate",
		"apply",
		"--url",
		dsn,
		"--dir",
		"file://" + filepath.ToSlash(migrationsDir),
		// The minimal auth.users fixture intentionally exists before migrations
		// run so migrations guarded on the Supabase-managed auth schema execute.
		"--allow-dirty",
	}
	if toVersion != "" {
		args = append(args, "--to-version", toVersion)
	}
	cmd := exec.CommandContext(ctx, "atlas", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("atlas migrate apply (to-version %q): %w: %s", toVersion, err, output)
	}
	return nil
}

// applySupabaseMigrations replays Supabase CLI migrations after Atlas
// migrations when the directory exists. Supabase migrations are plain SQL files
// applied in filename order on the same database. When through is non-empty,
// only files up to and including that filename are applied.
func applySupabaseMigrations(ctx context.Context, dsn, through string) error {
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

	appliedThrough := through == ""
	for _, name := range files {
		if !appliedThrough {
			if name > through {
				break
			}
			if name == through {
				appliedThrough = true
			}
		}
		migration, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("read supabase migration %s: %w", name, err)
		}
		if _, err := sqlDB.ExecContext(ctx, string(migration)); err != nil {
			return fmt.Errorf("apply supabase migration %s: %w", name, err)
		}
	}
	if !appliedThrough {
		return fmt.Errorf("supabase migration %q not found", through)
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
