// Package logs is what the program says while it runs, and the short memory
// of events that the management interface and whale status read back.
//
// The log goes to a file the system appends to on macOS and Windows, and to
// the journal on Linux. Two settings of the environment change how it is
// written.
//
//	WHALE_LOG_LEVEL   debug, info (when unset), warn or error. What is less
//	                  important than that is left out.
//	WHALE_LOG_FORMAT  text (when unset) or json. With json every line is one
//	                  object with time, level and msg, and for the events of
//	                  a connection code, route and peer as well.
//
// Whatever the setting, the log names routes and devices by their ids and
// never an address somebody connected from, a key, or what was carried.
//
// Nothing here knows of relays, hubs or devices: the package imports nothing
// else of this program.
package logs
