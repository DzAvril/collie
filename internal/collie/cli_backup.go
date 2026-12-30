package collie

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const backupUsageText = `usage: collie backup [--out PATH] [--include-secrets] [--dir DIR] [--json]

Create a consistent, manifest + SHA-256 verified backup archive (.zip, mode 0600)
of a Collie Hub data directory. Safe to run while the Hub is running (uses
SQLite VACUUM INTO online snapshot; never copies raw WAL files).

Includes:
  - herd.db (online consistent SQLite snapshot)
  - router/memory/ and router/dreams/
  - non-sensitive configs (custom.css, agents/, providers/, plugins/*/config.json)
  - secrets (secrets.json, token, hubs.json) ONLY when --include-secrets is passed

Flags:
  --out PATH           output .zip path or directory (default: ./collie-backup-YYYYMMDD-HHMMSS.zip)
  --include-secrets    include secrets.json, token, and hubs.json (required for seamless peer migration)
  --dir DIR            Collie Hub data directory (default: COLLIE_HOME or ~/.collie)
  --json               output machine-readable JSON
`

const restoreUsageText = `usage: collie restore <archive> [--dry-run] [--force] [--adopt] [--socket PATH] [--dir DIR] [--json]

Verify and atomically restore a Collie Hub backup archive created by ` + "`collie backup`" + `.
Refuses to overwrite while a Hub is running against the target directory (even with --force).

Flags:
  --dry-run            verify manifest + SHA-256 and preview restore plan without writing files
  --force              auto-backup existing target state and overwrite (never bypasses running-Hub check)
  --adopt              adopt restored herd.db for this COLLIE_HOME (updates hub_binding for cross-machine migration)
  --socket PATH        optional HERDR_SOCKET_PATH to record with --adopt (default: auto-bound on first Hub boot)
  --dir DIR            target Collie Hub data directory (default: COLLIE_HOME or ~/.collie)
  --json               output machine-readable JSON
`

func cliBackup(args []string) error {
	return runBackupCLI(args, os.Stdout, os.Stderr)
}

func cliRestore(args []string) error {
	return runRestoreCLI(args, os.Stdout, os.Stderr)
}

func runBackupCLI(args []string, stdout, stderr io.Writer) error {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) > 0 && isCLIHelpToken(args[0]) {
		_, err := fmt.Fprint(stdout, backupUsageText)
		return err
	}
	fs := newCLIFlagSet("backup", stdout, stderr, backupUsageText)
	outPath := fs.String("out", "", "output .zip path or directory")
	includeSecrets := fs.Bool("include-secrets", false, "include secrets.json, token, and hubs.json in the 0600 archive")
	dir := fs.String("dir", "", "Collie Hub data directory (default: COLLIE_HOME or ~/.collie)")
	asJSON := fs.Bool("json", false, "output machine-readable JSON")
	reordered := reorderKnownFlagsFirst(
		args,
		map[string]bool{"out": true, "dir": true},
		map[string]bool{"include-secrets": true, "json": true, "h": true, "help": true},
	)
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	pos := fs.Args()
	finalOut := strings.TrimSpace(*outPath)
	if len(pos) > 1 {
		return fmt.Errorf("unexpected arguments: %s (try: collie backup --help)", strings.Join(pos, " "))
	}
	if len(pos) == 1 {
		if finalOut != "" {
			return fmt.Errorf("specify output path via --out OR positional argument, not both")
		}
		finalOut = strings.TrimSpace(pos[0])
	}

	res, err := CreateHubBackup(context.Background(), BackupOptions{
		Dir:            strings.TrimSpace(*dir),
		OutPath:        finalOut,
		IncludeSecrets: *includeSecrets,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		raw, err := json.Marshal(res)
		if err != nil {
			return err
		}
		return writeCLIJSONLine(stdout, raw)
	}
	return writeBackupCLIOutput(stdout, res)
}

func writeBackupCLIOutput(out io.Writer, res *BackupResult) error {
	fmt.Fprintf(out, "Backup created: %s (%s, mode 0600)\n", res.ArchivePath, formatBackupBytes(res.ArchiveBytes))
	fmt.Fprintf(out, "  Source:  %s\n", res.SourceDir)
	if res.HubID != "" {
		name := orStr(res.HubName, "(unnamed)")
		fmt.Fprintf(out, "  Hub:     %s (%s)\n", name, res.HubID)
	}
	fmt.Fprintf(out, "  Content: %d files (herd.db %s, entries=%d, workers=%d, peers=%d)\n",
		res.FileCount, formatBackupBytes(res.DBBytes), res.EntryCount, res.WorkerCount, res.PeerCount)
	if res.IncludeSecrets {
		fmt.Fprintln(out, "  Secrets: INCLUDED (secrets.json / token / hubs.json) — store and transfer securely")
	} else if len(res.ExcludedSecrets) > 0 {
		fmt.Fprintf(out, "  Secrets: protected/excluded (%s)\n", strings.Join(res.ExcludedSecrets, ", "))
	} else {
		fmt.Fprintln(out, "  Secrets: none present (excluded by default)")
	}
	if len(res.RedactedHubs) > 0 {
		fmt.Fprintf(out, "  Hubs:    %d remote hub(s) recorded with tokens redacted\n", len(res.RedactedHubs))
	}
	if res.PeerCount > 0 {
		if res.IncludeSecrets {
			fmt.Fprintln(out)
			fmt.Fprintln(out, "Next steps to move this Hub to a new machine:")
			fmt.Fprintf(out, "  1. Copy %s to the new machine\n", res.ArchivePath)
			fmt.Fprintf(out, "  2. On the new machine (Hub stopped): collie restore %s --adopt\n", res.ArchivePath)
			fmt.Fprintln(out, "  3. Start the new Hub, then notify pals: collie peer migrate")
		} else {
			fmt.Fprintf(out, "\nNote: %d paired pal(s) exist, but secrets.json was excluded. For seamless Hub migration without re-pairing pals, re-run with `--include-secrets`.\n", res.PeerCount)
		}
	}
	return nil
}

func runRestoreCLI(args []string, stdout, stderr io.Writer) error {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 || isCLIHelpToken(args[0]) {
		_, err := fmt.Fprint(stdout, restoreUsageText)
		return err
	}
	fs := newCLIFlagSet("restore", stdout, stderr, restoreUsageText)
	dryRun := fs.Bool("dry-run", false, "verify manifest + SHA-256 and preview restore plan without writing")
	force := fs.Bool("force", false, "auto-backup existing target state and overwrite")
	adopt := fs.Bool("adopt", false, "adopt restored herd.db for target COLLIE_HOME")
	adoptSock := fs.String("socket", "", "optional HERDR_SOCKET_PATH to bind with --adopt")
	dir := fs.String("dir", "", "target Collie Hub data directory (default: COLLIE_HOME or ~/.collie)")
	asJSON := fs.Bool("json", false, "output machine-readable JSON")
	reordered := reorderKnownFlagsFirst(
		args,
		map[string]bool{"dir": true, "socket": true},
		map[string]bool{"dry-run": true, "force": true, "adopt": true, "json": true, "h": true, "help": true},
	)
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(*adoptSock) != "" && !*adopt {
		return fmt.Errorf("--socket requires --adopt")
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("backup archive path is required (usage: collie restore <archive> [--dry-run] [--force] [--adopt])")
	}

	res, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         strings.TrimSpace(*dir),
		ArchivePath: strings.TrimSpace(fs.Arg(0)),
		DryRun:      *dryRun,
		Force:       *force,
		Adopt:       *adopt,
		AdoptSocket: strings.TrimSpace(*adoptSock),
	})
	if err != nil {
		return err
	}
	if *asJSON {
		raw, err := json.Marshal(res)
		if err != nil {
			return err
		}
		return writeCLIJSONLine(stdout, raw)
	}
	return writeRestoreCLIOutput(stdout, res)
}

func writeRestoreCLIOutput(out io.Writer, res *RestoreResult) error {
	if res.DryRun {
		fmt.Fprintf(out, "Dry-run verified: %s (%d files SHA-256 OK)\n", res.ArchivePath, res.VerifiedFiles)
	} else {
		fmt.Fprintf(out, "Restore completed: %s -> %s (%d files verified & restored)\n", res.ArchivePath, res.TargetDir, res.VerifiedFiles)
	}
	if res.HubID != "" {
		name := orStr(res.HubName, "(unnamed)")
		fmt.Fprintf(out, "  Hub:       %s (%s · peers=%d)\n", name, res.HubID, res.PeerCount)
	}
	fmt.Fprintf(out, "  Created:   %s (collie %s)\n", res.ManifestCreatedAt.Format("2006-01-02 15:04:05 UTC"), orStr(res.ManifestCollieVer, "unknown"))
	fmt.Fprintf(out, "  Target:    %s\n", res.TargetDir)
	if res.DryRun {
		if res.HubRunning {
			fmt.Fprintf(out, "  Hub state: RUNNING (%s) — stop Hub before restoring\n", res.HubHolder)
		} else {
			fmt.Fprintln(out, "  Hub state: stopped (safe to restore)")
		}
		if res.TargetHasData {
			fmt.Fprintf(out, "  Existing:  %s (requires --force; will auto-backup first)\n", strings.Join(res.ExistingItems, ", "))
		} else {
			fmt.Fprintln(out, "  Existing:  none (clean directory)")
		}
	} else if res.PreRestoreBackup != "" {
		fmt.Fprintf(out, "  Backup:    %s\n", res.PreRestoreBackup)
	}

	switch {
	case len(res.SecretsRestored) > 0:
		fmt.Fprintf(out, "  Secrets:   %s (mode 0600)\n", strings.Join(res.SecretsRestored, ", "))
	case len(res.SecretsPreserved) > 0:
		fmt.Fprintf(out, "  Secrets:   archive excluded secrets; kept existing local %s\n", strings.Join(res.SecretsPreserved, ", "))
	case len(res.ExcludedSecrets) > 0:
		fmt.Fprintf(out, "  Secrets:   excluded from archive (%s)\n", strings.Join(res.ExcludedSecrets, ", "))
	}

	if res.Adopted {
		fmt.Fprintf(out, "  Binding:   adopted for %s\n", res.TargetDir)
	} else if res.BindingMismatch {
		fmt.Fprintf(out, "  Binding:   bound to %s (differs from %s) — pass --adopt or start Hub with `collie --adopt`\n", res.PreviousBindingHome, res.TargetDir)
	}

	if res.DryRun {
		fmt.Fprintf(out, "  Files (%d):\n", len(res.RestoredFiles))
		for _, f := range res.RestoredFiles {
			fmt.Fprintf(out, "    - %s\n", f)
		}
	}

	if !res.DryRun && res.PeerMigrateSuggested {
		fmt.Fprintln(out)
		if res.PeerTokensReady {
			fmt.Fprintf(out, "Next: start the Hub, then run `collie peer migrate` to update %d pal(s) to this Hub's new address.\n", res.PeerCount)
			fmt.Fprintln(out, "      (If any NAT pals poll the old Hub, run `collie peer migrate --addr <new_hub_url>` on the old Hub before shutting it down.)")
		} else {
			fmt.Fprintf(out, "Warning: %d pal(s) were restored in herd.db, but peer outbound tokens are missing from secrets.json.\n", res.PeerCount)
			fmt.Fprintln(out, "         Re-backup with `collie backup --include-secrets` and restore for automatic `collie peer migrate`, or re-pair.")
		}
	}
	return nil
}

func formatBackupBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
