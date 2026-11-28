package main

import _ "embed"

// The licence of MailStone Notify Verify and the notices of the third-party
// components it embeds (scripts/mentions-tiers.sh), shown by the About box.

//go:embed LICENSE
var licenseText string

//go:embed THIRD-PARTY-NOTICES.md
var noticesText string

// Legal is the licence and the third-party notices, for the About box.
type Legal struct {
	License string `json:"license"`
	Notices string `json:"notices"`
}

// GetLegal returns the licence and the third-party notices.
func (a *App) GetLegal() Legal {
	return Legal{License: licenseText, Notices: noticesText}
}
