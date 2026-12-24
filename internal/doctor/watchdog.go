package doctor

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ObserveDownstream observes a downstream frame for the settle watchdog.
func (d *ContractDoctor) ObserveDownstream(line string) {
	if strings.Contains(line, `"prompt_result"`) {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(line), &parsed); err == nil {
			if parsed["type"] == "prompt_result" && parsed["agentInvoked"] == true && parsed["sessionSettled"] == true {
				status := "completed"
				if s, ok := parsed["status"].(string); ok && s != "" {
					status = s
				}
				d.mu.Lock()
				d.pendingSettle = &status
				if d.settleTimer != nil {
					d.settleTimer.Stop()
				}
				d.settleTimer = time.AfterFunc(d.watchdog, d.onSettleWatchdog)
				d.mu.Unlock()
			}
		}
		return
	}
	if strings.Contains(line, `"session_settled"`) {
		d.mu.Lock()
		if d.settleTimer != nil {
			d.settleTimer.Stop()
			d.settleTimer = nil
		}
		d.pendingSettle = nil
		d.mu.Unlock()
	}
}

func (d *ContractDoctor) onSettleWatchdog() {
	d.mu.Lock()
	status := "completed"
	if d.pendingSettle != nil {
		status = *d.pendingSettle
	}
	d.pendingSettle = nil
	d.settleTimer = nil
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
	d.Report(Drift{
		Signature: "settle-missing:" + v,
		Side:      "omp",
		Title:     fmt.Sprintf("OMP %s stopped emitting session_settled after a settled prompt_result", shown),
		Detail:    "T3 Code only finalizes turns on Pi agent_settled, which gomp-t3 synthesizes from OMP session_settled. OMP announced settlement (prompt_result with sessionSettled=true) but never wrote the session_settled frame, so turns would hang forever. gomp-t3 synthesized the settle frame as a stopgap.",
		Sample:    map[string]any{"expected": "session_settled within 15s of prompt_result {agentInvoked:true, sessionSettled:true}"},
	}, ReportOptions{Notify: true})
	settle := fmt.Sprintf(`{"type":"agent_settled","aborted":%t}`, status == "aborted") + "\n"
	if d.OnSynth != nil {
		d.OnSynth(settle)
	}
}

// Stop cancels the settle watchdog.
func (d *ContractDoctor) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.settleTimer != nil {
		d.settleTimer.Stop()
		d.settleTimer = nil
	}
}
