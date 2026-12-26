package content

import (
	"crypto/sha256"
	"fmt"
)

// ofFile describes a file by what tells it from another one
// (docs/design/monitoring.md, Files).
func ofFile(body []byte) *Content {
	if len(body) == 0 {
		return &Content{Empty: true, File: true}
	}
	return &Content{Markdown: fmt.Sprintf("Size: %d bytes\n\nSHA-256: %x", len(body), sha256.Sum256(body)), File: true}
}
