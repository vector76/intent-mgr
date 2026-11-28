// Package dcg holds the rule packs of Jeffrey Emanuel's Destructive Command Guard (DCG),
// extracted from its Rust sources by scripts/dcg. The data is a derivative of DCG and is
// under DCG's licence, rider included (LICENSE in this directory), not this repository's.
package dcg

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed packs.json
var packsJSON []byte

// Rule is one safe or destructive pattern.
type Rule struct {
	Name        string   `json:"name"`
	Re          string   `json:"re"`
	Severity    string   `json:"severity,omitempty"` // critical, high, medium, low (destructive only)
	Reason      string   `json:"reason,omitempty"`
	Explanation string   `json:"explanation,omitempty"`
	Executables []string `json:"executables,omitempty"` // the rule only fires inside a segment run by one of these
	Semantic    bool     `json:"semantic,omitempty"`    // decided by code, not by its regex
	Instead     []string `json:"instead,omitempty"`
}

// Pack is a group of rules about one tool or area.
type Pack struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords"`
	Default     bool     `json:"default"` // on unless turned off
	Windows     bool     `json:"windows"` // on by default on Windows or for a PowerShell/cmd command
	Safe        []Rule   `json:"safe"`
	Destructive []Rule   `json:"destructive"`
}

// Data is the whole set, packs in DCG's evaluation order.
type Data struct {
	Source  string              `json:"source"`
	Presets map[string][]string `json:"presets"`
	Packs   []Pack              `json:"packs"`
}

var (
	once sync.Once
	data Data
	err  error
)

// Load parses the embedded packs (once).
func Load() (*Data, error) {
	once.Do(func() { err = json.Unmarshal(packsJSON, &data) })
	return &data, err
}
