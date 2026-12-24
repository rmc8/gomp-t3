package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func (d *ContractDoctor) fileIssue(drift Drift, lastGood *LastGood, rolledBackFrom, shimVersion string) {
	current := d.CurrentOmpVersion()
	currentShown := current
	if currentShown == "" {
		currentShown = "?"
	}
	shimShown := shimVersion
	if shimShown == "" {
		shimShown = "?"
	}
	lastGoodVersion := "none"
	if lastGood != nil {
		lastGoodVersion = lastGood.OmpVersion
	}
	sampleData, _ := json.MarshalIndent(drift.Sample, "", "  ")
	sample := string(sampleData)
	if len(sample) > 2000 {
		sample = sample[:2000]
	}
	bodyLines := []string{
		"## Contract drift: " + drift.Signature,
		"",
		"**Side:** " + drift.Side,
		"**Title:** " + drift.Title,
		"",
		"**Detail:** " + drift.Detail,
		"",
		"| | version |",
		"|---|---|",
		"| gomp-t3 shim | " + shimShown + " |",
		"| OMP (current) | " + currentShown + " |",
		"| OMP (last known good) | " + lastGoodVersion + " |",
		"| Go | " + runtime.Version() + " |",
		"| Platform | " + runtime.GOOS + " " + runtime.GOARCH + " |",
		"",
		"**Sample (sanitized, no user content):**",
		"```json",
		sample,
		"```",
	}
	if rolledBackFrom != "" {
		bodyLines = append(bodyLines, "", "User advised to roll back OMP to "+rolledBackFrom+".")
	}
	body := strings.Join(bodyLines, "\n")
	title := fmt.Sprintf("Contract drift (%s): %s", drift.Side, drift.Signature)

	authCtx, authCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer authCancel()
	if err := exec.CommandContext(authCtx, "gh", "auth", "status").Run(); err != nil {
		issueURL := fmt.Sprintf("https://github.com/%s/issues/new?title=%s&body=%s", IssueRepo, url.QueryEscape(title), url.QueryEscape(body))
		fmt.Fprintf(os.Stderr, "gomp-t3: could not auto-file the issue (gh CLI unavailable/unauthenticated).\nFile it manually: %s\n", issueURL)
		return
	}
	createCtx, createCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer createCancel()
	out, err := exec.CommandContext(createCtx, "gh", "issue", "create", "--repo", IssueRepo, "--title", title, "--body", body).Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gomp-t3: failed to file the GitHub issue: %s\n", err.Error())
		return
	}
	fmt.Fprintf(os.Stderr, "gomp-t3: filed contract-drift issue: %s\n", strings.TrimSpace(string(out)))
}
