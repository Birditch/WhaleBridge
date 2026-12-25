// Package integration holds the tests of the program as a whole: a hub and a
// relay staged in this process, computers that sign in to them, and the
// command line as it is typed at those computers. The tests of the engine by
// itself are in tunnel.
//
// There is no code here apart from the tests. They reach into the other
// packages through names those export; nothing outside this module can.
package integration
