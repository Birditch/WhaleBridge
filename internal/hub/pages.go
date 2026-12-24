package hub

import _ "embed"

//go:embed home.html
var hubHome []byte

//go:embed hub.html
var hubPanel []byte

//go:embed link.html
var hubLink []byte

//go:embed hub.md
var hubGuide string

const CSP = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data: https://avatars.githubusercontent.com; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
