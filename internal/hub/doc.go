// Package hub is the control plane: accounts, the devices and services that
// belong to them, API keys, signing in, the pages and the API that people and
// devices use, and the answers a relay needs about who may do what.
//
// A hub runs in the process of a relay and makes itself known to it through
// tunnel.Controls; the relay knows it only as a tunnel.Control. Devices know
// it only over HTTP, in the forms that hubapi describes.
package hub
