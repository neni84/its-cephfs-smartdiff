package cephfssmartdiff

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"time"

	"github.com/emilioveronesi/its-cephfs-smartdiff/internal/cephfs"
	"github.com/emilioveronesi/its-cephfs-smartdiff/internal/model"
	"github.com/emilioveronesi/its-cephfs-smartdiff/internal/store"
)

// ScanDescriptor identifies one persisted tree scan.
type ScanDescriptor struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	RootPath  string    `json:"root_path"`
	CreatedAt time.Time `json:"created_at"`
}

// RecursiveStats represents Ceph recursive directory counters from xattrs.
type RecursiveStats struct {
	RCtime   int64 `json:"rctime"`
	RBytes   int64 `json:"rbytes"`
	REntries int64 `json:"rentries"`
	RFiles   int64 `json:"rfiles"`
	RSubdirs int64 `json:"rsubdirs"`
}

// DirEntry is a provider-agnostic directory entry used by scanners.
type DirEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    uint32 `json:"mode"`
	ModTime int64  `json:"mod_time"`
}

// ChangeType represents how one path changed between scans.
type ChangeType string

const (
	ChangeAdded    ChangeType = "added"
	ChangeModified ChangeType = "modified"
	ChangeDeleted  ChangeType = "deleted"
)

// Change holds one diff event for a path.
type Change struct {
	ID          int64      `json:"id"`
	ChangeSetID int64      `json:"change_set_id"`
	Path        string     `json:"path"`
	EntityType  string     `json:"entity_type"`
	Type        ChangeType `json:"type"`
	Details     string     `json:"details"`
}

// ChangeSet is the persisted result of diffing two scans.
type ChangeSet struct {
	ID        int64       `json:"id"`
	OldScanID int64       `json:"old_scan_id"`
	NewScanID int64       `json:"new_scan_id"`
	CreatedAt time.Time   `json:"created_at"`
	Changes   []Change    `json:"changes"`
}

// MetadataProvider exposes filesystem metadata collection used by scan and diff.
type MetadataProvider interface {
	StatRecursive(path string) (RecursiveStats, error)
	ListDir(path string) ([]DirEntry, error)
}

// LocalMetadataProvider reads metadata from a mounted filesystem.
type LocalMetadataProvider struct {
	inner *cephfs.LocalMetadataProvider
}

// NewLocalMetadataProvider builds a provider backed by os.ReadDir and unix.Getxattr.
func NewLocalMetadataProvider() *LocalMetadataProvider {
	return &LocalMetadataProvider{inner: cephfs.NewLocalMetadataProvider()}
}

// StatRecursive reads recursive directory counters.
func (p *LocalMetadataProvider) StatRecursive(path string) (RecursiveStats, error) {
	out, err := p.inner.StatRecursive(path)
	if err != nil {
		return RecursiveStats{}, err
	}
	return recursiveStatsFromInternal(out), nil
}

// ListDir lists entries and captures file metadata.
func (p *LocalMetadataProvider) ListDir(path string) ([]DirEntry, error) {
	entries, err := p.inner.ListDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]DirEntry, 0, len(entries))
	for _, item := range entries {
		out = append(out, dirEntryFromInternal(item))
	}
	return out, nil
}

type providerAdapter struct {
	inner MetadataProvider
}

func (a providerAdapter) StatRecursive(path string) (model.RecursiveStats, error) {
	stats, err := a.inner.StatRecursive(path)
	if err != nil {
		return model.RecursiveStats{}, err
	}
	return recursiveStatsToInternal(stats), nil
}

func (a providerAdapter) ListDir(path string) ([]model.DirEntry, error) {
	entries, err := a.inner.ListDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]model.DirEntry, 0, len(entries))
	for _, item := range entries {
		out = append(out, dirEntryToInternal(item))
	}
	return out, nil
}

// Store wraps the internal SQLite store and exposes a stable public API.
type Store struct {
	inner *store.SQLiteStore
}

// InitStore opens or initializes a SQLite store for its-cephfs-smartdiff state.
func InitStore(dbPath string) (*Store, error) {
	inner, err := store.Init(dbPath)
	if err != nil {
		return nil, err
	}
	return &Store{inner: inner}, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.inner == nil {
		return nil
	}
	return s.inner.Close()
}

// ListScans returns all scan descriptors stored in SQLite ordered by newest first.
func ListScans(s *Store) ([]ScanDescriptor, error) {
	rows, err := s.inner.ListScans(context.Background())
	if err != nil {
		return nil, err
	}
	out := make([]ScanDescriptor, 0, len(rows))
	for _, item := range rows {
		out = append(out, scanFromInternal(item))
	}
	return out, nil
}

// ScanTree walks a root path, reads recursive CephFS metadata and persists one scan snapshot.
func ScanTree(s *Store, provider MetadataProvider, scan ScanDescriptor) (ScanDescriptor, error) {
	ctx := context.Background()
	created, err := s.inner.CreateScan(ctx, scanToInternal(scan))
	if err != nil {
		return ScanDescriptor{}, err
	}

	err = cephfs.WalkTree(created.RootPath, providerAdapter{inner: provider}, func(state model.DirectoryState) error {
		state.ScanID = created.ID
		state.Path = normalizePath(state.Path)
		state.Parent = normalizeParent(state.Parent)
		return s.inner.SaveDirectoryState(ctx, state)
	})
	if err != nil {
		return ScanDescriptor{}, err
	}

	return scanFromInternal(created), nil
}

// DiffScans compares two stored scans and persists an optimized change set.
func DiffScans(s *Store, _ MetadataProvider, oldScan ScanDescriptor, newScan ScanDescriptor) (ChangeSet, error) {
	ctx := context.Background()

	resolvedOld, err := resolveScan(ctx, s, oldScan)
	if err != nil {
		return ChangeSet{}, err
	}
	resolvedNew, err := resolveScan(ctx, s, newScan)
	if err != nil {
		return ChangeSet{}, err
	}

	changeSet, err := s.inner.CreateChangeSet(ctx, resolvedOld.ID, resolvedNew.ID)
	if err != nil {
		return ChangeSet{}, err
	}

	if err := diffDir(ctx, s.inner, changeSet.ID, resolvedOld.ID, resolvedNew.ID, "/"); err != nil {
		return ChangeSet{}, err
	}

	changes, err := s.inner.ListChanges(ctx, changeSet.ID)
	if err != nil {
		return ChangeSet{}, err
	}
	changeSet.Changes = changes
	return changeSetFromInternal(changeSet), nil
}

func resolveScan(ctx context.Context, s *Store, scan ScanDescriptor) (model.ScanDescriptor, error) {
	if scan.ID != 0 {
		return scanToInternal(scan), nil
	}
	if scan.Name == "" {
		return model.ScanDescriptor{}, fmt.Errorf("scan must have id or name")
	}
	return s.inner.GetScanByName(ctx, scan.Name)
}

func diffDir(ctx context.Context, s *store.SQLiteStore, changeSetID int64, oldScanID int64, newScanID int64, dirPath string) error {
	oldDir, oldExists, err := s.GetState(ctx, oldScanID, dirPath)
	if err != nil {
		return err
	}
	newDir, newExists, err := s.GetState(ctx, newScanID, dirPath)
	if err != nil {
		return err
	}
	if !newExists {
		return nil
	}

	if !oldExists {
		return markAddedSubtree(ctx, s, changeSetID, newScanID, dirPath)
	}

	if oldDir.IsDir && newDir.IsDir {
		if canSkipSubtreeByRecursiveStats(oldDir.Recursive, newDir.Recursive) {
			return nil
		}
		if err := addChange(ctx, s, changeSetID, newDir.Path, "directory", model.ChangeModified, "recursive metadata changed"); err != nil {
			return err
		}
	}

	newChildren, err := s.ListChildren(ctx, newScanID, dirPath)
	if err != nil {
		return err
	}
	oldChildren, err := s.ListChildren(ctx, oldScanID, dirPath)
	if err != nil {
		return err
	}

	oldByPath := make(map[string]model.DirectoryState, len(oldChildren))
	for _, child := range oldChildren {
		oldByPath[child.Path] = child
	}

	for _, child := range newChildren {
		oldChild, ok := oldByPath[child.Path]
		if !ok {
			if err := markAddedSubtree(ctx, s, changeSetID, newScanID, child.Path); err != nil {
				return err
			}
			continue
		}
		delete(oldByPath, child.Path)

		if child.IsDir && oldChild.IsDir {
			if canSkipSubtreeByRecursiveStats(oldChild.Recursive, child.Recursive) {
				continue
			}
			if err := diffDir(ctx, s, changeSetID, oldScanID, newScanID, child.Path); err != nil {
				return err
			}
			continue
		}

		if child.IsDir != oldChild.IsDir || fileStateChanged(oldChild, child) {
			if err := addChange(ctx, s, changeSetID, child.Path, entityType(child.IsDir), model.ChangeModified, "entry metadata changed"); err != nil {
				return err
			}
		}
	}

	for removedPath, removed := range oldByPath {
		if err := markDeletedSubtree(ctx, s, changeSetID, oldScanID, removedPath, removed.IsDir); err != nil {
			return err
		}
	}

	return nil
}

func canSkipSubtreeByRecursiveStats(oldStats model.RecursiveStats, newStats model.RecursiveStats) bool {
	if oldStats.RCtime != newStats.RCtime || oldStats.RBytes != newStats.RBytes {
		return false
	}

	// Require both primary recursive markers to be populated; zero values are
	// commonly observed when recursive xattrs are partially unavailable.
	if oldStats.RCtime <= 0 || oldStats.RBytes <= 0 {
		return false
	}

	// When all recursive counters are zero, xattrs are likely unavailable; do not skip.
	if oldStats.RCtime == 0 && oldStats.RBytes == 0 &&
		oldStats.REntries == 0 && oldStats.RFiles == 0 && oldStats.RSubdirs == 0 &&
		newStats.REntries == 0 && newStats.RFiles == 0 && newStats.RSubdirs == 0 {
		return false
	}

	return true
}

func fileStateChanged(oldState model.DirectoryState, newState model.DirectoryState) bool {
	return oldState.Size != newState.Size || oldState.Mode != newState.Mode || oldState.ModTime != newState.ModTime
}

func markAddedSubtree(ctx context.Context, s *store.SQLiteStore, changeSetID int64, scanID int64, relPath string) error {
	state, ok, err := s.GetState(ctx, scanID, relPath)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if err := addChange(ctx, s, changeSetID, state.Path, entityType(state.IsDir), model.ChangeAdded, "new entry"); err != nil {
		return err
	}
	if !state.IsDir {
		return nil
	}
	children, err := s.ListChildren(ctx, scanID, relPath)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := markAddedSubtree(ctx, s, changeSetID, scanID, child.Path); err != nil {
			return err
		}
	}
	return nil
}

func markDeletedSubtree(ctx context.Context, s *store.SQLiteStore, changeSetID int64, scanID int64, relPath string, isDir bool) error {
	if err := addChange(ctx, s, changeSetID, relPath, entityType(isDir), model.ChangeDeleted, "entry removed"); err != nil {
		return err
	}
	if !isDir {
		return nil
	}
	children, err := s.ListChildren(ctx, scanID, relPath)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := markDeletedSubtree(ctx, s, changeSetID, scanID, child.Path, child.IsDir); err != nil {
			return err
		}
	}
	return nil
}

func addChange(ctx context.Context, s *store.SQLiteStore, changeSetID int64, relPath string, entity string, ctype model.ChangeType, details string) error {
	return s.AddChange(ctx, model.Change{
		ChangeSetID: changeSetID,
		Path:        normalizePath(relPath),
		EntityType:  entity,
		Type:        ctype,
		Details:     details,
	})
}

func entityType(isDir bool) string {
	if isDir {
		return "directory"
	}
	return "file"
}

func normalizePath(p string) string {
	if p == "" {
		return "/"
	}
	clean := path.Clean(filepath.ToSlash(p))
	if clean == "." || clean == "/" {
		return "/"
	}
	if clean[0] != '/' {
		return "/" + clean
	}
	return clean
}

func normalizeParent(p string) string {
	if p == "" {
		return ""
	}
	return normalizePath(p)
}

func scanToInternal(in ScanDescriptor) model.ScanDescriptor {
	return model.ScanDescriptor{
		ID:        in.ID,
		Name:      in.Name,
		RootPath:  in.RootPath,
		CreatedAt: in.CreatedAt,
	}
}

func scanFromInternal(in model.ScanDescriptor) ScanDescriptor {
	return ScanDescriptor{
		ID:        in.ID,
		Name:      in.Name,
		RootPath:  in.RootPath,
		CreatedAt: in.CreatedAt,
	}
}

func recursiveStatsToInternal(in RecursiveStats) model.RecursiveStats {
	return model.RecursiveStats{
		RCtime:   in.RCtime,
		RBytes:   in.RBytes,
		REntries: in.REntries,
		RFiles:   in.RFiles,
		RSubdirs: in.RSubdirs,
	}
}

func recursiveStatsFromInternal(in model.RecursiveStats) RecursiveStats {
	return RecursiveStats{
		RCtime:   in.RCtime,
		RBytes:   in.RBytes,
		REntries: in.REntries,
		RFiles:   in.RFiles,
		RSubdirs: in.RSubdirs,
	}
}

func dirEntryToInternal(in DirEntry) model.DirEntry {
	return model.DirEntry{
		Name:    in.Name,
		Path:    in.Path,
		IsDir:   in.IsDir,
		Size:    in.Size,
		Mode:    in.Mode,
		ModTime: in.ModTime,
	}
}

func dirEntryFromInternal(in model.DirEntry) DirEntry {
	return DirEntry{
		Name:    in.Name,
		Path:    in.Path,
		IsDir:   in.IsDir,
		Size:    in.Size,
		Mode:    in.Mode,
		ModTime: in.ModTime,
	}
}

func changeSetFromInternal(in model.ChangeSet) ChangeSet {
	out := ChangeSet{
		ID:        in.ID,
		OldScanID: in.OldScanID,
		NewScanID: in.NewScanID,
		CreatedAt: in.CreatedAt,
		Changes:   make([]Change, 0, len(in.Changes)),
	}
	for _, item := range in.Changes {
		out.Changes = append(out.Changes, Change{
			ID:          item.ID,
			ChangeSetID: item.ChangeSetID,
			Path:        item.Path,
			EntityType:  item.EntityType,
			Type:        ChangeType(item.Type),
			Details:     item.Details,
		})
	}
	return out
}

