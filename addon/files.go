// Package addon embeds the in-game addon's code, so `ahc addon install` can install it from the
// binary alone. Its data comes from the NUC into a separate AHC_Data addon (internal/addonsync).
package addon

import "embed"

// Files holds AHC/*.lua and AHC/AHC.toc, without the tests.
//
//go:embed AHC/*.lua AHC/AHC.toc
var Files embed.FS
