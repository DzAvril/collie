package collie

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	backupFormatVersion     = 1
	backupManifestFilename  = "manifest.json"
	backupMaxFiles          = 20000
	backupMaxManifestBytes  = 16 << 20 // 16 MiB
	backupMaxRegularBytes   = 64 << 20 // 64 MiB per non-DB file
	backupMaxDBBytes        = 4 << 30  // 4 GiB max herd.db
	backupMaxTotalBytes     = 8 << 30  // 8 GiB total uncompressed
	backupSnapshotAttempts  = 3
	backupSnapshotTimeout   = 2 * time.Minute
	backupPreRestoreSubdir  = "backups"
	backupArchiveFilePrefix = "collie-backup-"
)

// BackupManifest is stored inside every backup archive as manifest.json and
// authenticates every bundled file's exact size and SHA-256 digest.
type BackupManifest struct {
	FormatVersion   int                  `json:"format_version"`
	CreatedAt       time.Time            `json:"created_at"`
	CollieVersion   string               `json:"collie_version"`
	HubID           string               `json:"hub_id,omitempty"`
	HubName         string               `json:"hub_name,omitempty"`
	PeerCount       int                  `json:"peer_count,omitempty"`
	EntryCount      int                  `json:"entry_count,omitempty"`
	WorkerCount     int                  `json:"worker_count,omitempty"`
	SourceBinding   *hubDBBinding        `json:"source_binding,omitempty"`
	IncludeSecrets  bool                 `json:"include_secrets"`
	ExcludedSecrets []string             `json:"excluded_secrets,omitempty"`
	RedactedHubs    []BackupRedactedHub  `json:"redacted_hubs,omitempty"`
	Files           []BackupManifestFile `json:"files"`
}

// BackupRedactedHub records non-sensitive metadata for remote hubs listed in
// hubs.json when --include-secrets is false (tokens are strictly omitted).
type BackupRedactedHub struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// BackupManifestFile records one verified file inside a backup archive.
type BackupManifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Secret bool   `json:"secret,omitempty"`
}

// BackupOptions configures CreateHubBackup.
type BackupOptions struct {
	Dir            string    // Collie data directory (defaults to collieDir())
	OutPath        string    // Output archive path or directory (defaults to ./collie-backup-YYYYMMDD-HHMMSS.zip)
	IncludeSecrets bool      // Include secrets.json, token, and hubs.json
	Now            time.Time // Optional deterministic clock
}

// BackupResult summarizes a completed hub backup.
type BackupResult struct {
	OK              bool                `json:"ok"`
	ArchivePath     string              `json:"archive_path"`
	ArchiveBytes    int64               `json:"archive_bytes"`
	SourceDir       string              `json:"source_dir"`
	FileCount       int                 `json:"file_count"`
	DBBytes         int64               `json:"db_bytes"`
	HubID           string              `json:"hub_id,omitempty"`
	HubName         string              `json:"hub_name,omitempty"`
	PeerCount       int                 `json:"peer_count,omitempty"`
	EntryCount      int                 `json:"entry_count,omitempty"`
	WorkerCount     int                 `json:"worker_count,omitempty"`
	IncludeSecrets  bool                `json:"include_secrets"`
	ExcludedSecrets []string            `json:"excluded_secrets,omitempty"`
	RedactedHubs    []BackupRedactedHub `json:"redacted_hubs,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
}

// RestoreOptions configures RestoreHubBackup.
type RestoreOptions struct {
	Dir         string    // Target Collie data directory (defaults to collieDir())
	ArchivePath string    // Path to backup .zip archive
	DryRun      bool      // Verify and preview without mutating target directory
	Force       bool      // Auto-backup existing target state and overwrite (never bypasses running-Hub guard)
	Adopt       bool      // Rebind kv["hub_binding"] to target Dir and clear stale pending peer rebinds
	AdoptSocket string    // Optional HERDR_SOCKET_PATH to record with --adopt (empty lets Hub backfill on first boot)
	Now         time.Time // Optional deterministic clock
}

// RestoreResult summarizes a dry-run preview or completed restore.
type RestoreResult struct {
	OK                   bool                `json:"ok"`
	DryRun               bool                `json:"dry_run"`
	ArchivePath          string              `json:"archive_path"`
	TargetDir            string              `json:"target_dir"`
	VerifiedFiles        int                 `json:"verified_files"`
	RestoredFiles        []string            `json:"restored_files"`
	HubRunning           bool                `json:"hub_running"`
	HubHolder            string              `json:"hub_holder,omitempty"`
	TargetHasData        bool                `json:"target_has_data"`
	ExistingItems        []string            `json:"existing_items,omitempty"`
	PreRestoreBackup     string              `json:"pre_restore_backup,omitempty"`
	IncludeSecrets       bool                `json:"include_secrets"`
	SecretsRestored      []string            `json:"secrets_restored,omitempty"`
	SecretsPreserved     []string            `json:"secrets_preserved,omitempty"`
	ExcludedSecrets      []string            `json:"excluded_secrets,omitempty"`
	RedactedHubs         []BackupRedactedHub `json:"redacted_hubs,omitempty"`
	HubID                string              `json:"hub_id,omitempty"`
	HubName              string              `json:"hub_name,omitempty"`
	PeerCount            int                 `json:"peer_count,omitempty"`
	PeerTokensReady      bool                `json:"peer_tokens_ready,omitempty"`
	Adopted              bool                `json:"adopted,omitempty"`
	BindingMismatch      bool                `json:"binding_mismatch,omitempty"`
	PreviousBindingHome  string              `json:"previous_binding_home,omitempty"`
	ManifestCreatedAt    time.Time           `json:"manifest_created_at"`
	ManifestCollieVer    string              `json:"manifest_collie_version,omitempty"`
	PeerMigrateSuggested bool                `json:"peer_migrate_suggested,omitempty"`
}

type backupDBMetadata struct {
	HubID       string
	HubName     string
	PeerCount   int
	EntryCount  int
	WorkerCount int
	Binding     *hubDBBinding
}

func backupArchiveFilename(now time.Time) string {
	return backupArchiveFilePrefix + now.Format("20060102-150405") + ".zip"
}

func resolveBackupOutPath(raw string, now time.Time) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return filepath.Abs(backupArchiveFilename(now))
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		return filepath.Abs(filepath.Join(p, backupArchiveFilename(now)))
	}
	return filepath.Abs(p)
}

func isBackupSecretFile(rel string) bool {
	switch rel {
	case "secrets.json", "token", "hubs.json":
		return true
	default:
		return false
	}
}

func isBackupExcludedName(name string) bool {
	if name == ".keep" {
		return false
	}
	return isHiddenOrTempName(name)
}

func isSafeSingleFilename(name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return false
	}
	return !isBackupExcludedName(name)
}

func validateBackupArchivePath(raw string, allowSecrets bool) (string, bool, error) {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return "", false, errors.New("archive entry has empty or NUL path")
	}
	if strings.ContainsRune(raw, '\\') {
		return "", false, fmt.Errorf("archive entry contains backslash: %q", raw)
	}
	if strings.HasPrefix(raw, "/") || (len(raw) >= 2 && isASCIIAlpha(raw[0]) && raw[1] == ':') {
		return "", false, fmt.Errorf("archive entry uses absolute path: %q", raw)
	}
	clean := path.Clean(raw)
	if clean != raw || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false, fmt.Errorf("archive entry path is not canonical or escapes root: %q", raw)
	}
	segs := strings.Split(clean, "/")
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." {
			return "", false, fmt.Errorf("archive entry contains traversal segment: %q", raw)
		}
	}

	if isBackupSecretFile(clean) {
		if !allowSecrets {
			return "", false, fmt.Errorf("archive contains secret file %q while manifest include_secrets is false", clean)
		}
		return clean, true, nil
	}

	switch {
	case clean == "herd.db", clean == "router/memory.md", clean == "custom.css":
		return clean, false, nil
	case strings.HasPrefix(clean, "router/memory/"):
		for _, seg := range segs[2:] {
			if isBackupExcludedName(seg) {
				return "", false, fmt.Errorf("archive contains disallowed hidden/temp memory path: %q", raw)
			}
		}
		return clean, false, nil
	case strings.HasPrefix(clean, "router/dreams/"):
		for _, seg := range segs[2:] {
			if isBackupExcludedName(seg) {
				return "", false, fmt.Errorf("archive contains disallowed hidden/temp dream path: %q", raw)
			}
		}
		return clean, false, nil
	case len(segs) == 2 && (segs[0] == "agents" || segs[0] == "providers"):
		if !isSafeSingleFilename(segs[1]) {
			return "", false, fmt.Errorf("archive contains disallowed config filename: %q", raw)
		}
		return clean, false, nil
	case len(segs) == 3 && segs[0] == "plugins" && segs[2] == "config.json":
		if !localPluginIDRe.MatchString(segs[1]) {
			return "", false, fmt.Errorf("archive contains disallowed plugin id: %q", raw)
		}
		return clean, false, nil
	default:
		return "", false, fmt.Errorf("archive contains disallowed path: %q", raw)
	}
}

func isSQLiteRetryableErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "SQLITE_BUSY") ||
		strings.Contains(msg, "SQLITE_LOCKED") ||
		strings.Contains(msg, "DATABASE IS LOCKED") ||
		strings.Contains(msg, "DATABASE TABLE IS LOCKED")
}

// snapshotSQLiteOnline creates a consistent, standalone SQLite copy of srcPath
// at dstPath using VACUUM INTO. It works safely even while a live Collie Hub
// is actively writing to srcPath in WAL mode (never cold-copies WAL/SHM files)
// and verifies the resulting snapshot with PRAGMA integrity_check.
func snapshotSQLiteOnline(ctx context.Context, srcPath, dstPath string) error {
	fi, err := os.Lstat(srcPath)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return fmt.Errorf("database path %s is not a regular file", srcPath)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, backupSnapshotTimeout)
	defer cancel()

	// Open the source DB with a generous busy_timeout without running schema or
	// migrations. In WAL mode, VACUUM INTO takes a consistent read snapshot
	// concurrently with active writers and writes a self-contained database.
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(10000)", srcPath)
	var lastErr error
	for attempt := 0; attempt < backupSnapshotAttempts; attempt++ {
		_ = os.Remove(dstPath)
		_ = os.Remove(dstPath + "-wal")
		_ = os.Remove(dstPath + "-shm")
		_ = os.Remove(dstPath + "-journal")

		srcDB, openErr := openGuardedSQLiteDB(dsn)
		if openErr != nil {
			lastErr = fmt.Errorf("open source db: %w", openErr)
			break
		}
		srcDB.SetMaxOpenConns(1)
		_, execErr := srcDB.ExecContext(ctx, `VACUUM INTO ?`, dstPath)
		_ = srcDB.Close()
		if execErr == nil {
			lastErr = nil
			break
		}
		lastErr = execErr
		if !isSQLiteRetryableErr(execErr) || attempt+1 >= backupSnapshotAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("online sqlite snapshot canceled: %w", ctx.Err())
		case <-time.After(time.Duration(attempt+1) * 150 * time.Millisecond):
		}
	}
	if lastErr != nil {
		_ = os.Remove(dstPath)
		return fmt.Errorf("online sqlite snapshot (VACUUM INTO): %w", lastErr)
	}
	if err := os.Chmod(dstPath, 0o600); err != nil {
		return fmt.Errorf("chmod snapshot db: %w", err)
	}
	if err := verifySQLiteIntegrity(dstPath); err != nil {
		_ = os.Remove(dstPath)
		return fmt.Errorf("verify snapshot db integrity: %w", err)
	}
	return nil
}

func verifySQLiteIntegrity(dbPath string) error {
	db, err := openGuardedSQLiteDB(fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)", dbPath))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	rows, err := db.Query(`PRAGMA integrity_check`)
	if err != nil {
		return fmt.Errorf("PRAGMA integrity_check: %w", err)
	}
	defer rows.Close()
	var results []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return err
		}
		results = append(results, strings.TrimSpace(line))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(results) != 1 || !strings.EqualFold(results[0], "ok") {
		return fmt.Errorf("sqlite integrity_check failed: %s", strings.Join(results, "; "))
	}
	return nil
}

func readBackupDBMetadata(dbPath string) (backupDBMetadata, error) {
	var meta backupDBMetadata
	db, err := openGuardedSQLiteDB(fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)", dbPath))
	if err != nil {
		return meta, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	var v string
	if db.QueryRow(`SELECT v FROM kv WHERE k = 'hub_id'`).Scan(&v) == nil {
		meta.HubID = strings.TrimSpace(v)
	}
	v = ""
	if db.QueryRow(`SELECT v FROM kv WHERE k = 'peer_hub_name'`).Scan(&v) == nil {
		meta.HubName = strings.TrimSpace(v)
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM peers WHERE status IN ('active', 'paused', 'auth_failed')`).Scan(&meta.PeerCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM entries`).Scan(&meta.EntryCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM workers`).Scan(&meta.WorkerCount)
	if b, ok, err := loadHubDBBinding(db); err == nil && ok {
		bc := b
		meta.Binding = &bc
	}
	return meta, nil
}

type backupSourceItem struct {
	rel    string
	abs    string
	mod    time.Time
	secret bool
}

func collectBackupTree(rootDir, prefix string, out *[]backupSourceItem) error {
	fi, err := os.Lstat(rootDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return nil
	}
	return filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if p == rootDir {
			return nil
		}
		name := d.Name()
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if isBackupExcludedName(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || isBackupExcludedName(name) {
			return nil
		}
		lfi, err := os.Lstat(p)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !lfi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return err
		}
		relSlash := prefix + "/" + filepath.ToSlash(rel)
		if _, _, verr := validateBackupArchivePath(relSlash, false); verr != nil {
			return nil
		}
		*out = append(*out, backupSourceItem{
			rel: relSlash,
			abs: p,
			mod: lfi.ModTime(),
		})
		return nil
	})
}

func collectBackupSingleDir(dir, prefix string, out *[]backupSourceItem) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, de := range entries {
		if de.IsDir() || de.Type()&os.ModeSymlink != 0 || !de.Type().IsRegular() {
			continue
		}
		name := de.Name()
		if !isSafeSingleFilename(name) {
			continue
		}
		full := filepath.Join(dir, name)
		lfi, err := os.Lstat(full)
		if err != nil || !lfi.Mode().IsRegular() {
			continue
		}
		*out = append(*out, backupSourceItem{
			rel: prefix + "/" + name,
			abs: full,
			mod: lfi.ModTime(),
		})
	}
	return nil
}

func collectBackupPluginConfigs(pluginsRoot string, out *[]backupSourceItem) error {
	fi, err := os.Lstat(pluginsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(pluginsRoot)
	if err != nil {
		return err
	}
	for _, de := range entries {
		if !de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			continue
		}
		id := de.Name()
		if !localPluginIDRe.MatchString(id) {
			continue
		}
		cfgPath := filepath.Join(pluginsRoot, id, "config.json")
		lfi, err := os.Lstat(cfgPath)
		if err != nil || lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
			continue
		}
		*out = append(*out, backupSourceItem{
			rel: "plugins/" + id + "/config.json",
			abs: cfgPath,
			mod: lfi.ModTime(),
		})
	}
	return nil
}

func addRegularFileIfPresent(absPath, relPath string, secret bool, out *[]backupSourceItem) bool {
	lfi, err := os.Lstat(absPath)
	if err != nil || lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
		return false
	}
	*out = append(*out, backupSourceItem{
		rel:    relPath,
		abs:    absPath,
		mod:    lfi.ModTime(),
		secret: secret,
	})
	return true
}

func redactHubsSummary(hubsPath string) []BackupRedactedHub {
	lfi, err := os.Lstat(hubsPath)
	if err != nil || lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
		return nil
	}
	hs := loadHubs(hubsPath)
	if len(hs) == 0 {
		return nil
	}
	out := make([]BackupRedactedHub, 0, len(hs))
	for _, h := range hs {
		out = append(out, BackupRedactedHub{
			Key:  strings.TrimSpace(h.Key),
			Name: strings.TrimSpace(h.Name),
			URL:  strings.TrimSpace(h.URL),
		})
	}
	return out
}

func fileNonEmptyRegular(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular() && fi.Size() > 0
}

func writeFileToBackupZip(zw *zip.Writer, it backupSourceItem) (BackupManifestFile, error) {
	f, err := os.Open(it.abs)
	if err != nil {
		return BackupManifestFile{}, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return BackupManifestFile{}, err
	}
	if !st.Mode().IsRegular() {
		return BackupManifestFile{}, fmt.Errorf("%s is not a regular file", it.rel)
	}

	fh := &zip.FileHeader{
		Name:     it.rel,
		Method:   zip.Deflate,
		Modified: it.mod.UTC(),
	}
	fh.SetMode(0o600)
	ew, err := zw.CreateHeader(fh)
	if err != nil {
		return BackupManifestFile{}, err
	}

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(ew, h), f)
	if err != nil {
		return BackupManifestFile{}, err
	}
	return BackupManifestFile{
		Path:   it.rel,
		Size:   n,
		SHA256: hex.EncodeToString(h.Sum(nil)),
		Secret: it.secret,
	}, nil
}

// CreateHubBackup creates an atomic, 0600, manifest+SHA-256 verified backup
// archive of a Collie Hub directory. It snapshots herd.db online via SQLite
// VACUUM INTO so it is safe to run while the Hub is live and writing in WAL
// mode. Sensitive credentials (secrets.json, token, hubs.json) are excluded
// and clearly redacted by default unless opts.IncludeSecrets is true.
func CreateHubBackup(ctx context.Context, opts BackupOptions) (*BackupResult, error) {
	srcDir := strings.TrimSpace(opts.Dir)
	if srcDir == "" {
		srcDir = collieDir()
	}
	if abs, err := filepath.Abs(srcDir); err == nil {
		srcDir = abs
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	dbPath := filepath.Join(srcDir, "herd.db")
	if _, err := os.Lstat(dbPath); err != nil {
		if os.IsNotExist(err) {
			if _, nodeErr := os.Stat(filepath.Join(srcDir, "node.json")); nodeErr == nil {
				return nil, fmt.Errorf("no herd.db in %s (this looks like a remote node; run `collie backup` on the Hub machine or pass --dir)", srcDir)
			}
			return nil, fmt.Errorf("no herd.db found in %s (is this a Collie Hub data directory?)", srcDir)
		}
		return nil, err
	}

	outPath, err := resolveBackupOutPath(opts.OutPath, now)
	if err != nil {
		return nil, err
	}
	outParent := filepath.Dir(outPath)
	if err := os.MkdirAll(outParent, 0o700); err != nil {
		return nil, fmt.Errorf("create backup parent dir %s: %w", outParent, err)
	}

	// Stage the online SQLite snapshot inside a private 0700 temp directory.
	workDir, err := os.MkdirTemp(outParent, ".collie-backup-work-*")
	if err != nil {
		return nil, fmt.Errorf("create backup work dir: %w", err)
	}
	defer os.RemoveAll(workDir)
	if err := os.Chmod(workDir, 0o700); err != nil {
		return nil, err
	}

	snapDBPath := filepath.Join(workDir, "herd.db")
	if err := snapshotSQLiteOnline(ctx, dbPath, snapDBPath); err != nil {
		return nil, err
	}
	snapFI, err := os.Stat(snapDBPath)
	if err != nil {
		return nil, err
	}
	dbMeta, err := readBackupDBMetadata(snapDBPath)
	if err != nil {
		return nil, fmt.Errorf("inspect snapshot db metadata: %w", err)
	}

	items := []backupSourceItem{{
		rel: "herd.db",
		abs: snapDBPath,
		mod: now,
	}}

	routerDir := filepath.Join(srcDir, "router")
	if err := collectBackupTree(filepath.Join(routerDir, "memory"), "router/memory", &items); err != nil {
		return nil, fmt.Errorf("scan router/memory: %w", err)
	}
	if err := collectBackupTree(filepath.Join(routerDir, "dreams"), "router/dreams", &items); err != nil {
		return nil, fmt.Errorf("scan router/dreams: %w", err)
	}
	addRegularFileIfPresent(filepath.Join(routerDir, "memory.md"), "router/memory.md", false, &items)
	addRegularFileIfPresent(filepath.Join(srcDir, customCSSFileName), customCSSFileName, false, &items)
	if err := collectBackupSingleDir(filepath.Join(srcDir, "agents"), "agents", &items); err != nil {
		return nil, fmt.Errorf("scan agents: %w", err)
	}
	if err := collectBackupSingleDir(filepath.Join(srcDir, "providers"), "providers", &items); err != nil {
		return nil, fmt.Errorf("scan providers: %w", err)
	}
	if err := collectBackupPluginConfigs(filepath.Join(srcDir, "plugins"), &items); err != nil {
		return nil, fmt.Errorf("scan plugins: %w", err)
	}

	var excludedSecrets []string
	var redactedHubs []BackupRedactedHub
	secretFiles := []string{"secrets.json", "token", "hubs.json"}
	for _, sf := range secretFiles {
		full := filepath.Join(srcDir, sf)
		if !fileNonEmptyRegular(full) {
			continue
		}
		if opts.IncludeSecrets {
			addRegularFileIfPresent(full, sf, true, &items)
		} else {
			excludedSecrets = append(excludedSecrets, sf)
			if sf == "hubs.json" {
				redactedHubs = redactHubsSummary(full)
			}
		}
	}

	sort.Slice(items, func(i, j int) bool { return items[i].rel < items[j].rel })
	if len(items) > backupMaxFiles {
		return nil, fmt.Errorf("backup contains too many files (%d > %d)", len(items), backupMaxFiles)
	}

	tmpFile, err := os.CreateTemp(outParent, ".collie-backup-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temp backup file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return nil, err
	}

	zw := zip.NewWriter(tmpFile)
	manifestFiles := make([]BackupManifestFile, 0, len(items))
	for _, it := range items {
		mf, err := writeFileToBackupZip(zw, it)
		if err != nil {
			_ = zw.Close()
			_ = tmpFile.Close()
			return nil, fmt.Errorf("pack %s: %w", it.rel, err)
		}
		manifestFiles = append(manifestFiles, mf)
	}

	manifest := BackupManifest{
		FormatVersion:   backupFormatVersion,
		CreatedAt:       now,
		CollieVersion:   version,
		HubID:           dbMeta.HubID,
		HubName:         dbMeta.HubName,
		PeerCount:       dbMeta.PeerCount,
		EntryCount:      dbMeta.EntryCount,
		WorkerCount:     dbMeta.WorkerCount,
		SourceBinding:   dbMeta.Binding,
		IncludeSecrets:  opts.IncludeSecrets,
		ExcludedSecrets: excludedSecrets,
		RedactedHubs:    redactedHubs,
		Files:           manifestFiles,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		_ = tmpFile.Close()
		return nil, err
	}
	manifestBytes = append(manifestBytes, '\n')
	mfHeader := &zip.FileHeader{
		Name:     backupManifestFilename,
		Method:   zip.Deflate,
		Modified: now,
	}
	mfHeader.SetMode(0o600)
	mw, err := zw.CreateHeader(mfHeader)
	if err != nil {
		_ = zw.Close()
		_ = tmpFile.Close()
		return nil, err
	}
	if _, err := mw.Write(manifestBytes); err != nil {
		_ = zw.Close()
		_ = tmpFile.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		_ = tmpFile.Close()
		return nil, err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return nil, err
	}
	if err := tmpFile.Close(); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return nil, err
	}
	cleanupTmp = false

	outFI, err := os.Stat(outPath)
	if err != nil {
		return nil, err
	}
	return &BackupResult{
		OK:              true,
		ArchivePath:     outPath,
		ArchiveBytes:    outFI.Size(),
		SourceDir:       srcDir,
		FileCount:       len(manifestFiles),
		DBBytes:         snapFI.Size(),
		HubID:           manifest.HubID,
		HubName:         manifest.HubName,
		PeerCount:       manifest.PeerCount,
		EntryCount:      manifest.EntryCount,
		WorkerCount:     manifest.WorkerCount,
		IncludeSecrets:  manifest.IncludeSecrets,
		ExcludedSecrets: manifest.ExcludedSecrets,
		RedactedHubs:    manifest.RedactedHubs,
		CreatedAt:       now,
	}, nil
}

// ---------------------------------------------------------------- Archive Verification & Restore

type verifiedBackupArchive struct {
	manifest BackupManifest
	entries  map[string]*zip.File
}

func inspectAndVerifyBackupArchive(archivePath string) (*BackupManifest, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open backup archive %s: %w", archivePath, err)
	}
	defer zr.Close()

	va, err := verifyBackupZipReader(&zr.Reader)
	if err != nil {
		return nil, err
	}
	return &va.manifest, nil
}

func verifyBackupZipReader(zr *zip.Reader) (*verifiedBackupArchive, error) {
	if len(zr.File) == 0 {
		return nil, errors.New("backup archive is empty")
	}
	if len(zr.File) > backupMaxFiles+1 {
		return nil, fmt.Errorf("backup archive has too many entries (%d > %d)", len(zr.File), backupMaxFiles+1)
	}

	var manifestFile *zip.File
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		mode := f.Mode()
		unixType := (f.ExternalAttrs >> 16) & 0o170000
		if mode&fs.ModeSymlink != 0 || unixType == 0o120000 {
			return nil, fmt.Errorf("backup archive contains forbidden symlink: %q", f.Name)
		}
		if mode&(fs.ModeDevice|fs.ModeCharDevice|fs.ModeNamedPipe|fs.ModeSocket) != 0 {
			return nil, fmt.Errorf("backup archive contains forbidden special file: %q", f.Name)
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			rawDir := strings.TrimSuffix(f.Name, "/")
			if strings.ContainsRune(f.Name, 0) || strings.ContainsRune(f.Name, '\\') || strings.HasPrefix(f.Name, "/") || (len(rawDir) >= 2 && isASCIIAlpha(rawDir[0]) && rawDir[1] == ':') {
				return nil, fmt.Errorf("backup archive contains disallowed directory path: %q", f.Name)
			}
			for _, seg := range strings.Split(rawDir, "/") {
				if seg == ".." {
					return nil, fmt.Errorf("backup archive contains traversal directory path: %q", f.Name)
				}
			}
			if f.UncompressedSize64 > 0 {
				return nil, fmt.Errorf("backup archive contains non-empty directory entry: %q", f.Name)
			}
			continue
		}
		if _, dup := byName[f.Name]; dup {
			return nil, fmt.Errorf("backup archive contains duplicate entry: %q", f.Name)
		}
		byName[f.Name] = f
		if f.Name == backupManifestFilename {
			manifestFile = f
		}
	}
	if manifestFile == nil {
		return nil, errors.New("backup archive is missing manifest.json")
	}
	if manifestFile.UncompressedSize64 > backupMaxManifestBytes {
		return nil, errors.New("manifest.json exceeds size limit")
	}
	mrc, err := manifestFile.Open()
	if err != nil {
		return nil, fmt.Errorf("read manifest.json: %w", err)
	}
	mRaw, readErr := io.ReadAll(io.LimitReader(mrc, backupMaxManifestBytes+1))
	_ = mrc.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read manifest.json: %w", readErr)
	}
	if int64(len(mRaw)) > backupMaxManifestBytes {
		return nil, errors.New("manifest.json exceeds size limit")
	}

	var manifest BackupManifest
	if err := json.Unmarshal(mRaw, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest.json: %w", err)
	}
	if manifest.FormatVersion != backupFormatVersion {
		return nil, fmt.Errorf("unsupported backup format_version %d (expected %d)", manifest.FormatVersion, backupFormatVersion)
	}
	if manifest.CreatedAt.IsZero() {
		return nil, errors.New("manifest.json missing created_at timestamp")
	}
	if len(manifest.Files) == 0 {
		return nil, errors.New("manifest.json lists no files")
	}
	if len(manifest.Files) > backupMaxFiles {
		return nil, fmt.Errorf("manifest.json lists too many files (%d > %d)", len(manifest.Files), backupMaxFiles)
	}

	declared := make(map[string]BackupManifestFile, len(manifest.Files))
	hasDB := false
	var totalBytes int64
	for _, mf := range manifest.Files {
		clean, isSecret, err := validateBackupArchivePath(mf.Path, manifest.IncludeSecrets)
		if err != nil {
			return nil, fmt.Errorf("manifest validation failed: %w", err)
		}
		if clean != mf.Path {
			return nil, fmt.Errorf("manifest contains non-canonical path: %q", mf.Path)
		}
		if isSecret && !mf.Secret {
			return nil, fmt.Errorf("manifest secret file %q missing secret flag", mf.Path)
		}
		if _, dup := declared[mf.Path]; dup {
			return nil, fmt.Errorf("manifest contains duplicate file entry: %q", mf.Path)
		}
		if mf.Size < 0 {
			return nil, fmt.Errorf("manifest entry %q has negative size", mf.Path)
		}
		maxFileBytes := int64(backupMaxRegularBytes)
		if mf.Path == "herd.db" {
			hasDB = true
			maxFileBytes = backupMaxDBBytes
		}
		if mf.Size > maxFileBytes {
			return nil, fmt.Errorf("manifest entry %q exceeds size limit (%d > %d)", mf.Path, mf.Size, maxFileBytes)
		}
		totalBytes += mf.Size
		if totalBytes > backupMaxTotalBytes {
			return nil, fmt.Errorf("backup total size exceeds safety limit (%d bytes)", backupMaxTotalBytes)
		}
		sumHex := strings.ToLower(strings.TrimSpace(mf.SHA256))
		if len(sumHex) != sha256.Size*2 {
			return nil, fmt.Errorf("manifest entry %q has invalid sha256 digest", mf.Path)
		}
		if _, err := hex.DecodeString(sumHex); err != nil {
			return nil, fmt.Errorf("manifest entry %q has invalid sha256 hex", mf.Path)
		}
		mf.SHA256 = sumHex
		declared[mf.Path] = mf
	}
	if !hasDB {
		return nil, errors.New("backup manifest is missing required herd.db entry")
	}

	// Reject any archive entry not listed in manifest.json.
	for name := range byName {
		if name == backupManifestFilename {
			continue
		}
		if _, ok := declared[name]; !ok {
			return nil, fmt.Errorf("backup archive contains undeclared file not in manifest.json: %q", name)
		}
	}

	// Verify every manifest file exists in the archive and matches size + SHA-256.
	entries := make(map[string]*zip.File, len(declared))
	for _, mf := range manifest.Files {
		zf, ok := byName[mf.Path]
		if !ok {
			return nil, fmt.Errorf("backup archive is missing file declared in manifest.json: %q", mf.Path)
		}
		if err := verifyZipEntryDigest(zf, mf.Size, mf.SHA256); err != nil {
			return nil, fmt.Errorf("integrity check failed for %q: %w", mf.Path, err)
		}
		entries[mf.Path] = zf
	}

	return &verifiedBackupArchive{
		manifest: manifest,
		entries:  entries,
	}, nil
}

func verifyZipEntryDigest(zf *zip.File, expectedSize int64, expectedSHA256 string) error {
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(rc, expectedSize+1))
	if err != nil {
		return err
	}
	if n != expectedSize {
		return fmt.Errorf("size mismatch (got %d, manifest expects %d)", n, expectedSize)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != strings.ToLower(expectedSHA256) {
		return fmt.Errorf("sha256 mismatch (got %s, manifest expects %s)", got, expectedSHA256)
	}
	return nil
}

func probeHubRunningReadOnly(targetDir string) (running bool, holder string) {
	lockPath := filepath.Join(targetDir, hubLockFilename)
	if f, err := os.OpenFile(lockPath, os.O_RDWR, 0); err == nil {
		acquired, lockErr := tryLockHubFile(f)
		if lockErr == nil {
			if acquired {
				_ = unlockHubFile(f)
			} else {
				_ = f.Close()
				return true, readHubLockHolder(lockPath)
			}
		}
		_ = f.Close()
	}
	if pid, ok := readPositivePIDFile(filepath.Join(targetDir, "hub.pid")); ok && servicePIDAlive(pid) {
		return true, fmt.Sprintf("pid=%d (hub.pid)", pid)
	}
	return false, ""
}

func detectExistingTargetState(targetDir string) []string {
	var found []string
	check := func(rel string) {
		full := filepath.Join(targetDir, filepath.FromSlash(rel))
		if _, err := os.Lstat(full); err == nil {
			found = append(found, rel)
		}
	}
	check("herd.db")
	check("router/memory")
	check("router/dreams")
	check("router/memory.md")
	check("secrets.json")
	check("token")
	check("hubs.json")
	check(customCSSFileName)
	check("agents")
	check("providers")
	return found
}

func extractVerifiedZipEntryToFile(zf *zip.File, dstPath string, expectedSize int64, expectedSHA256 string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o700); err != nil {
		return err
	}
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(rc, expectedSize+1))
	syncErr := f.Sync()
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dstPath)
		return copyErr
	}
	if syncErr != nil {
		_ = os.Remove(dstPath)
		return syncErr
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return closeErr
	}
	if n != expectedSize {
		_ = os.Remove(dstPath)
		return fmt.Errorf("extracted size mismatch for %s: got %d want %d", zf.Name, n, expectedSize)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != strings.ToLower(expectedSHA256) {
		_ = os.Remove(dstPath)
		return fmt.Errorf("extracted sha256 mismatch for %s", zf.Name)
	}
	if !zf.Modified.IsZero() {
		_ = os.Chtimes(dstPath, zf.Modified, zf.Modified)
	}
	return os.Chmod(dstPath, 0o600)
}

// adoptRestoredSQLiteDB updates kv["hub_binding"] in a staged herd.db to bind
// cleanly to targetDir (and optional adoptSocket; empty lets Hub backfill its
// local herdr.sock on first boot) and clears stale pending peer rebinds from
// the old machine. Opens in rollback journal mode so zero WAL/SHM sidecar files
// are created.
func adoptRestoredSQLiteDB(dbPath, targetDir, adoptSocket string, now time.Time) error {
	db, err := openGuardedSQLiteDB(fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", dbPath))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	next := hubDBBinding{
		CollieHome:  canonicalBindingPath(targetDir),
		HerdrSocket: canonicalBindingPath(adoptSocket),
		UpdatedAt:   now.UTC(),
	}
	if err := saveHubDBBinding(db, next); err != nil {
		return fmt.Errorf("update hub_binding: %w", err)
	}
	// Clear stale outbound rebind retry entries queued for the old Hub's addresses
	// so the adopted Hub never piggybacks obsolete addresses before `collie peer migrate`.
	_, _ = db.Exec(`DELETE FROM kv WHERE k = ?`, peerRebindPendingKVKey)
	return nil
}

func checkPeerTokensReady(dbPath, dir string) bool {
	db, err := openGuardedSQLiteDB(fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)", dbPath))
	if err != nil {
		return false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	rows, err := db.Query(`SELECT id, link_mode FROM peers WHERE status IN ('active', 'paused', 'auth_failed')`)
	if err != nil {
		return false
	}
	defer rows.Close()
	var needOutbound []string
	for rows.Next() {
		var id, linkMode string
		if rows.Scan(&id, &linkMode) != nil {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" || normalizePeerLinkMode(linkMode) == peerLinkPullServer {
			continue
		}
		needOutbound = append(needOutbound, id)
	}
	if len(needOutbound) == 0 {
		return true
	}
	ss, err := openSecretStore(dir)
	if err != nil {
		return false
	}
	for _, id := range needOutbound {
		if !ss.HasKey("peer:"+id, "outbound_token") {
			return false
		}
	}
	return true
}

func createPreRestoreBackup(ctx context.Context, targetDir string, now time.Time) (string, error) {
	backupDir := filepath.Join(targetDir, backupPreRestoreSubdir)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", err
	}
	stamp := now.UTC().Format("20060102-150405")
	var dst string
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("pre-restore-%s.zip", stamp)
		if i > 0 {
			name = fmt.Sprintf("pre-restore-%s-%d.zip", stamp, i)
		}
		cand := filepath.Join(backupDir, name)
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			dst = cand
			break
		}
	}
	if dst == "" {
		return "", errors.New("could not allocate unique pre-restore backup filename")
	}

	// If target has a healthy herd.db, use full CreateHubBackup with IncludeSecrets=true
	// so nothing (including secrets.json / token / hubs.json) is ever lost on rollback.
	// If existing herd.db is corrupt (disaster recovery), fall back to raw archival of
	// existing files so `collie restore --force` can still recover cleanly.
	if _, err := os.Lstat(filepath.Join(targetDir, "herd.db")); err == nil {
		if res, berr := CreateHubBackup(ctx, BackupOptions{
			Dir:            targetDir,
			OutPath:        dst,
			IncludeSecrets: true,
			Now:            now,
		}); berr == nil {
			return res.ArchivePath, nil
		}
	}

	// Fallback when targetDir has partial files or a corrupt/non-SQLite herd.db:
	// archive raw existing items safely so rollback/forensics remain possible.
	tmpFile, err := os.CreateTemp(backupDir, ".pre-restore-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return "", err
	}
	var items []backupSourceItem
	for _, rawDB := range []string{"herd.db", "herd.db-wal", "herd.db-shm", "herd.db-journal"} {
		addRegularFileIfPresent(filepath.Join(targetDir, rawDB), rawDB, false, &items)
	}
	routerDir := filepath.Join(targetDir, "router")
	_ = collectBackupTree(filepath.Join(routerDir, "memory"), "router/memory", &items)
	_ = collectBackupTree(filepath.Join(routerDir, "dreams"), "router/dreams", &items)
	addRegularFileIfPresent(filepath.Join(routerDir, "memory.md"), "router/memory.md", false, &items)
	addRegularFileIfPresent(filepath.Join(targetDir, customCSSFileName), customCSSFileName, false, &items)
	_ = collectBackupSingleDir(filepath.Join(targetDir, "agents"), "agents", &items)
	_ = collectBackupSingleDir(filepath.Join(targetDir, "providers"), "providers", &items)
	_ = collectBackupPluginConfigs(filepath.Join(targetDir, "plugins"), &items)
	for _, sf := range []string{"secrets.json", "token", "hubs.json"} {
		addRegularFileIfPresent(filepath.Join(targetDir, sf), sf, true, &items)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].rel < items[j].rel })
	zw := zip.NewWriter(tmpFile)
	for _, it := range items {
		if _, err := writeFileToBackupZip(zw, it); err != nil {
			_ = zw.Close()
			_ = tmpFile.Close()
			return "", err
		}
	}
	if err := zw.Close(); err != nil {
		_ = tmpFile.Close()
		return "", err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return "", err
	}
	cleanup = false
	return dst, nil
}

type restoreSwapAction struct {
	targetPath string
	backupPath string
	existed    bool
	installed  bool
}

func rollbackRestoreSwaps(actions []restoreSwapAction) {
	for i := len(actions) - 1; i >= 0; i-- {
		act := actions[i]
		if act.installed {
			_ = os.RemoveAll(act.targetPath)
		}
		if act.existed && act.backupPath != "" {
			_ = os.MkdirAll(filepath.Dir(act.targetPath), 0o700)
			_ = os.Rename(act.backupPath, act.targetPath)
		}
	}
}

// RestoreHubBackup verifies manifest.json and every file's SHA-256 digest,
// checks that no Collie Hub is running against TargetDir, supports --dry-run
// preview, automatically backs up existing target state, and performs an atomic
// rollback-safe restore (with optional --adopt DB binding migration).
func RestoreHubBackup(ctx context.Context, opts RestoreOptions) (*RestoreResult, error) {
	archivePath := strings.TrimSpace(opts.ArchivePath)
	if archivePath == "" {
		return nil, errors.New("backup archive path is required")
	}
	if abs, err := filepath.Abs(archivePath); err == nil {
		archivePath = abs
	}
	fi, err := os.Stat(archivePath)
	if err != nil {
		return nil, fmt.Errorf("stat backup archive %s: %w", archivePath, err)
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a directory, expected a backup .zip archive", archivePath)
	}

	targetDir := strings.TrimSpace(opts.Dir)
	if targetDir == "" {
		targetDir = collieDir()
	}
	if abs, err := filepath.Abs(targetDir); err == nil {
		targetDir = abs
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	// Open & fully verify manifest + every entry's SHA-256 before touching disk.
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open backup archive %s: %w", archivePath, err)
	}
	defer zr.Close()

	va, err := verifyBackupZipReader(&zr.Reader)
	if err != nil {
		return nil, err
	}
	manifest := va.manifest

	restoredList := make([]string, 0, len(manifest.Files))
	var secretsInArchive []string
	for _, mf := range manifest.Files {
		restoredList = append(restoredList, mf.Path)
		if mf.Secret {
			secretsInArchive = append(secretsInArchive, mf.Path)
		}
	}
	sort.Strings(restoredList)
	sort.Strings(secretsInArchive)

	var secretsPreserved []string
	if !manifest.IncludeSecrets {
		for _, sf := range []string{"secrets.json", "token", "hubs.json"} {
			if fileNonEmptyRegular(filepath.Join(targetDir, sf)) {
				secretsPreserved = append(secretsPreserved, sf)
			}
		}
	}

	existing := detectExistingTargetState(targetDir)
	bindingMismatch := false
	prevBindingHome := ""
	if manifest.SourceBinding != nil && strings.TrimSpace(manifest.SourceBinding.CollieHome) != "" {
		prevBindingHome = manifest.SourceBinding.CollieHome
		if !sameBindingPath(manifest.SourceBinding.CollieHome, targetDir) {
			bindingMismatch = true
		}
	}

	res := &RestoreResult{
		OK:                  true,
		DryRun:              opts.DryRun,
		ArchivePath:         archivePath,
		TargetDir:           targetDir,
		VerifiedFiles:       len(manifest.Files),
		RestoredFiles:       restoredList,
		TargetHasData:       len(existing) > 0,
		ExistingItems:       existing,
		IncludeSecrets:      manifest.IncludeSecrets,
		SecretsRestored:     secretsInArchive,
		SecretsPreserved:    secretsPreserved,
		ExcludedSecrets:     manifest.ExcludedSecrets,
		RedactedHubs:        manifest.RedactedHubs,
		HubID:               manifest.HubID,
		HubName:             manifest.HubName,
		PeerCount:           manifest.PeerCount,
		BindingMismatch:     bindingMismatch,
		PreviousBindingHome: prevBindingHome,
		ManifestCreatedAt:   manifest.CreatedAt,
		ManifestCollieVer:   manifest.CollieVersion,
	}

	if opts.DryRun {
		running, holder := probeHubRunningReadOnly(targetDir)
		res.HubRunning = running
		res.HubHolder = holder
		res.Adopted = opts.Adopt
		if manifest.PeerCount > 0 {
			res.PeerMigrateSuggested = true
			res.PeerTokensReady = manifest.IncludeSecrets || fileNonEmptyRegular(filepath.Join(targetDir, "secrets.json"))
		}
		return res, nil
	}

	// Refuse immediately if a Hub is running against targetDir. Even --force MUST
	// NEVER bypass this check to avoid corrupting a live SQLite database.
	if running, holder := probeHubRunningReadOnly(targetDir); running {
		return nil, fmt.Errorf("refusing to restore into %s: collie hub is currently running (%s); stop the hub first and re-run `collie restore`", targetDir, holder)
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return nil, fmt.Errorf("create target dir %s: %w", targetDir, err)
	}
	hubLock, err := acquireHubDirLock(targetDir, "restore")
	if err != nil {
		if errors.Is(err, errHubDirLocked) {
			return nil, fmt.Errorf("refusing to restore into %s: %w; stop the hub first and re-run `collie restore`", targetDir, err)
		}
		return nil, err
	}
	defer hubLock.Close()

	// Re-check existing state under the lock.
	existing = detectExistingTargetState(targetDir)
	res.TargetHasData = len(existing) > 0
	res.ExistingItems = existing
	if len(existing) > 0 && !opts.Force {
		return nil, fmt.Errorf("target directory %s already contains Collie state (%s); preview with `--dry-run` or pass `--force` to auto-backup existing state and overwrite", targetDir, strings.Join(existing, ", "))
	}

	// Stage all files in a private directory inside targetDir (same filesystem for atomic os.Rename).
	stageDir, err := os.MkdirTemp(targetDir, ".restore-stage-*")
	if err != nil {
		return nil, fmt.Errorf("create restore staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return nil, err
	}

	hasMemoryTree := false
	hasDreamsTree := false
	var singleFiles []string
	for _, mf := range manifest.Files {
		zf := va.entries[mf.Path]
		dst := filepath.Join(stageDir, filepath.FromSlash(mf.Path))
		if err := extractVerifiedZipEntryToFile(zf, dst, mf.Size, mf.SHA256); err != nil {
			return nil, fmt.Errorf("extract %s: %w", mf.Path, err)
		}
		switch {
		case mf.Path == "herd.db":
		case strings.HasPrefix(mf.Path, "router/memory/"):
			hasMemoryTree = true
		case strings.HasPrefix(mf.Path, "router/dreams/"):
			hasDreamsTree = true
		default:
			singleFiles = append(singleFiles, mf.Path)
		}
	}

	stagedDB := filepath.Join(stageDir, "herd.db")
	if err := verifySQLiteIntegrity(stagedDB); err != nil {
		return nil, fmt.Errorf("staged herd.db failed integrity check: %w", err)
	}
	if opts.Adopt {
		if err := adoptRestoredSQLiteDB(stagedDB, targetDir, opts.AdoptSocket, now); err != nil {
			return nil, fmt.Errorf("adopt restored herd.db: %w", err)
		}
		res.Adopted = true
		res.BindingMismatch = false
	}

	// Auto-backup existing target state before mutating any live paths.
	if len(existing) > 0 {
		prePath, err := createPreRestoreBackup(ctx, targetDir, now)
		if err != nil {
			return nil, fmt.Errorf("auto-backup existing state before restore: %w", err)
		}
		res.PreRestoreBackup = prePath
	}

	// Atomic rollback-safe swap.
	rollbackDir, err := os.MkdirTemp(targetDir, ".restore-prev-*")
	if err != nil {
		return nil, fmt.Errorf("create restore rollback dir: %w", err)
	}
	defer os.RemoveAll(rollbackDir)
	if err := os.Chmod(rollbackDir, 0o700); err != nil {
		return nil, err
	}

	var actions []restoreSwapAction
	swapSeq := 0
	moveAside := func(targetPath string) (string, bool, error) {
		if _, err := os.Lstat(targetPath); err != nil {
			if os.IsNotExist(err) {
				return "", false, nil
			}
			return "", false, err
		}
		swapSeq++
		bk := filepath.Join(rollbackDir, fmt.Sprintf("%04d-%s", swapSeq, filepath.Base(targetPath)))
		if err := os.Rename(targetPath, bk); err != nil {
			return "", false, err
		}
		return bk, true, nil
	}

	installPath := func(stagedPath, targetPath string) error {
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
			return err
		}
		bk, existed, err := moveAside(targetPath)
		if err != nil {
			return err
		}
		act := restoreSwapAction{
			targetPath: targetPath,
			backupPath: bk,
			existed:    existed,
		}
		actions = append(actions, act)
		if err := os.Rename(stagedPath, targetPath); err != nil {
			return err
		}
		actions[len(actions)-1].installed = true
		return nil
	}

	// 1. Move aside stale SQLite WAL/SHM/journal sidecars BEFORE installing restored herd.db.
	for _, suf := range []string{"-wal", "-shm", "-journal"} {
		sidecar := filepath.Join(targetDir, "herd.db"+suf)
		bk, existed, err := moveAside(sidecar)
		if err != nil {
			rollbackRestoreSwaps(actions)
			return nil, fmt.Errorf("clear stale %s: %w", filepath.Base(sidecar), err)
		}
		if existed {
			actions = append(actions, restoreSwapAction{
				targetPath: sidecar,
				backupPath: bk,
				existed:    true,
			})
		}
	}
	if err := installPath(stagedDB, filepath.Join(targetDir, "herd.db")); err != nil {
		rollbackRestoreSwaps(actions)
		return nil, fmt.Errorf("install herd.db: %w", err)
	}

	// 2. Replace router/memory/ and router/dreams/ atomically as whole directory trees.
	//    If a tree was absent in the backup archive, move aside any stale target tree so
	//    restore remains strictly idempotent.
	if hasMemoryTree {
		if err := installPath(filepath.Join(stageDir, "router", "memory"), filepath.Join(targetDir, "router", "memory")); err != nil {
			rollbackRestoreSwaps(actions)
			return nil, fmt.Errorf("install router/memory: %w", err)
		}
	} else {
		memPath := filepath.Join(targetDir, "router", "memory")
		if bk, existed, err := moveAside(memPath); err != nil {
			rollbackRestoreSwaps(actions)
			return nil, fmt.Errorf("clear stale router/memory: %w", err)
		} else if existed {
			actions = append(actions, restoreSwapAction{targetPath: memPath, backupPath: bk, existed: true})
		}
	}
	if hasDreamsTree {
		if err := installPath(filepath.Join(stageDir, "router", "dreams"), filepath.Join(targetDir, "router", "dreams")); err != nil {
			rollbackRestoreSwaps(actions)
			return nil, fmt.Errorf("install router/dreams: %w", err)
		}
	} else {
		dreamsPath := filepath.Join(targetDir, "router", "dreams")
		if bk, existed, err := moveAside(dreamsPath); err != nil {
			rollbackRestoreSwaps(actions)
			return nil, fmt.Errorf("clear stale router/dreams: %w", err)
		} else if existed {
			actions = append(actions, restoreSwapAction{targetPath: dreamsPath, backupPath: bk, existed: true})
		}
	}

	// 3. Install remaining individual config / secret files atomically.
	sort.Strings(singleFiles)
	for _, rel := range singleFiles {
		if err := installPath(
			filepath.Join(stageDir, filepath.FromSlash(rel)),
			filepath.Join(targetDir, filepath.FromSlash(rel)),
		); err != nil {
			rollbackRestoreSwaps(actions)
			return nil, fmt.Errorf("install %s: %w", rel, err)
		}
	}

	// Remove stale addr file left from a crashed process (Hub is stopped).
	_ = os.Remove(filepath.Join(targetDir, "addr"))

	if manifest.PeerCount > 0 {
		res.PeerMigrateSuggested = true
		res.PeerTokensReady = checkPeerTokensReady(filepath.Join(targetDir, "herd.db"), targetDir)
	}
	return res, nil
}
