package collie

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func seedMinimalTestHubDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "router", "memory", "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "router", "memory", "tasks", "done"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "router", "dreams"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "providers"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "plugins", "demo-plug"), 0o700); err != nil {
		t.Fatal(err)
	}

	db, err := openDB(filepath.Join(dir, "herd.db"))
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	_, err = db.Exec(`INSERT INTO kv(k,v) VALUES('hub_id','hub_test_001'),('peer_hub_name','TestCollie')`)
	if err != nil {
		t.Fatalf("seed kv: %v", err)
	}
	_, err = db.Exec(`INSERT INTO entries(id,n,at,thread,data) VALUES('e1',1,1735550000,'chat:main','{"id":"e1","role":"user","thread":"chat:main","text":"hello backup"}')`)
	if err != nil {
		t.Fatalf("seed entries: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	mustWrite := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	mustWrite("router/memory/instructions.md", "# Rules\nKeep backups verified.\n")
	mustWrite("router/memory/notes/index.md", "- ops.md\n")
	mustWrite("router/memory/notes/ops.md", "# Ops\nRunbook notes.\n")
	mustWrite("router/memory/tasks/.keep", "")
	mustWrite("router/memory/tasks/done/.keep", "")
	mustWrite("router/dreams/2026-12-30.md", "# Dream\nTidied notes.\n")
	mustWrite("router/dreams/2026-12-30.skills.json", `{"proposals":[]}`+"\n")
	mustWrite("custom.css", "body { --accent: #3b82f6; }\n")
	mustWrite("agents/custom.json", `{"id":"custom","cmd":"echo"}`+"\n")
	mustWrite("providers/demo.json", `{"kind":"demo","cmd":"echo"}`+"\n")
	mustWrite("plugins/demo-plug/config.json", `{"enabled":true,"poll_sec":30}`+"\n")
	// Plugin manifest/script should NOT be packed into backup (only config.json).
	mustWrite("plugins/demo-plug/plugin.json", `{"id":"demo-plug","name":"Demo"}`+"\n")
}

func TestBackupOnlineWALConcurrentConsistency(t *testing.T) {
	srcDir := t.TempDir()
	seedMinimalTestHubDir(t, srcDir)

	// Add symlink and temp/hidden junk that MUST be excluded from backup.
	_ = os.WriteFile(filepath.Join(srcDir, "router", "memory", ".hidden.md"), []byte("ignore"), 0o600)
	_ = os.WriteFile(filepath.Join(srcDir, "router", "memory", "scratch.tmp"), []byte("ignore"), 0o600)
	_ = os.Symlink(filepath.Join(srcDir, "router", "memory", "instructions.md"), filepath.Join(srcDir, "router", "memory", "link.md"))

	// Keep an active WAL writer open against herd.db while running backups concurrently.
	db, err := openDB(filepath.Join(srcDir, "herd.db"))
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	defer db.Close()

	// Disable autocheckpoint so WAL frames stay live in herd.db-wal during backup.
	if _, err := db.Exec(`PRAGMA wal_autocheckpoint=0`); err != nil {
		t.Fatalf("disable autocheckpoint: %v", err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO kv(k,v) VALUES('txn_count','0')`); err != nil {
		t.Fatalf("init txn_count: %v", err)
	}

	stopCh := make(chan struct{})
	var writerWG sync.WaitGroup
	var writtenTxns atomic.Int64
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		seq := int64(1)
		for {
			select {
			case <-stopCh:
				return
			default:
			}
			tx, err := beginWriteTx(db)
			if err != nil {
				continue
			}
			seq++
			id := fmt.Sprintf("e%d", seq)
			data := fmt.Sprintf(`{"id":%q,"role":"user","thread":"chat:main","text":"wal-txn-%d"}`, id, seq)
			if _, err := tx.Exec(`INSERT INTO entries(id,n,at,thread,data) VALUES(?,?,?,?,?)`, id, seq, 1735550000+seq, "chat:main", data); err != nil {
				_ = tx.Rollback()
				continue
			}
			nextCount := writtenTxns.Load() + 1
			if _, err := tx.Exec(`INSERT INTO kv(k,v) VALUES('txn_count',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, strconv.FormatInt(nextCount, 10)); err != nil {
				_ = tx.Rollback()
				continue
			}
			if err := tx.Commit(); err == nil {
				writtenTxns.Store(nextCount)
			}
			if nextCount%25 == 0 {
				time.Sleep(time.Millisecond)
			}
		}
	}()

	// Wait until WAL has active uncommitted-to-main-db frames.
	deadline := time.Now().Add(5 * time.Second)
	for writtenTxns.Load() < 30 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if writtenTxns.Load() < 10 {
		close(stopCh)
		writerWG.Wait()
		t.Fatalf("expected active WAL writes before backup, got %d", writtenTxns.Load())
	}
	if fi, err := os.Stat(filepath.Join(srcDir, "herd.db-wal")); err != nil || fi.Size() == 0 {
		close(stopCh)
		writerWG.Wait()
		t.Fatalf("expected non-empty herd.db-wal during live writes (err=%v)", err)
	}

	outDir := t.TempDir()
	var archives []string
	for i := 0; i < 3; i++ {
		outPath := filepath.Join(outDir, fmt.Sprintf("snap-%d.zip", i))
		res, err := CreateHubBackup(context.Background(), BackupOptions{
			Dir:     srcDir,
			OutPath: outPath,
		})
		if err != nil {
			close(stopCh)
			writerWG.Wait()
			t.Fatalf("CreateHubBackup #%d under active WAL writes failed: %v", i, err)
		}
		fi, err := os.Stat(res.ArchivePath)
		if err != nil {
			close(stopCh)
			writerWG.Wait()
			t.Fatalf("stat archive: %v", err)
		}
		if fi.Mode().Perm() != 0o600 {
			close(stopCh)
			writerWG.Wait()
			t.Fatalf("archive perm = %o, want 0600", fi.Mode().Perm())
		}
		archives = append(archives, res.ArchivePath)
		time.Sleep(15 * time.Millisecond)
	}

	close(stopCh)
	writerWG.Wait()

	// Restore each snapshot into its own clean directory and assert exact transactional consistency.
	for i, arc := range archives {
		manifest, err := inspectAndVerifyBackupArchive(arc)
		if err != nil {
			t.Fatalf("verify archive #%d: %v", i, err)
		}
		paths := make(map[string]bool, len(manifest.Files))
		for _, f := range manifest.Files {
			paths[f.Path] = true
		}
		for _, want := range []string{
			"herd.db",
			"router/memory/instructions.md",
			"router/memory/notes/ops.md",
			"router/memory/tasks/.keep",
			"router/dreams/2026-12-30.md",
			"router/dreams/2026-12-30.skills.json",
			"custom.css",
			"agents/custom.json",
			"providers/demo.json",
			"plugins/demo-plug/config.json",
		} {
			if !paths[want] {
				t.Fatalf("archive #%d missing expected file %q", i, want)
			}
		}
		for _, forbid := range []string{
			"herd.db-wal",
			"herd.db-shm",
			"router/memory/.hidden.md",
			"router/memory/scratch.tmp",
			"router/memory/link.md",
			"plugins/demo-plug/plugin.json",
		} {
			if paths[forbid] {
				t.Fatalf("archive #%d unexpectedly packed %q", i, forbid)
			}
		}

		dstDir := filepath.Join(t.TempDir(), fmt.Sprintf("restored-%d", i))
		if _, err := RestoreHubBackup(context.Background(), RestoreOptions{
			Dir:         dstDir,
			ArchivePath: arc,
		}); err != nil {
			t.Fatalf("restore archive #%d: %v", i, err)
		}
		if err := verifySQLiteIntegrity(filepath.Join(dstDir, "herd.db")); err != nil {
			t.Fatalf("restored #%d integrity_check failed: %v", i, err)
		}
		rdb, err := openReadOnlyDB(filepath.Join(dstDir, "herd.db"))
		if err != nil {
			t.Fatalf("open restored db #%d: %v", i, err)
		}
		var entryCnt int
		var txnCntRaw string
		if err := rdb.QueryRow(`SELECT COUNT(*) FROM entries`).Scan(&entryCnt); err != nil {
			rdb.Close()
			t.Fatal(err)
		}
		if err := rdb.QueryRow(`SELECT v FROM kv WHERE k = 'txn_count'`).Scan(&txnCntRaw); err != nil {
			rdb.Close()
			t.Fatal(err)
		}
		rdb.Close()
		txnCnt, err := strconv.Atoi(txnCntRaw)
		if err != nil {
			t.Fatalf("parse txn_count %q: %v", txnCntRaw, err)
		}
		// Seed inserted 1 entry ('e1') + txnCnt paired atomic transactions.
		if entryCnt != 1+txnCnt {
			t.Fatalf("archive #%d torn transaction detected: entries=%d want 1+%d", i, entryCnt, txnCnt)
		}
	}
}

func TestBackupSecretProtectionAndIncludeSecrets(t *testing.T) {
	srcDir := t.TempDir()
	seedMinimalTestHubDir(t, srcDir)

	const (
		fakePeerTok   = "clp_synthetic_peer_outbound_token_99999999"
		fakeMasterTok = "master_synthetic_secret_token_88888888"
		fakeHubTok    = "remote_hub_synthetic_token_77777777"
		fakeNodeTok   = "node_synthetic_token_66666666"
	)

	ss, err := openSecretStore(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Update("peer:p1", map[string]string{"outbound_token": fakePeerTok}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "token"), []byte(fakeMasterTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveHubs(filepath.Join(srcDir, "hubs.json"), []remoteHub{
		{Key: "home", Name: "Home Hub", URL: "http://198.51.100.10:7788", Token: fakeHubTok},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "node.json"), []byte(`{"hub":"http://198.51.100.10:7788","token":"`+fakeNodeTok+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Default backup (IncludeSecrets: false) MUST exclude all secret files and redact hubs.json.
	safeZip := filepath.Join(t.TempDir(), "safe.zip")
	safeRes, err := CreateHubBackup(context.Background(), BackupOptions{
		Dir:     srcDir,
		OutPath: safeZip,
	})
	if err != nil {
		t.Fatalf("CreateHubBackup(safe): %v", err)
	}
	if safeRes.IncludeSecrets {
		t.Fatal("expected IncludeSecrets == false by default")
	}
	for _, wantExcl := range []string{"secrets.json", "token", "hubs.json"} {
		if !slices.Contains(safeRes.ExcludedSecrets, wantExcl) {
			t.Fatalf("expected %q in ExcludedSecrets, got %v", wantExcl, safeRes.ExcludedSecrets)
		}
	}
	if len(safeRes.RedactedHubs) != 1 || safeRes.RedactedHubs[0].URL != "http://198.51.100.10:7788" {
		t.Fatalf("unexpected RedactedHubs: %+v", safeRes.RedactedHubs)
	}

	// Verify ZERO secret values leak anywhere inside the default zip.
	zr, err := zip.OpenReader(safeZip)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == "secrets.json" || f.Name == "token" || f.Name == "hubs.json" || f.Name == "node.json" {
			zr.Close()
			t.Fatalf("safe backup leaked forbidden file %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(rc)
		rc.Close()
		for _, secret := range []string{fakePeerTok, fakeMasterTok, fakeHubTok, fakeNodeTok} {
			if bytes.Contains(raw, []byte(secret)) {
				zr.Close()
				t.Fatalf("safe backup leaked secret %q inside %q", secret, f.Name)
			}
		}
	}
	zr.Close()

	// Restoring a no-secrets archive onto a directory with existing local secrets preserves local secrets.
	dstPreserve := t.TempDir()
	localTok := "local_existing_master_token_keepme"
	if err := os.WriteFile(filepath.Join(dstPreserve, "token"), []byte(localTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	presRes, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         dstPreserve,
		ArchivePath: safeZip,
		Force:       true,
	})
	if err != nil {
		t.Fatalf("restore(preserve secrets): %v", err)
	}
	if !slices.Contains(presRes.SecretsPreserved, "token") {
		t.Fatalf("expected token in SecretsPreserved, got %v", presRes.SecretsPreserved)
	}
	gotTok, err := os.ReadFile(filepath.Join(dstPreserve, "token"))
	if err != nil || strings.TrimSpace(string(gotTok)) != localTok {
		t.Fatalf("existing local token was not preserved: got=%q err=%v", string(gotTok), err)
	}

	// 2. Explicit --include-secrets packs secrets.json, token, hubs.json (never node.json) with 0600 perms.
	fullZip := filepath.Join(t.TempDir(), "full.zip")
	fullRes, err := CreateHubBackup(context.Background(), BackupOptions{
		Dir:            srcDir,
		OutPath:        fullZip,
		IncludeSecrets: true,
	})
	if err != nil {
		t.Fatalf("CreateHubBackup(full): %v", err)
	}
	if !fullRes.IncludeSecrets || len(fullRes.ExcludedSecrets) != 0 {
		t.Fatalf("unexpected full backup secret status: %+v", fullRes)
	}
	dstFull := filepath.Join(t.TempDir(), "restored-full")
	restFull, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         dstFull,
		ArchivePath: fullZip,
	})
	if err != nil {
		t.Fatalf("restore(full): %v", err)
	}
	if len(restFull.SecretsRestored) != 3 {
		t.Fatalf("expected 3 restored secrets, got %v", restFull.SecretsRestored)
	}
	for _, sf := range []string{"secrets.json", "token", "hubs.json"} {
		fi, err := os.Stat(filepath.Join(dstFull, sf))
		if err != nil {
			t.Fatalf("restored %s missing: %v", sf, err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("restored %s perm = %o, want 0600", sf, fi.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(dstFull, "node.json")); !os.IsNotExist(err) {
		t.Fatalf("node.json should never be restored from Hub backup")
	}
	restSS, err := openSecretStore(dstFull)
	if err != nil || restSS.GetKey("peer:p1", "outbound_token") != fakePeerTok {
		t.Fatalf("restored secrets.json mismatch: got=%q err=%v", restSS.GetKey("peer:p1", "outbound_token"), err)
	}
}

func rewriteZipArchive(t *testing.T, srcZip, dstZip string, mutate func(entries map[string][]byte, extraHeaders *[]zip.FileHeader)) {
	t.Helper()
	zr, err := zip.OpenReader(srcZip)
	if err != nil {
		t.Fatalf("open src zip: %v", err)
	}
	entries := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		entries[f.Name] = b
	}
	zr.Close()

	var extraHeaders []zip.FileHeader
	mutate(entries, &extraHeaders)

	out, err := os.Create(dstZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	names := make([]string, 0, len(entries))
	for k := range entries {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entries[name]); err != nil {
			t.Fatal(err)
		}
	}
	for _, hdr := range extraHeaders {
		h := hdr
		w, err := zw.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		if h.Mode()&os.ModeSymlink != 0 {
			_, _ = w.Write([]byte("/etc/passwd"))
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreCorruptedAndMaliciousArchiveRejected(t *testing.T) {
	srcDir := t.TempDir()
	seedMinimalTestHubDir(t, srcDir)
	goodZip := filepath.Join(t.TempDir(), "good.zip")
	if _, err := CreateHubBackup(context.Background(), BackupOptions{Dir: srcDir, OutPath: goodZip}); err != nil {
		t.Fatalf("CreateHubBackup: %v", err)
	}

	cases := []struct {
		name    string
		wantErr string
		mutate  func(entries map[string][]byte, extraHeaders *[]zip.FileHeader)
	}{
		{
			name:    "missing_manifest",
			wantErr: "missing manifest.json",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				delete(entries, backupManifestFilename)
			},
		},
		{
			name:    "corrupt_manifest_json",
			wantErr: "parse manifest.json",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				entries[backupManifestFilename] = []byte("{broken json")
			},
		},
		{
			name:    "unsupported_format_version",
			wantErr: "unsupported backup format_version",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				var m BackupManifest
				_ = json.Unmarshal(entries[backupManifestFilename], &m)
				m.FormatVersion = 99
				entries[backupManifestFilename], _ = json.Marshal(m)
			},
		},
		{
			name:    "bitflip_memory_file_sha256_mismatch",
			wantErr: "sha256 mismatch",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				b := append([]byte(nil), entries["router/memory/instructions.md"]...)
				b[0] ^= 0xff
				entries["router/memory/instructions.md"] = b
			},
		},
		{
			name:    "truncated_db_size_mismatch",
			wantErr: "size mismatch",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				entries["herd.db"] = entries["herd.db"][:len(entries["herd.db"])-16]
			},
		},
		{
			name:    "missing_declared_file",
			wantErr: "missing file declared in manifest.json",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				delete(entries, "custom.css")
			},
		},
		{
			name:    "undeclared_extra_file",
			wantErr: "undeclared file",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				entries["router/memory/sneaky.md"] = []byte("undeclared")
			},
		},
		{
			name:    "secret_file_when_include_secrets_false",
			wantErr: "include_secrets is false",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				sec := []byte(`{"peer:p1":{"outbound_token":"x"}}`)
				sum := sha256.Sum256(sec)
				entries["secrets.json"] = sec
				var m BackupManifest
				_ = json.Unmarshal(entries[backupManifestFilename], &m)
				m.IncludeSecrets = false
				m.Files = append(m.Files, BackupManifestFile{
					Path:   "secrets.json",
					Size:   int64(len(sec)),
					SHA256: hex.EncodeToString(sum[:]),
					Secret: true,
				})
				entries[backupManifestFilename], _ = json.Marshal(m)
			},
		},
		{
			name:    "path_traversal_in_manifest",
			wantErr: "manifest validation failed",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				bad := []byte("evil")
				sum := sha256.Sum256(bad)
				entries["../escape.txt"] = bad
				var m BackupManifest
				_ = json.Unmarshal(entries[backupManifestFilename], &m)
				m.Files = append(m.Files, BackupManifestFile{
					Path:   "../escape.txt",
					Size:   int64(len(bad)),
					SHA256: hex.EncodeToString(sum[:]),
				})
				entries[backupManifestFilename], _ = json.Marshal(m)
			},
		},
		{
			name:    "symlink_entry",
			wantErr: "forbidden symlink",
			mutate: func(_ map[string][]byte, extraHeaders *[]zip.FileHeader) {
				hdr := zip.FileHeader{Name: "router/memory/evil-link.md"}
				hdr.SetMode(os.ModeSymlink | 0o777)
				*extraHeaders = append(*extraHeaders, hdr)
			},
		},
		{
			name:    "corrupt_sqlite_with_matching_sha256",
			wantErr: "integrity",
			mutate: func(entries map[string][]byte, _ *[]zip.FileHeader) {
				garbage := []byte("not a valid sqlite database file at all")
				sum := sha256.Sum256(garbage)
				entries["herd.db"] = garbage
				var m BackupManifest
				_ = json.Unmarshal(entries[backupManifestFilename], &m)
				for i := range m.Files {
					if m.Files[i].Path == "herd.db" {
						m.Files[i].Size = int64(len(garbage))
						m.Files[i].SHA256 = hex.EncodeToString(sum[:])
					}
				}
				entries[backupManifestFilename], _ = json.Marshal(m)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			badZip := filepath.Join(t.TempDir(), tc.name+".zip")
			rewriteZipArchive(t, goodZip, badZip, tc.mutate)
			targetDir := filepath.Join(t.TempDir(), "target")
			_, err := RestoreHubBackup(context.Background(), RestoreOptions{
				Dir:         targetDir,
				ArchivePath: badZip,
			})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantErr)) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
			// Target must not contain a restored herd.db.
			if _, statErr := os.Stat(filepath.Join(targetDir, "herd.db")); !os.IsNotExist(statErr) {
				t.Fatalf("failed restore left herd.db behind in %s", targetDir)
			}
		})
	}
}

func TestRestoreRunningHubGuardDryRunAutoBackupAndIdempotency(t *testing.T) {
	srcDir := t.TempDir()
	seedMinimalTestHubDir(t, srcDir)
	arcPath := filepath.Join(t.TempDir(), "hub.zip")
	if _, err := CreateHubBackup(context.Background(), BackupOptions{Dir: srcDir, OutPath: arcPath}); err != nil {
		t.Fatalf("CreateHubBackup: %v", err)
	}

	targetDir := filepath.Join(t.TempDir(), "fresh-target")

	// 1. --dry-run against non-existent target dir previews cleanly and writes ZERO bytes.
	dry1, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("dry-run fresh: %v", err)
	}
	if !dry1.DryRun || dry1.HubRunning || dry1.TargetHasData || dry1.VerifiedFiles == 0 {
		t.Fatalf("unexpected dry-run result: %+v", dry1)
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create targetDir %s", targetDir)
	}

	// 2. Running Hub (holding hub.lock) blocks restore EVEN WITH --force.
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := acquireHubDirLock(targetDir, "127.0.0.1:17788")
	if err != nil {
		t.Fatalf("acquireHubDirLock: %v", err)
	}
	dryRunning, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
		DryRun:      true,
	})
	if err != nil {
		lock.Close()
		t.Fatalf("dry-run while hub running: %v", err)
	}
	if !dryRunning.HubRunning || !strings.Contains(dryRunning.HubHolder, "127.0.0.1:17788") {
		lock.Close()
		t.Fatalf("expected HubRunning=true with holder metadata, got %+v", dryRunning)
	}
	if _, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
		Force:       true,
	}); err == nil || !strings.Contains(err.Error(), "running") {
		lock.Close()
		t.Fatalf("expected running-hub rejection even with --force, got %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	// 3. First restore into empty target dir succeeds without --force.
	res1, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
	})
	if err != nil {
		t.Fatalf("restore #1: %v", err)
	}
	if res1.PreRestoreBackup != "" {
		t.Fatalf("expected no pre-restore backup on empty dir, got %q", res1.PreRestoreBackup)
	}

	// 4. Second restore without --force is refused cleanly.
	if _, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
	}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected --force guard on non-empty target, got %v", err)
	}

	// 5. Dirty the target with stray files, extra DB row, and stale WAL/SHM junk, then restore with --force.
	_ = os.WriteFile(filepath.Join(targetDir, "router", "memory", "stray.md"), []byte("should vanish"), 0o600)
	_ = os.WriteFile(filepath.Join(targetDir, "router", "dreams", "stray.md"), []byte("should vanish"), 0o600)
	_ = os.WriteFile(filepath.Join(targetDir, "herd.db-wal"), []byte("corrupt wal junk"), 0o600)
	_ = os.WriteFile(filepath.Join(targetDir, "herd.db-shm"), []byte("corrupt shm junk"), 0o600)

	res2, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
		Force:       true,
	})
	if err != nil {
		t.Fatalf("restore #2 (--force): %v", err)
	}
	if res2.PreRestoreBackup == "" {
		t.Fatal("expected automatic pre-restore backup path on overwrite")
	}
	if fi, err := os.Stat(res2.PreRestoreBackup); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("pre-restore backup stat/perm failed: fi=%v err=%v", fi, err)
	}
	// Verify stale WAL/SHM and stray files were cleanly removed (restore idempotency).
	for _, gone := range []string{
		"herd.db-wal",
		"herd.db-shm",
		"router/memory/stray.md",
		"router/dreams/stray.md",
	} {
		if _, err := os.Stat(filepath.Join(targetDir, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Fatalf("expected stale %q to be removed after idempotent restore", gone)
		}
	}
	if err := verifySQLiteIntegrity(filepath.Join(targetDir, "herd.db")); err != nil {
		t.Fatalf("integrity_check after restore #2: %v", err)
	}

	// 6. Disaster recovery: existing herd.db is corrupt garbage bytes -> --force still creates raw pre-restore backup and recovers.
	if err := os.WriteFile(filepath.Join(targetDir, "herd.db"), []byte("corrupted-disk-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	res3, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         targetDir,
		ArchivePath: arcPath,
		Force:       true,
	})
	if err != nil {
		t.Fatalf("disaster-recovery restore over corrupt herd.db failed: %v", err)
	}
	if res3.PreRestoreBackup == "" {
		t.Fatal("expected forensic pre-restore backup when recovering corrupt herd.db")
	}
	if err := verifySQLiteIntegrity(filepath.Join(targetDir, "herd.db")); err != nil {
		t.Fatalf("integrity_check after disaster recovery: %v", err)
	}
}

func TestRestoreAdoptBindingGuardAndHubBoot(t *testing.T) {
	base := t.TempDir()
	oldDir := filepath.Join(base, "old-hub")
	oldSock := filepath.Join(base, "old-herdr.sock")
	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	seedBoundProductionDB(t, oldDir, oldSock)

	// Seed a stale peer_rebind_pending_v1 entry from the old Hub.
	rawDB, err := openDB(filepath.Join(oldDir, "herd.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(upsertKVSQL, peerRebindPendingKVKey, `{"p1":{"peer_id":"p1","addrs":["http://198.51.100.1:7788"]}}`); err != nil {
		rawDB.Close()
		t.Fatal(err)
	}
	rawDB.Close()

	arcPath := filepath.Join(base, "bound.zip")
	if _, err := CreateHubBackup(context.Background(), BackupOptions{Dir: oldDir, OutPath: arcPath}); err != nil {
		t.Fatalf("CreateHubBackup: %v", err)
	}

	// Subtest 1: Restore WITHOUT --adopt preserves old binding so Hub safety guard still trips.
	t.Run("without_adopt_keeps_binding_guard", func(t *testing.T) {
		newDir := filepath.Join(base, "new-no-adopt")
		newSock := filepath.Join(base, "new-no-adopt.sock")
		res, err := RestoreHubBackup(context.Background(), RestoreOptions{
			Dir:         newDir,
			ArchivePath: arcPath,
		})
		if err != nil {
			t.Fatalf("restore without adopt: %v", err)
		}
		if res.Adopted || !res.BindingMismatch {
			t.Fatalf("expected Adopted=false BindingMismatch=true, got %+v", res)
		}
		srv := &Server{
			herdr: newHerdr(newSock, "new-hub", newDir),
			token: "tok-test",
			home:  newDir,
		}
		sp, err := newSuper(srv, newDir)
		if err != nil {
			t.Fatalf("newSuper: %v", err)
		}
		t.Cleanup(func() {
			sp.stopSearchBackfill()
			if sp.searchBackfillDone != nil {
				<-sp.searchBackfillDone
			}
			sp.closeReadDB()
			_ = sp.db.Close()
		})
		if !sp.WorkerRecoveryBlocked() {
			t.Fatal("expected WorkerRecoveryBlocked() == true without --adopt")
		}
	})

	// Subtest 2: Restore WITH --adopt binds to targetDir, clears stale pending rebinds,
	// allows clean Hub boot (backfilling new herdr.sock), and persists across subsequent restarts.
	t.Run("with_adopt_boots_cleanly_and_clears_stale_pending_rebind", func(t *testing.T) {
		newDir := filepath.Join(base, "new-adopted")
		newSock := filepath.Join(base, "new-adopted.sock")
		res, err := RestoreHubBackup(context.Background(), RestoreOptions{
			Dir:         newDir,
			ArchivePath: arcPath,
			Adopt:       true,
		})
		if err != nil {
			t.Fatalf("restore with adopt: %v", err)
		}
		if !res.Adopted || res.BindingMismatch {
			t.Fatalf("expected Adopted=true BindingMismatch=false, got %+v", res)
		}

		// Verify stale peer_rebind_pending_v1 was cleared on adopt.
		rdb, err := openReadOnlyDB(filepath.Join(newDir, "herd.db"))
		if err != nil {
			t.Fatal(err)
		}
		var pendingRaw string
		errPending := rdb.QueryRow(`SELECT v FROM kv WHERE k = ?`, peerRebindPendingKVKey).Scan(&pendingRaw)
		rdb.Close()
		if errPending == nil {
			t.Fatalf("expected stale %s cleared on --adopt, got %q", peerRebindPendingKVKey, pendingRaw)
		}

		// First boot without runtime --adopt succeeds and backfills newSock.
		srv1 := &Server{
			herdr: newHerdr(newSock, "adopted-hub", newDir),
			token: "tok-test",
			home:  newDir,
		}
		sp1, err := newSuper(srv1, newDir)
		if err != nil {
			t.Fatalf("newSuper(1): %v", err)
		}
		if sp1.WorkerRecoveryBlocked() {
			t.Fatalf("expected clean boot after restore --adopt, got blocked: %s", sp1.WorkerRecoveryBlockReason())
		}
		saved, ok, err := loadHubDBBinding(sp1.db)
		if err != nil || !ok || !sameBindingPath(saved.CollieHome, newDir) || !sameBindingPath(saved.HerdrSocket, newSock) {
			t.Fatalf("expected backfilled binding (%s, %s), got ok=%v saved=%+v err=%v", newDir, newSock, ok, saved, err)
		}
		sp1.stopSearchBackfill()
		if sp1.searchBackfillDone != nil {
			<-sp1.searchBackfillDone
		}
		sp1.closeReadDB()
		_ = sp1.db.Close()

		// Second boot without --adopt matches cleanly.
		srv2 := &Server{
			herdr: newHerdr(newSock, "adopted-hub", newDir),
			token: "tok-test",
			home:  newDir,
		}
		sp2, err := newSuper(srv2, newDir)
		if err != nil {
			t.Fatalf("newSuper(2): %v", err)
		}
		t.Cleanup(func() {
			sp2.stopSearchBackfill()
			if sp2.searchBackfillDone != nil {
				<-sp2.searchBackfillDone
			}
			sp2.closeReadDB()
			_ = sp2.db.Close()
		})
		if sp2.WorkerRecoveryBlocked() {
			t.Fatalf("expected second boot after adopt to stay clean, got blocked: %s", sp2.WorkerRecoveryBlockReason())
		}
	})
}

func bootTestPeerHubFromDir(t *testing.T, dir, name string) *testPeerHub {
	t.Helper()
	tok := "master-" + name + "-0123456789abcdef"
	if rawTok, err := os.ReadFile(filepath.Join(dir, "token")); err == nil && strings.TrimSpace(string(rawTok)) != "" {
		tok = strings.TrimSpace(string(rawTok))
	}
	srv := &Server{
		herdr: newHerdr(filepath.Join(dir, "herdr.sock"), name, dir),
		token: tok,
		home:  dir,
	}
	sup, err := newSuper(srv, dir)
	if err != nil {
		t.Fatalf("newSuper(%s): %v", name, err)
	}
	t.Cleanup(func() {
		sup.stopSearchBackfill()
		if sup.searchBackfillDone != nil {
			<-sup.searchBackfillDone
		}
		sup.closeReadDB()
		_ = sup.db.Close()
	})
	srv.sup = sup
	srv.auths = newAuth(sup.db, tok)
	sup.peers.allowLoopbackInvite = true

	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)
	srv.publicURLs = []string{ts.URL}

	return &testPeerHub{
		t:      t,
		dir:    dir,
		token:  tok,
		srv:    srv,
		sup:    sup,
		http:   ts,
		client: ts.Client(),
	}
}

func TestBackupRestoreAdoptAndPeerMigrateEndToEnd(t *testing.T) {
	disableAuthDelaysForTest(t)

	// 1. Live Old Hub A + Direct Peer B + NAT Pull-Client Peer C (A is pull_server for C).
	hubA1 := newTestPeerHub(t, "AliceOldHub")
	hubB := newTestPeerHub(t, "BobDirect")
	hubC := newTestPeerHub(t, "CarolNAT")
	hubA1.sup.peers.pollWaitSec = 1
	hubC.sup.peers.pollWaitSec = 1
	hubB.sup.peers.allowLoopbackRebind = true
	hubC.sup.peers.allowLoopbackRebind = true

	// Pair Direct Peer B with Old Hub A.
	bIDOnA, aIDOnB := pairDirectForMigrateTest(t, hubA1, hubB)

	// Pair NAT Peer C with Old Hub A using real pull_client/pull_server handshake.
	respInvC, rawInvC := hubA1.doOwner(http.MethodPost, "/api/super/peers/invite", map[string]any{"mode": "advise"})
	if respInvC.StatusCode != http.StatusOK {
		t.Fatalf("invite for Carol failed: %d %s", respInvC.StatusCode, rawInvC)
	}
	var invC PeerInviteResult
	if err := json.Unmarshal(rawInvC, &invC); err != nil {
		t.Fatalf("decode invite for Carol: %v", err)
	}
	viewOnC, codePairC, err := hubC.sup.peers.PairWithInvite(context.Background(), invC.InviteCode, "", "advise", nil)
	if err != nil || codePairC != http.StatusOK || viewOnC.LinkMode != peerLinkPullClient {
		t.Fatalf("pull pair Carol failed: code=%d err=%v view=%+v", codePairC, err, viewOnC)
	}
	aIDOnC := viewOnC.ID
	var cIDOnA string
	peersOnA, _ := hubA1.sup.peers.ListPeers()
	for _, p := range peersOnA {
		if p.HubID == hubC.sup.peers.hubID {
			cIDOnA = p.ID
			break
		}
	}
	if cIDOnA == "" {
		t.Fatal("Carol peer row not found on Old Hub A")
	}
	respAppC, rawAppC := hubA1.doOwner(http.MethodPost, "/api/super/peers/"+cIDOnA+"/approve", map[string]any{})
	if respAppC.StatusCode != http.StatusOK {
		t.Fatalf("approve Carol failed: %d %s", respAppC.StatusCode, rawAppC)
	}
	hubC.sup.peers.Start(context.Background())
	t.Cleanup(func() { hubC.sup.peers.Stop(2 * time.Second) })
	pullDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(pullDeadline) {
		if hubA1.sup.peers.isPullOnline(cIDOnA) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !hubA1.sup.peers.isPullOnline(cIDOnA) {
		t.Fatal("Carol pull_client did not come online on Old Hub A")
	}

	// Populate rich Hub state on live Old Hub A (entries, memory, dreams, custom.css, token, hubs.json, integration secret).
	hubA1.sup.mu.Lock()
	hubA1.sup.addEntryLocked("user", mainThread, "before migration checkpoint", "", "")
	hubA1.sup.mu.Unlock()
	hubA1.sup.flush()

	if err := os.MkdirAll(filepath.Join(hubA1.dir, "router", "memory", "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hubA1.dir, "router", "dreams"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hubA1.dir, "router", "memory", "instructions.md"), []byte("# Alice Rules\nAlways verify backups.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hubA1.dir, "router", "dreams", "2026-12-30.md"), []byte("# Dream log\nReady to move.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hubA1.dir, "custom.css"), []byte(":root{--hue:210;}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hubA1.dir, "token"), []byte(hubA1.token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveHubs(filepath.Join(hubA1.dir, "hubs.json"), []remoteHub{
		{Key: "secondary", Name: "Lab Hub", URL: "http://198.51.100.22:7788", Token: "tok-secondary-synthetic"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := hubA1.sup.secrets.Update("github", map[string]string{"token": "ghp_synthetic_test_token_000000"}); err != nil {
		t.Fatal(err)
	}

	// 2. Online backup of live Old Hub A with --include-secrets.
	backupZip := filepath.Join(t.TempDir(), "alice-migrate.zip")
	bkRes, err := CreateHubBackup(context.Background(), BackupOptions{
		Dir:            hubA1.dir,
		OutPath:        backupZip,
		IncludeSecrets: true,
	})
	if err != nil {
		t.Fatalf("CreateHubBackup(live hub): %v", err)
	}
	if bkRes.PeerCount != 2 || !bkRes.IncludeSecrets || bkRes.HubID != hubA1.sup.peers.hubID {
		t.Fatalf("unexpected backup result: %+v", bkRes)
	}

	// 3. Dry-run preview + Restore & Adopt into a brand-new Hub directory.
	newDir := filepath.Join(t.TempDir(), "alice-new-hub")
	dryRes, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         newDir,
		ArchivePath: backupZip,
		DryRun:      true,
		Adopt:       true,
	})
	if err != nil {
		t.Fatalf("RestoreHubBackup(dry-run): %v", err)
	}
	if !dryRes.DryRun || !dryRes.BindingMismatch || !dryRes.PeerTokensReady || dryRes.PeerCount != 2 {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}

	restRes, err := RestoreHubBackup(context.Background(), RestoreOptions{
		Dir:         newDir,
		ArchivePath: backupZip,
		Adopt:       true,
	})
	if err != nil {
		t.Fatalf("RestoreHubBackup(adopt): %v", err)
	}
	if !restRes.Adopted || !restRes.PeerTokensReady || !restRes.PeerMigrateSuggested || restRes.PeerCount != 2 {
		t.Fatalf("unexpected restore result: %+v", restRes)
	}

	// 4. Boot New Hub A' directly (without runtime --adopt) and verify complete fidelity.
	hubA2 := bootTestPeerHubFromDir(t, newDir, "AliceNewHub")
	hubA2.sup.peers.pollWaitSec = 1
	if hubA2.sup.WorkerRecoveryBlocked() {
		t.Fatalf("expected restored & adopted Hub A' to boot cleanly, got blocked: %s", hubA2.sup.WorkerRecoveryBlockReason())
	}
	if hubA2.sup.peers.hubID != hubA1.sup.peers.hubID {
		t.Fatalf("restored hub_id = %q, want %q", hubA2.sup.peers.hubID, hubA1.sup.peers.hubID)
	}
	if got := hubA2.sup.secrets.GetKey("github", "token"); got != "ghp_synthetic_test_token_000000" {
		t.Fatalf("restored github secret mismatch: got %q", got)
	}
	if rawMem, err := os.ReadFile(filepath.Join(newDir, "router", "memory", "instructions.md")); err != nil || !strings.Contains(string(rawMem), "Always verify backups") {
		t.Fatalf("restored memory mismatch: %q err=%v", string(rawMem), err)
	}
	if rawDream, err := os.ReadFile(filepath.Join(newDir, "router", "dreams", "2026-12-30.md")); err != nil || !strings.Contains(string(rawDream), "Ready to move") {
		t.Fatalf("restored dream mismatch: %q err=%v", string(rawDream), err)
	}

	// 5. Dry-run `collie peer migrate --dry-run` on New Hub A': verifies preview without mutating Peer B or timeline.
	dryMigResp, dryMigRaw := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{"dry_run": true})
	if dryMigResp.StatusCode != http.StatusOK {
		t.Fatalf("migrate dry-run failed: %d %s", dryMigResp.StatusCode, dryMigRaw)
	}
	var dryMig PeerMigrateResult
	if err := json.Unmarshal(dryMigRaw, &dryMig); err != nil {
		t.Fatalf("decode migrate dry-run: %v", err)
	}
	if !dryMig.OK || !dryMig.DryRun || dryMig.Summary.WouldPush != 1 || dryMig.Summary.ManualRequired != 1 {
		t.Fatalf("unexpected migrate dry-run summary: %+v", dryMig)
	}
	pAOnBBefore, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if !slices.Equal(pAOnBBefore.Addrs, []string{hubA1.http.URL}) {
		t.Fatalf("dry-run mutated Peer B addrs: %v", pAOnBBefore.Addrs)
	}

	// 6. Handoff NAT Pull-Server Peer C from Old Hub A via outbox BEFORE stopping Old Hub A.
	oldMigResp, oldMigRaw := hubA1.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{
		"addrs": []string{hubA2.http.URL},
	})
	if oldMigResp.StatusCode != http.StatusOK {
		t.Fatalf("old hub migrate handoff failed: %d %s", oldMigResp.StatusCode, oldMigRaw)
	}
	var oldMig PeerMigrateResult
	_ = json.Unmarshal(oldMigRaw, &oldMig)
	if oldMig.Summary.QueuedOutbox != 1 {
		t.Fatalf("expected 1 queued_outbox for NAT peer C, got %+v", oldMig)
	}
	// Wait for Peer C's live puller to consume the signed rebind event, probe New Hub A',
	// update peers.addrs, and reconnect its poller to New Hub A'.
	rebindDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(rebindDeadline) {
		p, _ := hubC.sup.peers.GetPeer(aIDOnC)
		if p != nil && slices.Equal(p.Addrs, []string{hubA2.http.URL}) && hubA2.sup.peers.isPullOnline(cIDOnA) {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	pAOnCAfter, _ := hubC.sup.peers.GetPeer(aIDOnC)
	if pAOnCAfter == nil || !slices.Equal(pAOnCAfter.Addrs, []string{hubA2.http.URL}) {
		t.Fatalf("Peer C did not switch to New Hub A': got %+v want [%s]", pAOnCAfter, hubA2.http.URL)
	}
	if !hubA2.sup.peers.isPullOnline(cIDOnA) {
		t.Fatal("expected Peer C pull_client online on New Hub A' after outbox rebind")
	}

	// 7. Shut down Old Hub A completely, then run `collie peer migrate` on New Hub A'.
	hubA1.http.Close()

	migResp, migRaw := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	if migResp.StatusCode != http.StatusOK {
		t.Fatalf("new hub migrate failed: %d %s", migResp.StatusCode, migRaw)
	}
	var migRes PeerMigrateResult
	if err := json.Unmarshal(migRaw, &migRes); err != nil {
		t.Fatalf("decode migrate result: %v", err)
	}
	if !migRes.OK || migRes.Summary.Updated < 1 {
		t.Fatalf("expected Direct Peer B updated, got %+v", migRes)
	}

	// 8. Verify Direct Peer B and NAT Peer C both talk cleanly to New Hub A' (with Old Hub A dead!).
	pAOnBAfter, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if !slices.Equal(pAOnBAfter.Addrs, []string{hubA2.http.URL}) {
		t.Fatalf("Peer B addrs = %v, want [%s]", pAOnBAfter.Addrs, hubA2.http.URL)
	}
	if pingRes, code := hubB.sup.peers.PingPeer(context.Background(), aIDOnB); code != http.StatusOK || !pingRes.OK || pingRes.Addr != hubA2.http.URL {
		t.Fatalf("Peer B -> New Hub A' ping failed: code=%d res=%+v", code, pingRes)
	}
	if pingRes, code := hubA2.sup.peers.PingPeer(context.Background(), bIDOnA); code != http.StatusOK || !pingRes.OK {
		t.Fatalf("New Hub A' -> Peer B ping failed: code=%d res=%+v", code, pingRes)
	}
	if pingRes, code := hubC.sup.peers.PingPeer(context.Background(), aIDOnC); code != http.StatusOK || !pingRes.OK || pingRes.Addr != hubA2.http.URL {
		t.Fatalf("Peer C -> New Hub A' ping failed: code=%d res=%+v", code, pingRes)
	}

	// Verify actual end-to-end message delivery from Peer B -> New Hub A' after migration.
	tokB := hubB.approveSend()
	sendRes, sendCode, sendErr := hubB.sup.peers.SendToPeer(context.Background(), aIDOnB, PeerSendRequest{
		Kind:          "fyi",
		Body:          "hello on your new Hub!",
		Confirm:       true,
		ApprovalToken: tokB,
	}, hubB.token)
	if sendErr != nil || sendCode != http.StatusOK || !sendRes.OK {
		t.Fatalf("Peer B -> New Hub A' SendToPeer failed: code=%d res=%+v err=%v", sendCode, sendRes, sendErr)
	}
}

func TestCLIBackupRestoreAndPeerMigrateDryRun(t *testing.T) {
	// Help commands succeed with exit 0 and print usage.
	var helpOut bytes.Buffer
	if err := runBackupCLI([]string{"--help"}, &helpOut, &helpOut); err != nil {
		t.Fatalf("backup --help: %v", err)
	}
	if !strings.Contains(helpOut.String(), "collie backup") || !strings.Contains(helpOut.String(), "--include-secrets") {
		t.Fatalf("unexpected backup help:\n%s", helpOut.String())
	}

	helpOut.Reset()
	if err := runRestoreCLI([]string{"--help"}, &helpOut, &helpOut); err != nil {
		t.Fatalf("restore --help: %v", err)
	}
	if !strings.Contains(helpOut.String(), "collie restore") || !strings.Contains(helpOut.String(), "--adopt") {
		t.Fatalf("unexpected restore help:\n%s", helpOut.String())
	}

	// --socket without --adopt is rejected cleanly.
	if err := runRestoreCLI([]string{"dummy.zip", "--socket", "/tmp/x.sock"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "--adopt") {
		t.Fatalf("expected --socket requires --adopt error, got %v", err)
	}

	// Remote node directory (node.json without herd.db) produces a clear guidance error.
	nodeDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(nodeDir, "node.json"), []byte(`{"hub":"http://198.51.100.1:7788","token":"tok"}`), 0o600)
	if err := runBackupCLI([]string{"--dir", nodeDir}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "remote node") {
		t.Fatalf("expected remote node guidance error, got %v", err)
	}

	// Full CLI round-trip (JSON & human-readable output, including peer migration hints).
	srcDir := t.TempDir()
	seedMinimalTestHubDir(t, srcDir)
	db, err := openDB(filepath.Join(srcDir, "herd.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO peers(id,hub_id,name,addrs,mode,status,link_mode,inbound_hash,created_at,updated_at) VALUES('p1','hub_pal_1','Pal','["http://198.51.100.5:7788"]','advise','active','direct','deadbeef',1735550000,1735550000)`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	ss, _ := openSecretStore(srcDir)
	_ = ss.Update("peer:p1", map[string]string{"outbound_token": "clp_cli_test_outbound_token_123456"})

	outZip := filepath.Join(t.TempDir(), "cli-test.zip")
	var outBuf bytes.Buffer
	if err := runBackupCLI([]string{"--dir", srcDir, "--out", outZip, "--include-secrets"}, &outBuf, &outBuf); err != nil {
		t.Fatalf("runBackupCLI: %v\n%s", err, outBuf.String())
	}
	if !strings.Contains(outBuf.String(), "collie restore") || !strings.Contains(outBuf.String(), "collie peer migrate") {
		t.Fatalf("expected migration hints in backup output, got:\n%s", outBuf.String())
	}

	// Dry-run JSON output.
	dstDir := filepath.Join(t.TempDir(), "cli-restored")
	var jsonOut bytes.Buffer
	if err := runRestoreCLI([]string{outZip, "--dir", dstDir, "--dry-run", "--adopt", "--json"}, &jsonOut, &jsonOut); err != nil {
		t.Fatalf("runRestoreCLI(--dry-run --json): %v", err)
	}
	var parsed RestoreResult
	if err := json.Unmarshal(jsonOut.Bytes(), &parsed); err != nil || !parsed.OK || !parsed.DryRun || !parsed.Adopted {
		t.Fatalf("unexpected dry-run JSON: %s (err=%v)", jsonOut.String(), err)
	}

	// Real restore human-readable output.
	outBuf.Reset()
	if err := runRestoreCLI([]string{outZip, "--dir", dstDir, "--adopt"}, &outBuf, &outBuf); err != nil {
		t.Fatalf("runRestoreCLI(adopt): %v", err)
	}
	if !strings.Contains(outBuf.String(), "collie peer migrate") || !strings.Contains(outBuf.String(), "adopted") {
		t.Fatalf("expected adopt & peer migrate hint in restore output, got:\n%s", outBuf.String())
	}

	// parsePeerMigrateOpts & formatPeerMigrateCLI --dry-run coverage.
	opts, err := parsePeerMigrateOpts([]string{"--dry-run", "--retry", "--addr", "http://198.51.100.55:7788/", "--json"}, io.Discard)
	if err != nil || !opts.DryRun || !opts.Retry || !opts.AsJSON || !slices.Equal(opts.Addrs, []string{"http://198.51.100.55:7788"}) {
		t.Fatalf("parsePeerMigrateOpts failed: opts=%+v err=%v", opts, err)
	}
	formatted := formatPeerMigrateCLI(PeerMigrateResult{
		OK:     true,
		DryRun: true,
		Addrs:  []string{"http://198.51.100.55:7788"},
		Summary: PeerMigrateSummary{
			Total:          2,
			WouldPush:      1,
			ManualRequired: 1,
		},
		Results: []PeerMigrateItem{
			{PeerID: "p1", PeerName: "Bob", LinkMode: peerLinkDirect, Status: "would_push", RemoteAddr: "http://198.51.100.5:7788"},
			{PeerID: "p2", PeerName: "Carol", LinkMode: peerLinkPullServer, Status: "manual_required", Hint: "collie peer addr p2 http://198.51.100.55:7788"},
		},
	})
	if !strings.Contains(formatted, "dry-run") || !strings.Contains(formatted, "would_push") || !strings.Contains(formatted, "collie peer migrate --addr http://198.51.100.55:7788") {
		t.Fatalf("unexpected dry-run CLI format:\n%s", formatted)
	}
}
