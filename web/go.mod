// This file keeps the Go tools out of this directory. The frontend's
// dependencies under node_modules carry Go source of their own, which is no
// part of WhaleBridge; with a module boundary here, ./... stops at the door.
// Nothing in this directory is a Go package. What the hub serves is the
// built copy in internal/webui/dist.
module whalebridge/web

go 1.27
