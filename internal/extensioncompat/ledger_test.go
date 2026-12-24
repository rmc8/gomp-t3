package extensioncompat

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeferralLedger(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "agent.db")
	compat := filepath.Join(dir, "pi-t3-mcp-extension.compat.ts")
	if err := os.WriteFile(compat, []byte(strings.Repeat("// adapted\n", 32)), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := ReadDeferralLedger(LedgerOptions{ExtensionPath: "/nowhere/compat.ts", AgentDBPath: filepath.Join(dir, "none.db")})
	if missing.Found || missing.Deferrable != nil || missing.Error == "" {
		t.Fatalf("missing db = %+v", missing)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE cache (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	before := ReadDeferralLedger(LedgerOptions{ExtensionPath: compat, AgentDBPath: dbPath})
	if before.Found || before.Error != "" {
		t.Fatalf("no row = %+v", before)
	}
	stat, _ := os.Stat(compat)
	fp := fmt.Sprintf("%d:%v", stat.Size(), float64(stat.ModTime().UnixNano())/1e6)
	insertRow(t, dbPath, DeferralLedgerKey(compat, 1), fmt.Sprintf(`{"fingerprint":%q,"deferrable":false}`, "1:1"))
	insertRow(t, dbPath, DeferralLedgerKey(compat, 3), mustJSON(map[string]any{"fingerprint": fp, "deferrable": true}))
	insertRow(t, dbPath, DeferralLedgerKey(filepath.Join(dir, "other.ts"), 2), `{"fingerprint":"2:2","deferrable":false}`)
	after := ReadDeferralLedger(LedgerOptions{ExtensionPath: compat, AgentDBPath: dbPath})
	if !after.Found || after.Deferrable == nil || !*after.Deferrable {
		t.Fatalf("after = %+v", after)
	}
	if after.Fingerprint == nil || *after.Fingerprint != fp {
		t.Fatalf("fingerprint = %v want %s", after.Fingerprint, fp)
	}
	if after.FingerprintMatches == nil || !*after.FingerprintMatches {
		t.Fatalf("fp matches = %v", after.FingerprintMatches)
	}
	// Stale fingerprint
	if err := os.WriteFile(compat, []byte("// adapted + touched\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale := ReadDeferralLedger(LedgerOptions{ExtensionPath: compat, AgentDBPath: dbPath})
	if stale.FingerprintMatches == nil || *stale.FingerprintMatches {
		t.Fatalf("stale should not match: %+v", stale)
	}
	// Unreadable value
	insertRow(t, dbPath, DeferralLedgerKey("/x.ts", 3), "not json")
	unreadable := ReadDeferralLedger(LedgerOptions{ExtensionPath: "/x.ts", AgentDBPath: dbPath})
	if !unreadable.Found || unreadable.Deferrable != nil || unreadable.Error != "ledger value is not valid JSON" {
		t.Fatalf("unreadable = %+v", unreadable)
	}
}

func insertRow(t *testing.T, dbPath, key, value string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`INSERT OR REPLACE INTO cache (key, value) VALUES (?, ?)`, key, value); err != nil {
		t.Fatal(err)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestDeferralLedgerKey(t *testing.T) {
	if got := DeferralLedgerKey("/a/b.ts", 1); got != "extension_startup:v1:/a/b.ts" {
		t.Fatalf("got %q", got)
	}
	if got := DeferralLedgerKey("/a/b.ts", 3); got != "extension_startup:v3:/a/b.ts" {
		t.Fatalf("got %q", got)
	}
}
