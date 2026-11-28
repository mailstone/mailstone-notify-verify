package tsav

import (
	"bytes"
	"os"
	"testing"
)

// The verifier's anchors are a copy of the file the sender embeds (written
// in every proof archive as tsa/ancres.pem and shipped in the image): the
// two must never drift. The check runs when both modules are present.
func TestAnchorsMatchTheSenderCopy(t *testing.T) {
	other, err := os.ReadFile("../../../notify/internal/export/anchors/uanataca-anchors.pem")
	if err != nil {
		t.Skip("sender module not beside the verifier")
	}
	if !bytes.Equal(other, embeddedAnchors) {
		t.Fatal("apps/notify/internal/export/anchors/uanataca-anchors.pem and apps/notify-verify/internal/tsav/anchors/uanataca-anchors.pem differ")
	}
}
