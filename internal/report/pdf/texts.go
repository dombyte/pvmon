package pdf

import (
	_ "embed" // texts
	"encoding/json"
)

// textsJSON holds every text of the PDF: key → [English, German].
//
//go:embed texts.json
var textsJSON []byte

// texts parses the texts per document, so the package keeps no global lookup map
// (AGENTS.md section 4).
func texts() map[string][2]string {
	var m map[string][2]string
	_ = json.Unmarshal(textsJSON, &m) //nolint:errcheck // embedded; TestTextKeys checks it
	return m
}
