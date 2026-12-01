package ssh

import (
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// traceEnv names the file that receives the transfer diagnostics. Nothing is
// recorded, and no goroutine runs, unless it is set.
const traceEnv = "MREMOTENG_TRANSFER_LOG"

// traceSink appends timestamped lines to the file named by traceEnv.
type traceSink struct {
	mu   sync.Mutex
	path string
	file *os.File
}

var trace = &traceSink{}

// enabled reports whether diagnostics were requested.
func (s *traceSink) enabled() bool { return os.Getenv(traceEnv) != "" }

// printf writes one line; it is a no-op when diagnostics are off or the file
// cannot be opened (diagnostics must never break a transfer).
func (s *traceSink) printf(format string, args ...any) {
	path := os.Getenv(traceEnv)
	if path == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil || s.path != path {
		if s.file != nil {
			_ = s.file.Close()
			s.file = nil
		}
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		s.file, s.path = file, path
	}
	line := time.Now().Format("15:04:05.000") + " " + fmt.Sprintf(format, args...) + "\n"
	_, _ = s.file.WriteString(line) // best effort: a full disk must not fail the copy
}

// tracedConn counts the bytes and calls of one TCP connection so the sampler can
// report how much each second moved, independent of the SFTP layer above it.
type tracedConn struct {
	net.Conn
	in, out, reads, writes atomic.Int64
	done                   chan struct{}
	once                   sync.Once
}

func newTracedConn(conn net.Conn) *tracedConn {
	traced := &tracedConn{Conn: conn, done: make(chan struct{})}
	go traced.sample(time.Second)
	return traced
}

func (c *tracedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.in.Add(int64(n))
	c.reads.Add(1)
	return n, err
}

func (c *tracedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.out.Add(int64(n))
	c.writes.Add(1)
	return n, err
}

func (c *tracedConn) Close() error {
	c.once.Do(func() { close(c.done) })
	return c.Conn.Close()
}

// sample logs one line per interval while the connection moves data, and a
// heartbeat every ten idle intervals, so a stall shows up as the in-rate going
// to zero while the TCP counters keep changing.
func (c *tracedConn) sample(interval time.Duration) {
	trace.printf("conn %s open", c.Conn.RemoteAddr())
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var lastIn, lastOut, lastReads, lastWrites int64
	idle := 0
	for {
		select {
		case <-c.done:
			trace.printf("conn %s closed", c.Conn.RemoteAddr())
			return
		case <-ticker.C:
		}
		in, out, reads, writes := c.in.Load(), c.out.Load(), c.reads.Load(), c.writes.Load()
		dIn, dOut := in-lastIn, out-lastOut
		active := dIn+dOut > 0
		if !active {
			idle++
			if idle%10 != 0 {
				continue
			}
		}
		trace.printf("conn %s in=%dKB/s out=%dB/s reads=%d writes=%d %s",
			c.Conn.RemoteAddr(), dIn/1024, dOut, reads-lastReads, writes-lastWrites, tcpSnapshot(c.Conn))
		lastIn, lastOut, lastReads, lastWrites = in, out, reads, writes
	}
}
