# its-cephfs-smartdiff
A lightweight Go CLI and library for taking **logical snapshots** of a CephFS directory tree, persisting them in SQLite, and computing an **optimized diff** between any two snapshots.
The diff algorithm leverages CephFS **recursive xattrs** (`ceph.dir.rctime`, `ceph.dir.rbytes`, …) to skip entire unchanged subtrees, making it efficient even on very large directory hierarchies.
## Features
- **Recursive scan** of any CephFS path (live mount or snapshot)
- **CephFS xattr awareness** – reads `ceph.dir.rctime`, `ceph.dir.rbytes`, `ceph.dir.rentries`, `ceph.dir.rfiles`, `ceph.dir.rsubdirs`
- **SQLite persistence** – each scan and diff result is stored for later analysis
- **Smart diff** – detects `added`, `modified`, `deleted` entries while skipping subtrees whose recursive counters have not changed
- **JSON output** – machine-readable output for integration with scripts and pipelines
- **Minimal CLI** – single static binary, no runtime dependencies
- **Reusable Go API** – import `pkg/cephfssmartdiff` in your own tools
## Use Cases
| Scenario | How it helps |
|---|---|
| **Data migration validation** | Scan source and destination after an `rsync`/`rclone` sync and diff the two snapshots to detect missing or modified files |
| **CephFS consistency checks** | Periodically scan a CephFS volume and compare snapshots to detect unexpected changes |
| **Backup verification** | Diff a pre-backup and post-restore scan to confirm integrity |
| **Change auditing** | Keep a history of tree states in SQLite and query which files changed between any two points in time |
## Prerequisites
- **Go 1.23+** (for building from source)
- **A mounted CephFS filesystem** (live or snapshot) with xattr support
- **Docker + Docker Compose** (optional – for local functional tests with a single-node Ceph cluster)
## Installation
### From source
```bash
go build -buildvcs=false -o ./bin/its-cephfs-smartdiff ./cmd/its-cephfs-smartdiff
```
### Using Make
```bash
make build
```
### Docker
A multi-stage `Dockerfile` produces a minimal distroless image:
```bash
docker build -f app/Dockerfile -t its-cephfs-smartdiff .
```
## Usage
### Scan a directory tree
```bash
its-cephfs-smartdiff scan run \
  --db ./state.db \
  --root /mnt/cephfs/data \
  --name before-migration \
  --json
```
If `--name` is omitted an auto-generated name based on the current timestamp is used.
### List stored scans
```bash
its-cephfs-smartdiff scan list --db ./state.db --json
```
### Diff two scans
```bash
its-cephfs-smartdiff diff \
  --db ./state.db \
  --old-name before-migration \
  --new-name after-migration \
  --json
```
Add `--summary-only` to get only aggregate counters:
```bash
its-cephfs-smartdiff diff \
  --db ./state.db \
  --old-name before-migration \
  --new-name after-migration \
  --summary-only --json
```
Example summary output:
```json
{
  "change_set_id": 1,
  "added": 12,
  "modified": 3,
  "deleted": 1
}
```
### Version
```bash
its-cephfs-smartdiff version
```
## Testing
### Unit tests
```bash
go test ./...
```
### Functional tests (Docker)
The project includes a Docker Compose stack that boots a single-node Ceph cluster, creates a CephFS filesystem, mounts it, and runs end-to-end tests:
```bash
make build   # build binary + Docker images
make up      # start Ceph + tester containers
make test    # run functional test suite
make down    # tear down containers and volumes
```
Use `make logs` to follow Ceph daemon logs and `make shell-tester` to open a shell inside the test container.
## Project Structure
```text
.
├── cmd/its-cephfs-smartdiff/   # CLI entrypoint
│   └── main.go
├── internal/
│   ├── cephfs/                 # CephFS metadata provider (xattr reader, tree walker)
│   ├── model/                  # Domain types (Scan, DirectoryState, Change, ...)
│   └── store/                  # SQLite persistence layer
├── pkg/cephfssmartdiff/        # Public Go API (stable surface for library consumers)
├── app/
│   ├── Dockerfile              # Minimal production image (distroless)
│   ├── Dockerfile.tester       # Test runner image with ceph-fuse
│   └── scripts/                # Bootstrap, mount and test helper scripts
├── docker-compose.yml          # Local Ceph cluster for functional testing
├── Makefile                    # Build, test and environment shortcuts
├── LICENSE                     # MIT
└── README.md
```
## How the Smart Diff Works
1. **Scan** – the tree walker reads each directory and file, recording size, mode, mtime and CephFS recursive counters into SQLite.
2. **Diff** – starting from the root, the algorithm compares recursive xattr counters (`rctime`, `rbytes`) of matching directories in the old and new scan.
   - If the counters are identical **and** non-zero, the entire subtree is skipped.
   - Otherwise it recurses into children, comparing entries one by one.
3. Entries present only in the new scan are marked `added`; entries only in the old scan are `deleted`; entries whose metadata changed are `modified`.
This approach reduces the number of comparisons from O(total entries) to O(changed entries) when CephFS recursive xattrs are available.
## License
This project is licensed under the [MIT License](LICENSE).
## Contributing
Contributions are welcome! Please open an issue or submit a pull request.
