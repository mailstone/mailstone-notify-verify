package main

import "encoding/json"

// productVersion is info.productVersion of wails.json, "dev" if absent: the
// one place the version is written (the About box shows it, Windows stamps
// it in the executable, make check-version holds the changelog and the git
// tag to it).
func productVersion(config []byte) string {
	var c struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if json.Unmarshal(config, &c) != nil || c.Info.ProductVersion == "" {
		return "dev"
	}
	return c.Info.ProductVersion
}
