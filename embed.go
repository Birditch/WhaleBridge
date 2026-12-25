// Package whalebridge holds what the program carries of the files at the
// root of the repository. The program itself is in cmd/whale and internal.
package whalebridge

import _ "embed" // for the directives below

// InstallScript is install.sh, as a hub hands it out. The script stays at the
// root, where people and other documents point to it, and a file can only be
// embedded from the directory it is in.
//
//go:embed install.sh
var InstallScript string
