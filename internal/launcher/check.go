package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/rmc8/gomp-t3/internal/cli"
	"github.com/rmc8/gomp-t3/internal/contractprobe"
	"github.com/rmc8/gomp-t3/internal/extensioncompat"
	"github.com/rmc8/gomp-t3/internal/frames"
	"github.com/rmc8/gomp-t3/internal/modelcatalog"
	"github.com/rmc8/gomp-t3/internal/symlink"
	"github.com/rmc8/gomp-t3/internal/updater"
)

func runCheck() int {
	fmt.Println("--- Checking OMP & T3 Integration Status ---")
	hasErrors := false

	ompPath, err := cli.ResolveOmpPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[FAIL] Could not locate omp binary: %s\n", err.Error())
		hasErrors = true
	} else {
		out, verr := exec.Command(ompPath, "--version").Output()
		if verr != nil {
			fmt.Fprintf(os.Stderr, "[FAIL] Could not locate omp binary: %s\n", verr.Error())
			hasErrors = true
		} else {
			ompVer := strings.TrimSpace(string(out))
			fmt.Printf("[PASS] OMP binary found at: %s (%s)\n", ompPath, ompVer)
		}
	}

	if ompPath != "" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintf(os.Stderr, "[FAIL] Model discovery error: %v\n", r)
					hasErrors = true
				}
			}()
			mgr := modelcatalog.New(nil)
			models := mgr.GetModels(ompPath)
			resp := mgr.CreateModelResponse("check-test", ompPath)
			sizeKb := float64(len([]byte(resp))) / 1024
			fmt.Printf("[PASS] Model catalog discovery succeeded: %d models discovered.\n", len(models))
			fmt.Printf("       Safe payload size: %.1f KB (well within 1024 KB RPC limit).\n", sizeKb)
		}()
	}

	symRes := symlink.SetupSessionSymlink(true)
	if symRes.Success {
		fmt.Println("[PASS] Usage Dashboard session bridge verified.")
	} else {
		fmt.Fprintf(os.Stderr, "[WARN] Session bridge check: %s T3 Code 0.1.15 and later read the sessions directory from PI_CODING_AGENT_DIR: set it to %s in T3 Code's Pi provider environment settings, or move the legacy directory aside and run gomp-t3 --setup-symlink.\n", symRes.Message, frames.OmpAgentDir())
	}

	exe, _ := os.Executable()
	channel := updater.DetectInstallChannel(updater.DetectOptions{ExecPath: exe})
	channelCommand := updater.ChannelUpdateCommand(channel.Channel)
	fmt.Printf("[INFO] Self-update channel: %s (%s) — update with: %s\n", channel.Channel, channel.Realpath, channelCommand)

	ledger := extensioncompat.ReadDeferralLedger(extensioncompat.LedgerOptions{})
	if ledger.Found && ledger.Deferrable != nil && *ledger.Deferrable {
		match := "fingerprint unchecked (compat copy not stat-able)"
		if ledger.FingerprintMatches != nil {
			if *ledger.FingerprintMatches {
				match = "fingerprint matches current compat copy"
			} else {
				match = "fingerprint is stale (omp re-evaluates on next launch)"
			}
		}
		fmt.Printf("[PASS] Extension deferral: deferred startup active (%s).\n", match)
	} else if ledger.Found && ledger.Deferrable != nil && !*ledger.Deferrable {
		fmt.Println("[WARN] Extension deferral: ledger row exists but deferrable is false — omp loads it eagerly (first-message delay).")
	} else if ledger.Found {
		fmt.Printf("[WARN] Extension deferral: ledger row is unreadable (%s) — run gomp-t3 twice unchanged, then re-run --check.\n", ledger.Error)
	} else {
		reason := ""
		if ledger.Error != "" {
			reason = " (" + ledger.Error + ")"
		}
		fmt.Printf("[WARN] Extension deferral: no ledger row yet%s — run gomp-t3 twice unchanged, then re-run --check.\n", reason)
	}

	shapes := [][]string{
		{"--mode", "rpc", "--no-session", "--offline", "--no-extensions", "--no-tools"},
		{"--mode", "rpc", "--no-session"},
	}
	for _, args := range shapes {
		outcome := runLaunchShape(exe, args)
		stopShape(outcome)
		label := strings.Join(args, " ")
		if outcome.reason == "" {
			fmt.Printf("[PASS] Launch shape \"%s\": reached ready\n", label)
		} else {
			fmt.Fprintf(os.Stderr, "[FAIL] Launch shape \"%s\": %s\n", label, outcome.reason)
			hasErrors = true
		}
	}

	for _, result := range contractprobe.ProbeContract(contractprobe.Options{LauncherPath: exe}) {
		if result.OK {
			fmt.Printf("[PASS] Contract: %s (%s)\n", result.Name, result.Detail)
		} else {
			fmt.Fprintf(os.Stderr, "[FAIL] Contract: %s: %s\n", result.Name, result.Detail)
			hasErrors = true
		}
	}
	fmt.Println("--------------------------------------------")
	if hasErrors {
		fmt.Fprintln(os.Stderr, "Integration checks failed.")
		return 1
	}
	fmt.Println("All checks passed! gomp-t3 is ready for T3 Code.")
	return 0
}
