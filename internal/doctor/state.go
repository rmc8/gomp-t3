package doctor

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/rmc8/gomp-t3/internal/frames"
)

// LastGood records the last cleanly settled omp/shim version pair.
type LastGood struct {
	OmpVersion  string  `json:"ompVersion"`
	ShimVersion *string `json:"shimVersion"`
	At          int64   `json:"at"`
}

// State is the persistent contract-state ledger.
type State struct {
	LastGood    *LastGood        `json:"lastGood"`
	IssuesFiled map[string]int64 `json:"issuesFiled"`
}

// StatePath is the contract-state file location.
func StatePath() string {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, _ := os.UserHomeDir()
		stateHome = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateHome, "omp-t3", "contract-state.json")
}

func loadState() *State {
	data, err := os.ReadFile(StatePath())
	if err == nil {
		var state State
		if json.Unmarshal(data, &state) == nil {
			if state.IssuesFiled == nil {
				state.IssuesFiled = map[string]int64{}
			}
			return &state
		}
	}
	return &State{IssuesFiled: map[string]int64{}}
}

func saveState(state *State) {
	path := StatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	_ = frames.AtomicWriteFile(path, data)
}
