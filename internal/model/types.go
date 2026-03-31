package model

import "time"

// ScanDescriptor identifies one persisted tree scan.
type ScanDescriptor struct {
	ID        int64
	Name      string
	RootPath  string
	CreatedAt time.Time
}

// RecursiveStats represents Ceph recursive directory counters from xattrs.
type RecursiveStats struct {
	RCtime   int64
	RBytes   int64
	REntries int64
	RFiles   int64
	RSubdirs int64
}

// DirectoryState stores metadata for one path inside a specific scan.
type DirectoryState struct {
	ID        int64
	ScanID    int64
	Path      string
	Parent    string
	IsDir     bool
	Size      int64
	Mode      uint32
	ModTime   int64
	Recursive RecursiveStats
}

// DirEntry is a provider-agnostic directory entry used by scanners.
type DirEntry struct {
	Name    string
	Path    string
	IsDir   bool
	Size    int64
	Mode    uint32
	ModTime int64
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
	ID          int64
	ChangeSetID int64
	Path        string
	EntityType  string
	Type        ChangeType
	Details     string
}

// ChangeSet is the persisted result of diffing two scans.
type ChangeSet struct {
	ID        int64
	OldScanID int64
	NewScanID int64
	CreatedAt time.Time
	Changes   []Change
}

