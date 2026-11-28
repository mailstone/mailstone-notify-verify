package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Settings are the preferences of the operator, kept in config.json of the
// configuration folder (the local storage of the web view does not survive
// on every system).
type Settings struct {
	Lang       string `json:"lang"`       // "" follows the system
	Advanced   bool   `json:"advanced"`   // technical panels shown
	Stellar    bool   `json:"stellar"`    // query Horizon during a verification
	Horizon    string `json:"horizon"`    // "" picks the network named in trees.csv
	TSAAnchors string `json:"tsaAnchors"` // PEM of additional timestamping authorities
	WorkDir    string `json:"workDir"`    // where archives are unzipped ("" : the cache folder)
}

func settingsPath(dir string) string { return filepath.Join(dir, "config.json") }

func loadSettings(dir string) (Settings, error) {
	var s Settings
	data, err := os.ReadFile(settingsPath(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	err = json.Unmarshal(data, &s)
	return s, err
}

func saveSettings(dir string, s Settings) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(settingsPath(dir), data, 0o644)
}
