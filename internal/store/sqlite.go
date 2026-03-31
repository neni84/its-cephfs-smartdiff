package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/emilioveronesi/its-cephfs-smartdiff/internal/model"
	_ "modernc.org/sqlite"
)

// SQLiteStore persists scans, directory states and diffs in one SQLite database.
type SQLiteStore struct {
	db *sql.DB
}

// Init opens or creates a SQLite database and prepares schema and pragmas.
func Init(dbPath string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	store := &SQLiteStore{db: db}
	if err := store.initPragmas(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := store.initSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// Close closes the underlying SQLite connection.
func (s *SQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *SQLiteStore) initPragmas(ctx context.Context) error {
	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	}
	for _, stmt := range pragmas {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply pragma %q: %w", stmt, err)
		}
	}
	return nil
}

func (s *SQLiteStore) initSchema(ctx context.Context) error {
	schema := []string{
		`CREATE TABLE IF NOT EXISTS scans (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			root_path TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS directories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			scan_id INTEGER NOT NULL,
			path TEXT NOT NULL,
			parent_path TEXT NOT NULL,
			is_dir INTEGER NOT NULL,
			size INTEGER NOT NULL,
			mode INTEGER NOT NULL,
			mod_time INTEGER NOT NULL,
			rctime INTEGER NOT NULL,
			rbytes INTEGER NOT NULL,
			rentries INTEGER NOT NULL,
			rfiles INTEGER NOT NULL,
			rsubdirs INTEGER NOT NULL,
			UNIQUE(scan_id, path),
			FOREIGN KEY(scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_directories_scan_parent ON directories(scan_id, parent_path);`,
		`CREATE TABLE IF NOT EXISTS change_sets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			old_scan_id INTEGER NOT NULL,
			new_scan_id INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			FOREIGN KEY(old_scan_id) REFERENCES scans(id) ON DELETE CASCADE,
			FOREIGN KEY(new_scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS changes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			change_set_id INTEGER NOT NULL,
			path TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			change_type TEXT NOT NULL,
			details TEXT NOT NULL,
			FOREIGN KEY(change_set_id) REFERENCES change_sets(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_changes_set ON changes(change_set_id);`,
	}
	for _, stmt := range schema {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("schema statement failed: %w", err)
		}
	}
	return nil
}

// CreateScan inserts a new scan descriptor.
func (s *SQLiteStore) CreateScan(ctx context.Context, scan model.ScanDescriptor) (model.ScanDescriptor, error) {
	now := time.Now().UTC()
	if !scan.CreatedAt.IsZero() {
		now = scan.CreatedAt.UTC()
	}

	res, err := s.db.ExecContext(ctx,
		`INSERT INTO scans(name, root_path, created_at) VALUES(?, ?, ?)`,
		scan.Name,
		scan.RootPath,
		now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return model.ScanDescriptor{}, fmt.Errorf("insert scan %s: %w", scan.Name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.ScanDescriptor{}, fmt.Errorf("scan insert id: %w", err)
	}

	scan.ID = id
	scan.CreatedAt = now
	return scan, nil
}

// GetScanByName loads one scan descriptor by unique name.
func (s *SQLiteStore) GetScanByName(ctx context.Context, name string) (model.ScanDescriptor, error) {
	var out model.ScanDescriptor
	var created string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, root_path, created_at FROM scans WHERE name = ?`,
		name,
	).Scan(&out.ID, &out.Name, &out.RootPath, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.ScanDescriptor{}, fmt.Errorf("scan %s not found", name)
		}
		return model.ScanDescriptor{}, fmt.Errorf("query scan %s: %w", name, err)
	}
	parsed, err := time.Parse(time.RFC3339Nano, created)
	if err == nil {
		out.CreatedAt = parsed
	}
	return out, nil
}

// ListScans returns all persisted scans ordered by id descending.
func (s *SQLiteStore) ListScans(ctx context.Context) ([]model.ScanDescriptor, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, root_path, created_at FROM scans ORDER BY id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("query scans: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.ScanDescriptor, 0)
	for rows.Next() {
		var item model.ScanDescriptor
		var created string
		if err := rows.Scan(&item.ID, &item.Name, &item.RootPath, &created); err != nil {
			return nil, fmt.Errorf("scan scans row: %w", err)
		}
		if parsed, err := time.Parse(time.RFC3339Nano, created); err == nil {
			item.CreatedAt = parsed
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate scans: %w", err)
	}

	return out, nil
}

// SaveDirectoryState persists one path state for a scan.
func (s *SQLiteStore) SaveDirectoryState(ctx context.Context, state model.DirectoryState) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO directories(
			scan_id, path, parent_path, is_dir, size, mode, mod_time,
			rctime, rbytes, rentries, rfiles, rsubdirs
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scan_id, path) DO UPDATE SET
			parent_path = excluded.parent_path,
			is_dir = excluded.is_dir,
			size = excluded.size,
			mode = excluded.mode,
			mod_time = excluded.mod_time,
			rctime = excluded.rctime,
			rbytes = excluded.rbytes,
			rentries = excluded.rentries,
			rfiles = excluded.rfiles,
			rsubdirs = excluded.rsubdirs`,
		state.ScanID,
		state.Path,
		state.Parent,
		boolToInt(state.IsDir),
		state.Size,
		state.Mode,
		state.ModTime,
		state.Recursive.RCtime,
		state.Recursive.RBytes,
		state.Recursive.REntries,
		state.Recursive.RFiles,
		state.Recursive.RSubdirs,
	)
	if err != nil {
		return fmt.Errorf("save state %s: %w", state.Path, err)
	}
	return nil
}

// GetState returns one path state in a scan.
func (s *SQLiteStore) GetState(ctx context.Context, scanID int64, relPath string) (model.DirectoryState, bool, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, scan_id, path, parent_path, is_dir, size, mode, mod_time, rctime, rbytes, rentries, rfiles, rsubdirs
		FROM directories
		WHERE scan_id = ? AND path = ?`, scanID, relPath)

	var out model.DirectoryState
	var isDir int
	err := row.Scan(
		&out.ID,
		&out.ScanID,
		&out.Path,
		&out.Parent,
		&isDir,
		&out.Size,
		&out.Mode,
		&out.ModTime,
		&out.Recursive.RCtime,
		&out.Recursive.RBytes,
		&out.Recursive.REntries,
		&out.Recursive.RFiles,
		&out.Recursive.RSubdirs,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.DirectoryState{}, false, nil
		}
		return model.DirectoryState{}, false, fmt.Errorf("get state %s: %w", relPath, err)
	}
	out.IsDir = isDir == 1
	return out, true, nil
}

// ListChildren returns direct children of one parent path within a scan.
func (s *SQLiteStore) ListChildren(ctx context.Context, scanID int64, parent string) ([]model.DirectoryState, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, scan_id, path, parent_path, is_dir, size, mode, mod_time, rctime, rbytes, rentries, rfiles, rsubdirs
		FROM directories
		WHERE scan_id = ? AND parent_path = ?
		ORDER BY path`, scanID, parent)
	if err != nil {
		return nil, fmt.Errorf("list children %s: %w", parent, err)
	}
	defer rows.Close()

	var out []model.DirectoryState
	for rows.Next() {
		var item model.DirectoryState
		var isDir int
		if err := rows.Scan(
			&item.ID,
			&item.ScanID,
			&item.Path,
			&item.Parent,
			&isDir,
			&item.Size,
			&item.Mode,
			&item.ModTime,
			&item.Recursive.RCtime,
			&item.Recursive.RBytes,
			&item.Recursive.REntries,
			&item.Recursive.RFiles,
			&item.Recursive.RSubdirs,
		); err != nil {
			return nil, fmt.Errorf("scan child row: %w", err)
		}
		item.IsDir = isDir == 1
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate children: %w", err)
	}
	return out, nil
}

// CreateChangeSet starts a diff result persisted in change_sets.
func (s *SQLiteStore) CreateChangeSet(ctx context.Context, oldScanID int64, newScanID int64) (model.ChangeSet, error) {
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO change_sets(old_scan_id, new_scan_id, created_at) VALUES(?, ?, ?)`,
		oldScanID,
		newScanID,
		now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return model.ChangeSet{}, fmt.Errorf("insert changeset: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.ChangeSet{}, fmt.Errorf("changeset id: %w", err)
	}
	return model.ChangeSet{
		ID:        id,
		OldScanID: oldScanID,
		NewScanID: newScanID,
		CreatedAt: now,
	}, nil
}

// AddChange appends one change row to a change set.
func (s *SQLiteStore) AddChange(ctx context.Context, change model.Change) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO changes(change_set_id, path, entity_type, change_type, details) VALUES(?, ?, ?, ?, ?)`,
		change.ChangeSetID,
		change.Path,
		change.EntityType,
		string(change.Type),
		change.Details,
	)
	if err != nil {
		return fmt.Errorf("insert change %s: %w", change.Path, err)
	}
	return nil
}

// ListChanges reads all changes for one persisted change set.
func (s *SQLiteStore) ListChanges(ctx context.Context, changeSetID int64) ([]model.Change, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, change_set_id, path, entity_type, change_type, details FROM changes WHERE change_set_id = ? ORDER BY id`,
		changeSetID,
	)
	if err != nil {
		return nil, fmt.Errorf("query changeset changes: %w", err)
	}
	defer rows.Close()

	out := make([]model.Change, 0)
	for rows.Next() {
		var item model.Change
		var ctype string
		if err := rows.Scan(&item.ID, &item.ChangeSetID, &item.Path, &item.EntityType, &ctype, &item.Details); err != nil {
			return nil, fmt.Errorf("scan change: %w", err)
		}
		item.Type = model.ChangeType(ctype)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate changes: %w", err)
	}
	return out, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

