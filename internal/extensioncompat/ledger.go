package extensioncompat

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// DeferralLedgerKey builds the ledger key omp records startup-safety under.
func DeferralLedgerKey(extensionPath string, version int) string {
	return fmt.Sprintf("extension_startup:v%d:%s", version, extensionPath)
}

// LedgerResult reports omp's deferred-extension ledger row for the adapted
// copy. Failures are reported as data, never thrown.
type LedgerResult struct {
	ExtensionPath      string
	DBPath             string
	Found              bool
	Deferrable         *bool
	Fingerprint        *string
	FingerprintMatches *bool
	Error              string
}

// LedgerOptions overrides the default paths (mainly for tests).
type LedgerOptions struct {
	ExtensionPath string
	AgentDBPath   string
}

// ReadDeferralLedger reads omp's deferred-extension ledger row for the
// adapted compat copy.
func ReadDeferralLedger(options LedgerOptions) LedgerResult {
	extensionPath := options.ExtensionPath
	if extensionPath == "" {
		extensionPath = DefaultCachePath()
	}
	dbPath := options.AgentDBPath
	if dbPath == "" {
		dbPath = DefaultAgentDBPath()
	}
	result := LedgerResult{ExtensionPath: extensionPath, DBPath: dbPath}

	if _, err := os.Stat(dbPath); err != nil {
		result.Error = fmt.Sprintf("ledger db not found at %s (first omp launch pending?)", dbPath)
		return result
	}

	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", dbPath))
	if err != nil {
		result.Error = fmt.Sprintf("cannot read ledger: %s", err.Error())
		return result
	}
	defer func() { _ = db.Close() }()

	rows, err := db.Query("SELECT key, value FROM cache WHERE key LIKE ?", "extension_startup:v%")
	if err != nil {
		result.Error = fmt.Sprintf("cannot read ledger: %s", err.Error())
		return result
	}
	defer func() { _ = rows.Close() }()

	prefix := "extension_startup:v"
	var newest any
	newestVersion := 0
	for rows.Next() {
		var key string
		var value any
		if err := rows.Scan(&key, &value); err != nil {
			continue
		}
		str, ok := value.(string)
		if !ok {
			continue
		}
		var rest string
		valid := false
		if strings.HasPrefix(key, prefix) {
			rest = key[len(prefix):]
			valid = true
		}
		if !valid {
			continue
		}
		sep := strings.Index(rest, ":")
		if sep == -1 || rest[sep+1:] != extensionPath {
			continue
		}
		versionStr := rest[:sep]
		version := 0
		if versionStr != "" {
			n, err := strconv.Atoi(versionStr)
			if err != nil {
				continue
			}
			version = n
		}
		if version <= newestVersion {
			continue
		}
		newestVersion = version
		newest = str
	}
	if err := rows.Err(); err != nil {
		result.Error = fmt.Sprintf("cannot read ledger: %s", err.Error())
		return result
	}
	if newest != nil {
		result.Found = true
		var parsed map[string]any
		if err := json.Unmarshal([]byte(newest.(string)), &parsed); err != nil {
			result.Error = "ledger value is not valid JSON"
		} else {
			deferrable := parsed["deferrable"] == true
			result.Deferrable = &deferrable
			if fp, ok := parsed["fingerprint"].(string); ok {
				result.Fingerprint = &fp
			}
		}
	}

	if result.Fingerprint != nil {
		st, err := os.Stat(extensionPath)
		if err != nil {
			result.FingerprintMatches = nil
		} else {
			parts := strings.Split(*result.Fingerprint, ":")
			matches := false
			if len(parts) >= 2 {
				bytes, err1 := strconv.ParseFloat(parts[0], 64)
				mtimeMs, err2 := strconv.ParseFloat(parts[1], 64)
				if err1 == nil && err2 == nil {
					size := float64(st.Size())
					mt := float64(st.ModTime().UnixNano()) / 1e6
					matches = size == bytes && math.Abs(mt-mtimeMs) <= 1
				}
			}
			result.FingerprintMatches = &matches
		}
	}
	return result
}
