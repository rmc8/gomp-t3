package doctor

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rmc8/gomp-t3/internal/notices"
)

// ReportDiscoveryFailure reports a model-discovery contract failure.
func (d *ContractDoctor) ReportDiscoveryFailure(err error) {
	reason := "Error"
	message := ""
	if err != nil {
		message = err.Error()
	}
	d.mu.Lock()
	ver := d.ompVersion
	d.mu.Unlock()
	v := ver
	if v == "" {
		v = "unknown"
	}
	shown := ver
	if shown == "" {
		shown = "?"
	}
	sampleMessage := message
	if sampleMessage == "" {
		sampleMessage = reason
	}
	if len(sampleMessage) > 300 {
		sampleMessage = sampleMessage[:300]
	}
	d.Report(Drift{
		Signature: fmt.Sprintf("discovery-failed:%s:%s", v, reason),
		Side:      "omp",
		Title:     fmt.Sprintf("Model discovery failed with OMP %s", shown),
		Detail:    fmt.Sprintf("omp models --json no longer produces the catalog shape gomp-t3 translates (%s). T3's model selector will fall back to custom models only.", message),
		Sample:    map[string]any{"error": sampleMessage},
	}, ReportOptions{})
}

func isoTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// Report reports a drift, shows rollback guidance on stderr, and files a
// GitHub issue at most once per signature per day.
func (d *ContractDoctor) Report(drift Drift, options ReportOptions) {
	d.mu.Lock()
	lastGood := d.state.LastGood
	currentVersion := d.ompVersion
	shimVersion := d.shimVersion
	issuesEnabled := d.issuesEnabled

	var rolledBackFrom string
	if lastGood != nil && lastGood.OmpVersion != currentVersion {
		rolledBackFrom = lastGood.OmpVersion
	}
	sideText := "T3 Code changed the Pi provider contract"
	if drift.Side == "omp" {
		sideText = "OMP (the provider binary) changed its RPC contract"
	}
	lastGoodLine := "  Last known good: none recorded yet"
	if lastGood != nil {
		shim := "?"
		if lastGood.ShimVersion != nil && *lastGood.ShimVersion != "" {
			shim = *lastGood.ShimVersion
		}
		lastGoodLine = fmt.Sprintf("  Last known good: omp/%s with gomp-t3 shim %s, recorded %s", lastGood.OmpVersion, shim, isoTime(lastGood.At))
	}
	rollbackLine := "  Roll back the side that changed to your previously installed version."
	if rolledBackFrom != "" {
		rollbackLine = fmt.Sprintf("  ROLL BACK OMP to the previously working version: npm install -g omp@%s (or brew/pip equivalent you installed it with)", rolledBackFrom)
	}
	lines := []string{
		"",
		"============================================================",
		"gomp-t3: underlying contract changed!",
		"  Drift: " + drift.Title,
		"  Side:  " + sideText,
		lastGoodLine,
		rollbackLine,
		"  An issue with diagnostics will be filed at https://github.com/" + IssueRepo + "/issues (once per day per drift).",
		"============================================================",
	}
	fmt.Fprintln(os.Stderr, strings.Join(lines, "\n"))

	now := time.Now().UnixMilli()
	lastFiled := d.state.IssuesFiled[drift.Signature]
	if now-lastFiled < IssueRateLimit.Milliseconds() {
		d.mu.Unlock()
		return
	}
	d.state.IssuesFiled[drift.Signature] = now
	saveState(d.state)

	if options.Notify && d.OnNotice != nil {
		seq := d.noticeSeq.Add(1)
		d.OnNotice(notices.NotifyFrame(seq, "gomp-t3 contract drift: "+drift.Title))
	}
	fileIssue := d.FileIssue
	d.mu.Unlock()

	if issuesEnabled {
		if fileIssue != nil {
			fileIssue(drift, lastGood, rolledBackFrom)
		} else {
			go d.fileIssue(drift, lastGood, rolledBackFrom, shimVersion)
		}
	}
}
