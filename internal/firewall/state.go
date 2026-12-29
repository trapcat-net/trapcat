package firewall

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"
)

// staleAfter is when a state is too old to believe.
const staleAfter = time.Minute

// State is how it is going, for the agent and the admin window.
type State struct {
	At      time.Time `json:"at"`
	Blocked int       `json:"blocked"` // how many IPs and networks
	Problem string    `json:"problem"` // empty if it works
}

func (f *Follower) report() {
	if err := WriteState(f.StatePath, State{At: time.Now(), Blocked: len(f.applied), Problem: f.problem}); err != nil {
		f.Log.Warn("could not tell the agent about the firewall", "err", err)
	}
}

// WriteState replaces the state file.
func WriteState(path string, s State) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	for try := 0; ; try++ { // Windows refuses while the agent reads the file
		if err = os.Rename(tmp, path); err == nil || try == 5 {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ReadState returns the last state. If the firewall program does not run,
// that is the Problem.
func ReadState(path string) State {
	const notRunning = "trapcat firewall is not running"
	data, err := os.ReadFile(path) //nolint:gosec // G304: next to the database that the admin chose
	if errors.Is(err, fs.ErrNotExist) {
		return State{Problem: notRunning}
	}
	var s State
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err != nil {
		return State{Problem: "its state cannot be read: " + err.Error()}
	}
	if time.Since(s.At) > staleAfter {
		problem := notRunning
		if s.Problem != "" {
			problem += ": " + s.Problem
		}
		return State{At: s.At, Problem: problem}
	}
	return s
}
