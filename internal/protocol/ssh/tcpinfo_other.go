//go:build !linux

package ssh

import "net"

// tcpSnapshot is only available on Linux; elsewhere the byte counters alone are
// logged.
func tcpSnapshot(net.Conn) string { return "tcp=n/a" }
