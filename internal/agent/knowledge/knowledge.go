// Package knowledge is what the AI agent is taught about ViDE before it works.
package knowledge

import _ "embed"

// Guide is the short guide to a ViDE project and TrueDSL (vide.md).
//
//go:embed vide.md
var Guide string
