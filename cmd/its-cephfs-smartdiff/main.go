package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/emilioveronesi/its-cephfs-smartdiff/pkg/cephfssmartdiff"
)

const (
	cliName    = "its-cephfs-smartdiff"
	cliVersion = "v0.0.1-beta"
	cliRepo    = "https://github.com/emilioveronesi/its-cephfs-smartdiff"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "help", "-h", "--help":
		printUsage()
		return
	case "version", "--version":
		fmt.Println(cliVersion)
		return
	case "scan":
		if err := runScanCommand(os.Args[2:]); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "scan failed: %v\n", err)
			os.Exit(1)
		}
	case "diff":
		if err := runDiff(os.Args[2:]); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "diff failed: %v\n", err)
			os.Exit(1)
		}
	default:
		printUsage()
		os.Exit(2)
	}
}

func runScanCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing subcommand: use 'scan run' or 'scan list'")
	}

	switch args[0] {
	case "run":
		return runScanRun(args[1:])
	case "list":
		return runScanList(args[1:])
	default:
		// Backward-compatible mode: `scan --db ... --root ...`
		return runScanRun(args)
	}
}

func runScanRun(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	dbPath := fs.String("db", "", "SQLite database path")
	scanName := fs.String("name", "", "scan name")
	rootPath := fs.String("root", "", "root path to scan")
	jsonOutput := fs.Bool("json", false, "print output as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dbPath == "" || *rootPath == "" {
		return fmt.Errorf("required flags: --db --root")
	}

	resolvedName := *scanName
	if resolvedName == "" {
		resolvedName = generateScanName()
	}

	store, err := cephfssmartdiff.InitStore(*dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	provider := cephfssmartdiff.NewLocalMetadataProvider()
	scan, err := cephfssmartdiff.ScanTree(store, provider, cephfssmartdiff.ScanDescriptor{
		Name:     resolvedName,
		RootPath: *rootPath,
	})
	if err != nil {
		return err
	}

	if *jsonOutput {
		return printJSON(scan)
	}

	fmt.Printf("scan completed: id=%d name=%s root=%s\n", scan.ID, scan.Name, scan.RootPath)
	return nil
}

func runScanList(args []string) error {
	fs := flag.NewFlagSet("scan list", flag.ContinueOnError)
	dbPath := fs.String("db", "", "SQLite database path")
	jsonOutput := fs.Bool("json", false, "print output as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dbPath == "" {
		return fmt.Errorf("required flags: --db")
	}

	store, err := cephfssmartdiff.InitStore(*dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	scans, err := cephfssmartdiff.ListScans(store)
	if err != nil {
		return err
	}

	if *jsonOutput {
		return printJSON(scans)
	}

	if len(scans) == 0 {
		fmt.Println("no scans found")
		return nil
	}

	fmt.Println("id\tname\tcreated_at")
	for _, scan := range scans {
		ts := scan.CreatedAt.UTC().Format(time.RFC3339)
		if scan.CreatedAt.IsZero() {
			ts = ""
		}
		fmt.Printf("%d\t%s\t%s\n", scan.ID, scan.Name, ts)
	}

	return nil
}

func runDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	dbPath := fs.String("db", "", "SQLite database path")
	oldName := fs.String("old-name", "", "older scan name")
	newName := fs.String("new-name", "", "newer scan name")
	jsonOutput := fs.Bool("json", false, "print output as JSON")
	summaryOnly := fs.Bool("summary-only", false, "print only summary counters")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dbPath == "" || *oldName == "" || *newName == "" {
		return fmt.Errorf("required flags: --db --old-name --new-name")
	}

	store, err := cephfssmartdiff.InitStore(*dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	provider := cephfssmartdiff.NewLocalMetadataProvider()
	changeSet, err := cephfssmartdiff.DiffScans(store, provider, cephfssmartdiff.ScanDescriptor{Name: *oldName}, cephfssmartdiff.ScanDescriptor{Name: *newName})
	if err != nil {
		return err
	}

	var added, modified, deleted int
	for _, c := range changeSet.Changes {
		switch c.Type {
		case cephfssmartdiff.ChangeAdded:
			added++
		case cephfssmartdiff.ChangeModified:
			modified++
		case cephfssmartdiff.ChangeDeleted:
			deleted++
		}
	}

	summary := diffSummary{
		ChangeSetID: changeSet.ID,
		Added:       added,
		Modified:    modified,
		Deleted:     deleted,
	}

	if *jsonOutput {
		if *summaryOnly {
			return printJSON(summary)
		}
		return printJSON(changeSet)
	}

	fmt.Printf("diff completed: change_set=%d added=%d modified=%d deleted=%d\n", changeSet.ID, added, modified, deleted)
	if *summaryOnly {
		return nil
	}

	for _, change := range changeSet.Changes {
		fmt.Printf("- %s %s (%s)\n", change.Type, change.Path, change.EntityType)
	}
	return nil
}

type diffSummary struct {
	ChangeSetID int64 `json:"change_set_id"`
	Added       int   `json:"added"`
	Modified    int   `json:"modified"`
	Deleted     int   `json:"deleted"`
}

func generateScanName() string {
	now := time.Now().UTC()
	return fmt.Sprintf("scan-%s-%d", now.Format("20060102T150405Z"), now.UnixNano())
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printUsage() {
	fmt.Println(cliName)
	fmt.Println()
	fmt.Printf("Version: %s\n", cliVersion)
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  its-cephfs-smartdiff scan run --db <file.db> --root <cephfs-path> [--name <scan-name>] [--json]")
	fmt.Println("  its-cephfs-smartdiff scan list --db <file.db> [--json]")
	fmt.Println("  its-cephfs-smartdiff diff --db <file.db> --old-name <scan-name> --new-name <scan-name> [--json] [--summary-only]")
	fmt.Println("  its-cephfs-smartdiff version")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  scan run  Save one CephFS tree snapshot into SQLite")
	fmt.Println("  scan list List scans stored in the SQLite database")
	fmt.Println("  diff      Compare two saved scans and list detected changes")
	fmt.Println("  version   Print CLI version")
	fmt.Println("  help      Show this help")
	fmt.Println()
	fmt.Println("Repository:")
	fmt.Printf("  %s\n", cliRepo)
}
