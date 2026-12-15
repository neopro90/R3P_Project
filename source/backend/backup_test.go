package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeBackupTestFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func readBackupTarGzEntries(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("open gzip %s: %v", path, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	entries := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read tar %s: %v", path, err)
		}
		name := strings.TrimSuffix(strings.TrimPrefix(hdr.Name, "/"), "/")
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar entry %s: %v", hdr.Name, err)
		}
		entries[name] = string(data)
	}
	return entries
}

func TestSanitizedBackupContainsNoSecrets(t *testing.T) {
	root := t.TempDir()
	sentinelFiles := map[string]string{
		"etc/config/wireless":          "option key 'WIRELESS_SENTINEL'\n",
		"etc/config/network":           "option password 'NETWORK_SENTINEL'\n",
		"etc/config/ddns":              "option token 'DDNS_SENTINEL'\n",
		"etc/config/firewall":          "option key 'FIREWALL_SENTINEL'\noption name 'safe-rule'\n",
		"etc/r3p/api.key":              "TLS_KEY_SENTINEL",
		"etc/r3p/api-token":            "API_TOKEN_SENTINEL",
		"etc/r3p/aria2.conf":           "rpc-secret=ARIA2_SENTINEL",
		"etc/r3p/backups/wireless.bak": "UCI_BACKUP_SENTINEL",
		"etc/r3p/r3p.db":               "DB_FILE_SENTINEL",
		"etc/r3p/version.json":         `{"version":"test"}`,
		"etc/r3p/SYSTEM_BLUEPRINT.md":  "# safe blueprint",
		"etc/shadow":                   "root:SHADOW_SENTINEL",
		"etc/dropbear/authorized_keys": "DROPBEAR_SENTINEL",
		"etc/crontabs/root":            "* * * * * CRON_SENTINEL",
		"etc/sysupgrade.conf":          "/etc/r3p\n",
		"etc/hosts":                    "127.0.0.1 localhost\n",
		"etc/dnsmasq.conf":             "# safe",
	}
	for rel, body := range sentinelFiles {
		writeBackupTestFile(t, root, rel, body)
	}

	if err := initSettingsDBAt(filepath.Join(t.TempDir(), "r3p.db")); err != nil {
		t.Fatal(err)
	}
	defer closeSettingsDB()
	if err := settingsDBPutRaw(bucketCollections, "ai_memory", []byte(`[{"id":"m1","content":"AI_MEMORY_SENTINEL"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := settingsDBPutRaw(bucketSettings, "adblock", []byte(`{"enabled":true}`)); err != nil {
		t.Fatal(err)
	}
	if err := settingsDBPutRaw(bucketSettings, "autobackup", []byte(`{"enabled":true,"passphrase":"AUTOBACKUP_PASSPHRASE_SENTINEL"}`)); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "sanitized.tar.gz")
	if err := buildSanitizedConfigTarGzAt(dest, root); err != nil {
		t.Fatalf("buildSanitizedConfigTarGzAt: %v", err)
	}
	entries := readBackupTarGzEntries(t, dest)

	for _, name := range []string{
		"etc/config/wireless", "etc/config/network", "etc/config/ddns",
		"etc/r3p/api.key", "etc/r3p/api-token", "etc/r3p/aria2.conf",
		"etc/r3p/backups/wireless.bak", "etc/r3p/r3p.db", "etc/shadow",
		"etc/dropbear/authorized_keys", "etc/crontabs/root",
	} {
		if _, found := entries[name]; found {
			t.Errorf("sanitized backup must not contain %s", name)
		}
	}
	sentinels := []string{
		"WIRELESS_SENTINEL", "NETWORK_SENTINEL", "DDNS_SENTINEL", "FIREWALL_SENTINEL",
		"TLS_KEY_SENTINEL", "API_TOKEN_SENTINEL", "ARIA2_SENTINEL", "UCI_BACKUP_SENTINEL",
		"DB_FILE_SENTINEL", "SHADOW_SENTINEL", "DROPBEAR_SENTINEL", "CRON_SENTINEL",
		"AI_MEMORY_SENTINEL", "AUTOBACKUP_PASSPHRASE_SENTINEL",
	}
	for name, body := range entries {
		for _, sentinel := range sentinels {
			if strings.Contains(body, sentinel) {
				t.Errorf("sanitized entry %s leaked secret sentinel %q", name, sentinel)
			}
		}
	}

	firewall, ok := entries["etc/config/firewall"]
	if !ok {
		t.Fatal("expected sanitized firewall config to remain in archive")
	}
	if strings.Contains(firewall, "FIREWALL_SENTINEL") || !strings.Contains(firewall, "***REDACTED***") {
		t.Fatalf("expected credential-like UCI option to be redacted, got:\n%s", firewall)
	}
	if _, ok := entries["etc/r3p/version.json"]; !ok {
		t.Fatal("expected safe version.json in sanitized archive")
	}
	dbSnap, ok := entries["etc/r3p/r3p-db-sanitized.json"]
	if !ok {
		t.Fatal("expected sanitized settings DB snapshot in archive")
	}
	if strings.Contains(dbSnap, "AI_MEMORY_SENTINEL") {
		t.Fatal("sanitized DB snapshot must not include ai_memory")
	}
}

func TestFullAndDBSnapshotBackupArchives(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"etc/config/wireless":          "option key 'WIRELESS_SENTINEL'\n",
		"etc/config/network":           "option password 'NETWORK_SENTINEL'\n",
		"etc/r3p/api.key":              "TLS_KEY_SENTINEL",
		"etc/r3p/api-token":            "API_TOKEN_SENTINEL",
		"etc/r3p/aria2.conf":           "rpc-secret=ARIA2_SENTINEL",
		"etc/r3p/r3p.db":               "DB_SENTINEL",
		"etc/r3p/version.json":         `{"version":"test"}`,
		"etc/shadow":                   "SHADOW_SENTINEL",
		"etc/passwd":                   "PASSWD_SENTINEL",
		"etc/group":                    "GROUP_SENTINEL",
		"etc/dropbear/authorized_keys": "DROPBEAR_SENTINEL",
		"etc/crontabs/root":            "* * * * * CRON_SENTINEL",
		"etc/samba/smb.conf":           "SMB_SENTINEL",
		"etc/vsftpd.conf":              "FTP_SENTINEL",
		"etc/rc.local":                 "exit 0",
	}
	for rel, body := range files {
		writeBackupTestFile(t, root, rel, body)
	}

	fullDest := filepath.Join(t.TempDir(), "full.tar.gz")
	if err := buildFullConfigTarGzAt(fullDest, root); err != nil {
		t.Fatalf("buildFullConfigTarGzAt: %v", err)
	}
	fullEntries := readBackupTarGzEntries(t, fullDest)
	for name, want := range files {
		got, ok := fullEntries[name]
		if !ok {
			t.Errorf("full backup missing %s", name)
			continue
		}
		if got != want {
			t.Errorf("full backup entry %s content mismatch: got %q want %q", name, got, want)
		}
	}

	dbDest := filepath.Join(t.TempDir(), "db.tar.gz")
	if err := buildSettingsDBSnapshotTarGzAt(dbDest, root); err != nil {
		t.Fatalf("buildSettingsDBSnapshotTarGzAt: %v", err)
	}
	dbEntries := readBackupTarGzEntries(t, dbDest)
	if got := dbEntries["etc/r3p/r3p.db"]; got != "DB_SENTINEL" {
		t.Fatalf("DB-only backup must contain etc/r3p/r3p.db, got %q (entries=%v)", got, dbEntries)
	}
	if _, ok := dbEntries["etc/r3p/version.json"]; !ok {
		t.Fatal("DB-only backup should include version.json")
	}
}

func TestPBKDF2SHA256Vector(t *testing.T) {
	got := hex.EncodeToString(pbkdf2SHA256([]byte("password"), []byte("salt"), 1, 32))
	const want = "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"
	if got != want {
		t.Fatalf("pbkdf2SHA256 vector = %s, want %s", got, want)
	}
}

func TestBackupEncryptionRoundTripAndTamperDetection(t *testing.T) {
	plain := []byte("R3P full backup plaintext payload")
	pass := "correct-horse-battery"
	enc1, err := encryptBackupBytes(plain, pass)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !bytes.HasPrefix(enc1, []byte(encryptedBackupMagic)) {
		t.Fatal("encrypted backup missing magic header")
	}
	enc2, err := encryptBackupBytes(plain, pass)
	if err != nil {
		t.Fatalf("encrypt second: %v", err)
	}
	if bytes.Equal(enc1, enc2) {
		t.Fatal("encryption must use a fresh random salt/nonce per call")
	}
	dec, err := decryptBackupBytes(enc1, pass)
	if err != nil || !bytes.Equal(dec, plain) {
		t.Fatalf("decrypt roundtrip failed: err=%v", err)
	}
	if _, err := decryptBackupBytes(enc1, "wrong-passphrase"); err == nil {
		t.Fatal("wrong passphrase must fail authentication")
	}
	tampered := append([]byte(nil), enc1...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := decryptBackupBytes(tampered, pass); err == nil {
		t.Fatal("tampered ciphertext must fail authentication")
	}
	if _, err := encryptBackupBytes(plain, "short"); err == nil {
		t.Fatal("passphrase shorter than 10 chars must be rejected")
	}

	dir := t.TempDir()
	plainPath := filepath.Join(dir, "plain.bin")
	encPath := filepath.Join(dir, "backup.r3pbak")
	decPath := filepath.Join(dir, "decoded.bin")
	if err := os.WriteFile(plainPath, plain, 0600); err != nil {
		t.Fatal(err)
	}
	if err := encryptBackupFile(plainPath, encPath, pass); err != nil {
		t.Fatal(err)
	}
	ok, err := isEncryptedBackupFile(encPath)
	if err != nil || !ok {
		t.Fatalf("expected encrypted file detection, ok=%t err=%v", ok, err)
	}
	if ok, _ := isEncryptedBackupFile(plainPath); ok {
		t.Fatal("legacy plaintext file must not be detected as encrypted")
	}
	if err := decryptBackupFileToFile(encPath, decPath, pass); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(decPath)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("file decrypt roundtrip failed: err=%v", err)
	}
}

func TestEncryptedBackupStillEnforcesTarSafety(t *testing.T) {
	unsafe := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		linkname string
		body     string
	}{
		{name: "../../etc/shadow", typeflag: tar.TypeReg, body: "EVIL"},
	})
	raw, err := os.ReadFile(unsafe)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := encryptBackupBytes(raw, "backup-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	dec, err := decryptBackupBytes(enc, "backup-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	decPath := filepath.Join(t.TempDir(), "decoded.tar.gz")
	if err := os.WriteFile(decPath, dec, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectTarGzSafety(decPath, false, []string{"etc/"}); err == nil {
		t.Fatal("unsafe tar inside an encrypted backup must still be rejected")
	}
}

func TestAutoBackupCronInjectionAndPassphraseMasking(t *testing.T) {
	for _, bad := range []string{
		"/mnt/sda1/backups;reboot",
		"/mnt/sda1/backups\n* * * * * id",
		"/etc/passwd",
		"relative/path",
		"/mnt/../etc",
		"/mnt/sda1/back ups",
	} {
		if _, err := validateAutoBackupTargetDir(bad); err == nil {
			t.Errorf("expected unsafe target dir %q to be rejected", bad)
		}
	}
	for _, good := range []string{"/mnt/sda1/backups", "/overlay/backups", "/tmp/r3p-backups"} {
		if _, err := validateAutoBackupTargetDir(good); err != nil {
			t.Errorf("expected safe target dir %q to be accepted, got %v", good, err)
		}
	}

	origCrontab := rootCrontabPath
	rootCrontabPath = filepath.Join(t.TempDir(), "crontab-root")
	defer func() { rootCrontabPath = origCrontab }()
	cfg := getDefaultAutoBackupConfig()
	cfg.Enabled = true
	cfg.TargetDir = "/mnt/sda1/backups;id"
	if err := syncAutoBackupToCron(cfg); err == nil {
		t.Fatal("syncAutoBackupToCron must reject a shell-injecting target dir")
	}

	cfg.Passphrase = "super-secret-passphrase"
	pub := publicAutoBackupConfig(cfg)
	if pub.Passphrase == cfg.Passphrase || !strings.HasPrefix(pub.Passphrase, "••••") {
		t.Fatalf("public config must mask the passphrase, got %q", pub.Passphrase)
	}
	if !isListableBackupFileName("r3p-backup-full-20260101-000000.r3pbak") {
		t.Fatal("encrypted auto-backup filenames must be listable")
	}
	if isListableBackupFileName("r3p-backup-full-20260101-000000.txt") {
		t.Fatal("unexpected extension must not be listable")
	}
}

func TestAutoBackupEncryptionEndToEnd(t *testing.T) {
	root := t.TempDir()
	writeBackupTestFile(t, root, "etc/r3p/api.key", "TLS_KEY_SENTINEL")
	writeBackupTestFile(t, root, "etc/config/wireless", "option key 'WIRELESS_SENTINEL'\n")

	origRoot := backupSourceRoot
	backupSourceRoot = root
	defer func() { backupSourceRoot = origRoot }()
	origFile := autoBackupFile
	autoBackupFile = filepath.Join(t.TempDir(), "autobackup.json")
	defer func() { autoBackupFile = origFile }()

	if err := initSettingsDBAt(filepath.Join(t.TempDir(), "r3p.db")); err != nil {
		t.Fatal(err)
	}
	defer closeSettingsDB()

	targetDir := t.TempDir()
	cfg := getDefaultAutoBackupConfig()
	cfg.Encrypt = true
	cfg.Passphrase = "auto-backup-passphrase"
	cfg.TargetDir = targetDir
	if err := saveAutoBackupConfig(cfg); err != nil {
		t.Fatal(err)
	}

	// executeAutoBackup is the CLI/cron entry point and must load the persisted
	// encryption settings itself.
	outPath, err := executeAutoBackup("full", targetDir, 0)
	if err != nil {
		t.Fatalf("encrypted auto backup failed: %v", err)
	}
	if !strings.HasSuffix(outPath, ".r3pbak") {
		t.Fatalf("expected encrypted file extension, got %s", outPath)
	}
	payload, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(payload, []byte(encryptedBackupMagic)) {
		t.Fatal("auto backup marked encrypted is not in the encrypted format")
	}
	if strings.Contains(outPath, cfg.Passphrase) {
		t.Fatal("passphrase must never appear in backup filename")
	}
	decrypted, err := decryptBackupBytes(payload, cfg.Passphrase)
	if err != nil {
		t.Fatalf("decrypt auto backup: %v", err)
	}
	decPath := filepath.Join(t.TempDir(), "decrypted.tar.gz")
	if err := os.WriteFile(decPath, decrypted, 0600); err != nil {
		t.Fatal(err)
	}
	entries := readBackupTarGzEntries(t, decPath)
	if entries["etc/r3p/api.key"] != "TLS_KEY_SENTINEL" {
		t.Fatal("decrypted full auto backup lost the TLS key entry")
	}
	if _, err := decryptBackupBytes(payload, "wrong-auto-passphrase"); err == nil {
		t.Fatal("wrong passphrase must not decrypt auto backup")
	}
	backups := listExistingBackups(targetDir)
	if len(backups) != 1 || backups[0].Name != filepath.Base(outPath) {
		t.Fatalf("expected encrypted backup to be listed, got %+v", backups)
	}
}

func TestAutoBackupPassphrasePreservedWhenMasked(t *testing.T) {
	stored := AutoBackupConfig{Encrypt: true, Passphrase: "stored-secret-passphrase"}
	masked := autoBackupPassphraseMask
	got, err := mergeAutoBackupEncryption(stored, nil, &masked)
	if err != nil {
		t.Fatalf("masked passphrase should be accepted while preserving the stored value: %v", err)
	}
	if got.Passphrase != stored.Passphrase {
		t.Fatal("masked passphrase must preserve the stored passphrase")
	}

	newPass := "new-secret-passphrase"
	got, err = mergeAutoBackupEncryption(stored, nil, &newPass)
	if err != nil || got.Passphrase != newPass {
		t.Fatalf("new passphrase should replace the stored value: err=%v", err)
	}

	disable := false
	got, err = mergeAutoBackupEncryption(stored, &disable, nil)
	if err != nil || got.Encrypt || got.Passphrase != stored.Passphrase {
		t.Fatalf("disabling encryption should preserve the stored passphrase: %+v err=%v", got, err)
	}

	enable := true
	empty := ""
	if _, err := mergeAutoBackupEncryption(AutoBackupConfig{}, &enable, &empty); err == nil {
		t.Fatal("enabling encryption without a valid passphrase must fail")
	}
}
