package common

import (
	"github.com/rakyll/statik/fs"
)

// Web is the statik namespace for embedded web assets.
const Web = "web"

func init() {
	// Paste the generated data string from the old statik.go here.
	// (Empty zip placeholder shown; replace with the real generated blob.)
	data := "PK\x05\x06\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	fs.RegisterWithNamespace(Web, data)
}