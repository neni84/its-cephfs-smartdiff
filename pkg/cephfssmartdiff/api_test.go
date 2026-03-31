package cephfssmartdiff_test

import (
	"testing"

	"github.com/emilioveronesi/its-cephfs-smartdiff/pkg/cephfssmartdiff"
)

type mockProvider struct {
	recursive map[string]cephfssmartdiff.RecursiveStats
	entries   map[string][]cephfssmartdiff.DirEntry
}

func (m *mockProvider) StatRecursive(path string) (cephfssmartdiff.RecursiveStats, error) {
	if s, ok := m.recursive[path]; ok {
		return s, nil
	}
	return cephfssmartdiff.RecursiveStats{}, nil
}

func (m *mockProvider) ListDir(path string) ([]cephfssmartdiff.DirEntry, error) {
	if e, ok := m.entries[path]; ok {
		return e, nil
	}
	return []cephfssmartdiff.DirEntry{}, nil
}

func TestScanAndDiff(t *testing.T) {
	store, err := cephfssmartdiff.InitStore("file:test-scan-diff?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("init store: %v", err)
	}
	defer func() { _ = store.Close() }()

	oldProvider := &mockProvider{
		recursive: map[string]cephfssmartdiff.RecursiveStats{
			"/root":      {RCtime: 1, RBytes: 100, REntries: 3, RFiles: 2, RSubdirs: 1},
			"/root/dirA": {RCtime: 10, RBytes: 50, REntries: 0, RFiles: 0, RSubdirs: 0},
		},
		entries: map[string][]cephfssmartdiff.DirEntry{
			"/root": {
				{Name: "dirA", Path: "/root/dirA", IsDir: true},
				{Name: "file1.txt", Path: "/root/file1.txt", IsDir: false, Size: 10, Mode: 0644, ModTime: 10},
				{Name: "old.txt", Path: "/root/old.txt", IsDir: false, Size: 5, Mode: 0644, ModTime: 10},
			},
			"/root/dirA": {},
		},
	}

	newProvider := &mockProvider{
		recursive: map[string]cephfssmartdiff.RecursiveStats{
			"/root":      {RCtime: 2, RBytes: 120, REntries: 3, RFiles: 2, RSubdirs: 1},
			"/root/dirA": {RCtime: 10, RBytes: 50, REntries: 0, RFiles: 0, RSubdirs: 0},
		},
		entries: map[string][]cephfssmartdiff.DirEntry{
			"/root": {
				{Name: "dirA", Path: "/root/dirA", IsDir: true},
				{Name: "file1.txt", Path: "/root/file1.txt", IsDir: false, Size: 20, Mode: 0644, ModTime: 20},
				{Name: "file2.txt", Path: "/root/file2.txt", IsDir: false, Size: 7, Mode: 0644, ModTime: 20},
			},
			"/root/dirA": {},
		},
	}

	_, err = cephfssmartdiff.ScanTree(store, oldProvider, cephfssmartdiff.ScanDescriptor{Name: "old", RootPath: "/root"})
	if err != nil {
		t.Fatalf("scan old: %v", err)
	}
	_, err = cephfssmartdiff.ScanTree(store, newProvider, cephfssmartdiff.ScanDescriptor{Name: "new", RootPath: "/root"})
	if err != nil {
		t.Fatalf("scan new: %v", err)
	}

	changeSet, err := cephfssmartdiff.DiffScans(store, newProvider, cephfssmartdiff.ScanDescriptor{Name: "old"}, cephfssmartdiff.ScanDescriptor{Name: "new"})
	if err != nil {
		t.Fatalf("diff scans: %v", err)
	}

	want := map[string]cephfssmartdiff.ChangeType{
		"/":          cephfssmartdiff.ChangeModified,
		"/file1.txt": cephfssmartdiff.ChangeModified,
		"/file2.txt": cephfssmartdiff.ChangeAdded,
		"/old.txt":   cephfssmartdiff.ChangeDeleted,
	}

	for _, change := range changeSet.Changes {
		if expected, ok := want[change.Path]; ok {
			if expected != change.Type {
				t.Fatalf("change type for %s = %s, want %s", change.Path, change.Type, expected)
			}
			delete(want, change.Path)
		}
	}

	if len(want) > 0 {
		t.Fatalf("missing expected changes: %+v", want)
	}
}

func TestDiffSkipsUnchangedSubtree(t *testing.T) {
	store, err := cephfssmartdiff.InitStore("file:test-skip-subtree?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("init store: %v", err)
	}
	defer func() { _ = store.Close() }()

	provider := &mockProvider{
		recursive: map[string]cephfssmartdiff.RecursiveStats{
			"/root":      {RCtime: 7, RBytes: 77},
			"/root/dirA": {RCtime: 8, RBytes: 88},
		},
		entries: map[string][]cephfssmartdiff.DirEntry{
			"/root": {
				{Name: "dirA", Path: "/root/dirA", IsDir: true},
			},
			"/root/dirA": {
				{Name: "file.txt", Path: "/root/dirA/file.txt", IsDir: false, Size: 1, Mode: 0644, ModTime: 1},
			},
		},
	}

	_, err = cephfssmartdiff.ScanTree(store, provider, cephfssmartdiff.ScanDescriptor{Name: "old2", RootPath: "/root"})
	if err != nil {
		t.Fatalf("scan old2: %v", err)
	}
	_, err = cephfssmartdiff.ScanTree(store, provider, cephfssmartdiff.ScanDescriptor{Name: "new2", RootPath: "/root"})
	if err != nil {
		t.Fatalf("scan new2: %v", err)
	}

	changeSet, err := cephfssmartdiff.DiffScans(store, provider, cephfssmartdiff.ScanDescriptor{Name: "old2"}, cephfssmartdiff.ScanDescriptor{Name: "new2"})
	if err != nil {
		t.Fatalf("diff scans: %v", err)
	}

	if len(changeSet.Changes) != 0 {
		t.Fatalf("expected no changes, got %d", len(changeSet.Changes))
	}
}

func TestDiffDoesNotSkipWhenRecursiveStatsAreUnavailable(t *testing.T) {
	store, err := cephfssmartdiff.InitStore("file:test-no-recursive-stats?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("init store: %v", err)
	}
	defer func() { _ = store.Close() }()

	oldProvider := &mockProvider{
		recursive: map[string]cephfssmartdiff.RecursiveStats{
			"/root": {},
		},
		entries: map[string][]cephfssmartdiff.DirEntry{
			"/root": {
				{Name: "a.txt", Path: "/root/a.txt", IsDir: false, Size: 10, Mode: 0644, ModTime: 10},
			},
		},
	}

	newProvider := &mockProvider{
		recursive: map[string]cephfssmartdiff.RecursiveStats{
			"/root": {},
		},
		entries: map[string][]cephfssmartdiff.DirEntry{
			"/root": {
				{Name: "a.txt", Path: "/root/a.txt", IsDir: false, Size: 20, Mode: 0644, ModTime: 20},
				{Name: "b.txt", Path: "/root/b.txt", IsDir: false, Size: 5, Mode: 0644, ModTime: 20},
			},
		},
	}

	_, err = cephfssmartdiff.ScanTree(store, oldProvider, cephfssmartdiff.ScanDescriptor{Name: "old-zero", RootPath: "/root"})
	if err != nil {
		t.Fatalf("scan old-zero: %v", err)
	}
	_, err = cephfssmartdiff.ScanTree(store, newProvider, cephfssmartdiff.ScanDescriptor{Name: "new-zero", RootPath: "/root"})
	if err != nil {
		t.Fatalf("scan new-zero: %v", err)
	}

	changeSet, err := cephfssmartdiff.DiffScans(store, newProvider, cephfssmartdiff.ScanDescriptor{Name: "old-zero"}, cephfssmartdiff.ScanDescriptor{Name: "new-zero"})
	if err != nil {
		t.Fatalf("diff scans: %v", err)
	}

	got := map[string]cephfssmartdiff.ChangeType{}
	for _, ch := range changeSet.Changes {
		got[ch.Path] = ch.Type
	}

	if got["/a.txt"] != cephfssmartdiff.ChangeModified {
		t.Fatalf("expected /a.txt modified, got %v", got["/a.txt"])
	}
	if got["/b.txt"] != cephfssmartdiff.ChangeAdded {
		t.Fatalf("expected /b.txt added, got %v", got["/b.txt"])
	}
}

func TestListScansReturnsNewestFirst(t *testing.T) {
	store, err := cephfssmartdiff.InitStore("file:test-list-scans?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("init store: %v", err)
	}
	defer func() { _ = store.Close() }()

	provider := &mockProvider{
		recursive: map[string]cephfssmartdiff.RecursiveStats{
			"/root": {RCtime: 1, RBytes: 1},
		},
		entries: map[string][]cephfssmartdiff.DirEntry{
			"/root": {},
		},
	}

	if _, err := cephfssmartdiff.ScanTree(store, provider, cephfssmartdiff.ScanDescriptor{Name: "scan-1", RootPath: "/root"}); err != nil {
		t.Fatalf("scan 1: %v", err)
	}
	if _, err := cephfssmartdiff.ScanTree(store, provider, cephfssmartdiff.ScanDescriptor{Name: "scan-2", RootPath: "/root"}); err != nil {
		t.Fatalf("scan 2: %v", err)
	}

	scans, err := cephfssmartdiff.ListScans(store)
	if err != nil {
		t.Fatalf("list scans: %v", err)
	}
	if len(scans) != 2 {
		t.Fatalf("expected 2 scans, got %d", len(scans))
	}

	if scans[0].Name != "scan-2" || scans[1].Name != "scan-1" {
		t.Fatalf("unexpected order: first=%s second=%s", scans[0].Name, scans[1].Name)
	}
	if scans[0].ID <= scans[1].ID {
		t.Fatalf("expected descending ids, got %d then %d", scans[0].ID, scans[1].ID)
	}
}

