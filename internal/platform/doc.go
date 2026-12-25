// Package platform is what this program needs of the computer it runs on:
// where its files go, the background service of each system (launchd,
// systemd, the Windows service manager), which package manager installed the
// program, the lock that keeps two copies from writing the same state, the
// terminal, and text that is safe to print on one.
//
// It knows nothing of hubs, relays or accounts.
package platform
