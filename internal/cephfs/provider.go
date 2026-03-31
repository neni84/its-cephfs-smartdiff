package cephfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/emilioveronesi/its-cephfs-smartdiff/internal/model"
	"golang.org/x/sys/unix"
)

var recursiveAttrs = []string{
	"ceph.dir.rctime",
	"ceph.dir.rbytes",
	"ceph.dir.rentries",
	"ceph.dir.rfiles",
	"ceph.dir.rsubdirs",
}

// MetadataProvider exposes CephFS metadata collection used by scanning and diff logic.
type MetadataProvider interface {
	StatRecursive(path string) (model.RecursiveStats, error)
	ListDir(path string) ([]model.DirEntry, error)
}

// LocalMetadataProvider reads metadata from the local mounted filesystem.
type LocalMetadataProvider struct{}

// NewLocalMetadataProvider builds a provider backed by os.ReadDir and unix.Getxattr.
func NewLocalMetadataProvider() *LocalMetadataProvider {
	return &LocalMetadataProvider{}
}

// StatRecursive reads Ceph recursive directory counters from xattrs.
func (p *LocalMetadataProvider) StatRecursive(path string) (model.RecursiveStats, error) {
	var out model.RecursiveStats
	for _, attr := range recursiveAttrs {
		value, err := getXattrString(path, attr)
		if err != nil {
			if errors.Is(err, unix.ENODATA) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) {
				continue
			}
			return model.RecursiveStats{}, fmt.Errorf("read xattr %s on %s: %w", attr, path, err)
		}

		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			continue
		}

		switch attr {
		case "ceph.dir.rctime":
			out.RCtime = parsed
		case "ceph.dir.rbytes":
			out.RBytes = parsed
		case "ceph.dir.rentries":
			out.REntries = parsed
		case "ceph.dir.rfiles":
			out.RFiles = parsed
		case "ceph.dir.rsubdirs":
			out.RSubdirs = parsed
		}
	}
	return out, nil
}

// ListDir lists entries and captures metadata needed to diff files.
func (p *LocalMetadataProvider) ListDir(path string) ([]model.DirEntry, error) {
	items, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", path, err)
	}

	entries := make([]model.DirEntry, 0, len(items))
	for _, item := range items {
		fullPath := filepath.Join(path, item.Name())
		info, err := item.Info()
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", fullPath, err)
		}

		entries = append(entries, model.DirEntry{
			Name:    item.Name(),
			Path:    fullPath,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			Mode:    uint32(info.Mode()),
			ModTime: info.ModTime().Unix(),
		})
	}

	return entries, nil
}

func getXattrString(path string, attr string) (string, error) {
	buf := make([]byte, 4096)
	n, err := unix.Getxattr(path, attr, buf)
	if err != nil {
		return "", err
	}
	if n <= 0 {
		return "", nil
	}
	return string(buf[:n]), nil
}

