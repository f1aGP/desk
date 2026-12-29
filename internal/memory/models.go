// Package memory stores conversation history, preferences and learning records.
package memory

import (
	"time"
	"unicode/utf8"
)

type Message struct {
	ID      int64  `json:"id"`
	Role    string `json:"role"`
	Text    string `json:"text"`
	At      string `json:"at"`
	Details []byte `json:"-"` // Display-only metadata, never replayed to the model.
}

type Entry struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Date   string `json:"date,omitempty"`
	Scope  string `json:"scope"`
	Status string `json:"status"`
}

// Valid applies the same rules to user entries and agent proposals.
func (e Entry) Valid() bool {
	if e.Text == "" || utf8.RuneCountInString(e.Text) > 320 {
		return false
	}
	if e.Kind == "plan" {
		_, err := time.Parse(time.DateOnly, e.Date)
		return e.Scope == "subject" && err == nil
	}
	return e.Kind == "memory" && (e.Scope == "subject" || e.Scope == "shared") && e.Date == ""
}

type Preferences struct {
	Skill       string `json:"skill"`
	Instruction string `json:"instruction"`
}

type State struct {
	Messages    []Message   `json:"messages"`
	Entries     []Entry     `json:"entries"`
	Preferences Preferences `json:"preferences"`
	Before      int64       `json:"before"`
}
