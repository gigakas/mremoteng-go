//go:build linux

package ssh

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// tcpSnapshot describes the kernel's view of the connection: round-trip time,
// congestion window, packets awaiting acknowledgement, retransmissions and the
// retransmit timeout. It is what tells a network stall from a slow server.
func tcpSnapshot(conn net.Conn) string {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return "tcp=n/a"
	}
	raw, err := tcp.SyscallConn()
	if err != nil {
		return "tcp=n/a"
	}
	var info *unix.TCPInfo
	var infoErr error
	if err := raw.Control(func(fd uintptr) {
		info, infoErr = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
	}); err != nil || infoErr != nil || info == nil {
		return "tcp=n/a"
	}
	return fmt.Sprintf("rtt=%dms cwnd=%d unacked=%d retrans=%d rto=%dms lastrecv=%dms",
		info.Rtt/1000, info.Snd_cwnd, info.Unacked, info.Total_retrans, info.Rto/1000, info.Last_data_recv)
}
