// Package tunnel is the data plane: the engine that carries streams between
// a device, a relay and an access side, the wire protocol they speak, the
// configuration each of them starts with, and the relay as a running service
// with its local management interface.
//
// Nothing here knows the name of any program whose traffic is carried, and
// nothing here knows accounts. Who may do what is asked of a Control, which
// the hub provides when a relay runs beside one; a relay without a hub is
// governed by its configuration alone.
package tunnel
