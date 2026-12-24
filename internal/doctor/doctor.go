package doctor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	IssueRepo      = "rmc8/gomp-t3"
	IssueRateLimit = 24 * time.Hour
	SettleWatchdog = 15 * time.Second
)

// ExecFileFunc is the version-probe seam. It mirrors node's execFile callback
// shape: stdout on success, error otherwise.
type ExecFileFunc func(path string, args []string, timeout time.Duration) (string, error)

// Drift describes one contract drift report.
type Drift struct {
	Signature string
	Side      string
	Title     string
	Detail    string
	Sample    any
}

// ReportOptions carries the in-thread notice flag.
type ReportOptions struct {
	Notify bool
}

// DoctorOptions configures a ContractDoctor.
type DoctorOptions struct {
	OmpPath       string
	OmpVersion    string
	ShimVersion   string
	Watchdog      time.Duration
	IssuesEnabled *bool
	ExecFile      ExecFileFunc
}

// ContractDoctor watches the omp<->T3 contract at runtime.
type ContractDoctor struct {
	mu            sync.Mutex
	ompPath       string
	ompVersion    string
	shimVersion   string
	watchdog      time.Duration
	issuesEnabled bool
	state         *State
	settleTimer   *time.Timer
	pendingSettle *string
	execFile      ExecFileFunc
	probedOmp     bool
	noticeSeq     atomic.Int64

	OnSynth   func(string)
	OnNotice  func(string)
	FileIssue func(drift Drift, lastGood *LastGood, rolledBackFrom string)
}

// New builds a doctor and loads the persistent state.
func New(options DoctorOptions) *ContractDoctor {
	issuesEnabled := os.Getenv("OMPT3_ISSUES") != "0"
	if options.IssuesEnabled != nil {
		issuesEnabled = *options.IssuesEnabled && issuesEnabled
	}
	watchdog := options.Watchdog
	if watchdog <= 0 {
		watchdog = SettleWatchdog
	}
	return &ContractDoctor{
		ompPath:       options.OmpPath,
		ompVersion:    options.OmpVersion,
		shimVersion:   options.ShimVersion,
		watchdog:      watchdog,
		issuesEnabled: issuesEnabled,
		state:         loadState(),
		execFile:      options.ExecFile,
	}
}

// StateSnapshot returns a copy-safe reference to the ledger (tests).
func (d *ContractDoctor) StateSnapshot() *State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

// Init wires runtime context after the omp child is resolved.
func (d *ContractDoctor) Init(ompPath, ompVersion, shimVersion string) {
	d.mu.Lock()
	d.ompPath = ompPath
	if ompVersion != "" {
		d.ompVersion = ompVersion
	}
	if shimVersion != "" {
		d.shimVersion = shimVersion
	}
	d.mu.Unlock()
	d.probeOmpVersion()
}

func defaultExecFile(path string, args []string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = nil
	err := cmd.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("Command timed out after %dms", timeout.Milliseconds()) //nolint:staticcheck // error text matches the upstream omp-t3 contract
		}
		return "", err
	}
	return out.String(), nil
}

func (d *ContractDoctor) probeOmpVersion() {
	d.mu.Lock()
	if d.ompVersion != "" || d.ompPath == "" || d.probedOmp {
		d.mu.Unlock()
		return
	}
	d.probedOmp = true
	ompPath := d.ompPath
	execFn := d.execFile
	d.mu.Unlock()

	if execFn == nil {
		execFn = defaultExecFile
		go func() {
			stdout, err := execFn(ompPath, []string{"--version"}, 4*time.Second)
			d.mu.Lock()
			defer d.mu.Unlock()
			if err != nil {
				d.ompVersion = ""
				return
			}
			d.ompVersion = parseVersion(stdout)
		}()
		return
	}
	stdout, err := execFn(ompPath, []string{"--version"}, 4*time.Second)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		d.ompVersion = ""
		return
	}
	d.ompVersion = parseVersion(stdout)
}

var versionRe = regexp.MustCompile(`\bv?(\d+\.\d+\.\d+)\b`)

func parseVersion(output string) string {
	m := versionRe.FindStringSubmatch(output)
	if m == nil {
		return ""
	}
	return m[1]
}

// CurrentOmpVersion returns the cached omp version, or "" while unknown.
func (d *ContractDoctor) CurrentOmpVersion() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ompVersion
}

// NoteSettled records the running versions as the last known good config.
func (d *ContractDoctor) NoteSettled() {
	d.mu.Lock()
	defer d.mu.Unlock()
	ompVersion := d.ompVersion
	if ompVersion == "" {
		return
	}
	shim := d.shimVersion
	var shimPtr *string
	if shim != "" {
		shimPtr = &shim
	}
	if d.state.LastGood != nil && d.state.LastGood.OmpVersion == ompVersion && ptrEqual(d.state.LastGood.ShimVersion, shimPtr) {
		return
	}
	d.state.LastGood = &LastGood{OmpVersion: ompVersion, ShimVersion: shimPtr, At: time.Now().UnixMilli()}
	saveState(d.state)
}

func ptrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
