package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"

	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
	"golang.org/x/sys/unix"
)

const localTerminalAvailable = true

type localShell struct {
	master   *os.File
	process  *os.Process
	done     chan struct{}
	close    sync.Once
	closeErr error
}

func openLocalShell(size sshclient.TermSize, parent shellSession) (shellSession, error) {
	cmd, err := localShellCommand(parent)
	if err != nil {
		return nil, err
	}
	master, slave, err := openLocalPTY()
	if err != nil {
		return nil, err
	}
	defer slave.Close() // The shell has its own descriptors after Start.
	session := &localShell{master: master, done: make(chan struct{})}
	if err := session.Resize(size); err != nil {
		_ = master.Close() // Preserve the resize error.
		return nil, fmt.Errorf("size the pseudo-terminal: %w", err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = master.Close() // Preserve the launch error.
		return nil, err
	}
	session.process = cmd.Process
	go func() {
		_ = cmd.Wait() // Reap the child; terminal output reports the end of the session.
		close(session.done)
	}()
	return session, nil
}

func localShellCommand(parent shellSession) (*exec.Cmd, error) {
	path := os.Getenv("SHELL")
	if !filepath.IsAbs(path) {
		path = "/bin/sh"
	}
	cmd := exec.Command(path, "-i")
	if source, ok := parent.(*localShell); ok {
		dir, err := source.workingDirectory()
		if err != nil {
			return nil, fmt.Errorf("read the parent shell's working directory: %w", err)
		}
		cmd.Dir = dir
	} else if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	cmd.Env = append(cmd.Environ(), "TERM=xterm-256color")
	return cmd, nil
}

func (s *localShell) workingDirectory() (string, error) {
	dir, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", s.process.Pid))
	select {
	case <-s.done:
		return "", os.ErrProcessDone
	default:
		return dir, err
	}
}

func openLocalPTY() (*os.File, *os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	// Use RawConn rather than Fd, which makes the file blocking and would
	// prevent Close from waking readers or writers.
	raw, err := master.SyscallConn()
	if err != nil {
		_ = master.Close() // Preserve the connection error.
		return nil, nil, err
	}
	var number int
	var ioctlErr error
	err = raw.Control(func(fd uintptr) {
		number, ioctlErr = unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
		if ioctlErr == nil {
			ioctlErr = unix.IoctlSetPointerInt(int(fd), unix.TIOCSPTLCK, 0)
		}
	})
	if err = errors.Join(err, ioctlErr); err != nil {
		_ = master.Close() // Preserve the ioctl error.
		return nil, nil, fmt.Errorf("unlock the pseudo-terminal: %w", err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close() // Preserve the open error.
		return nil, nil, err
	}
	return master, slave, nil
}

func (s *localShell) Output() io.Reader { return s.master }

func (s *localShell) Input(data []byte) error {
	_, err := s.master.Write(data)
	return err
}

func (s *localShell) Resize(size sshclient.TermSize) error {
	window := unix.Winsize{Col: uint16(size.Cols), Row: uint16(size.Rows)}
	raw, err := s.master.SyscallConn()
	if err != nil {
		return err
	}
	var ioctlErr error
	err = raw.Control(func(fd uintptr) {
		ioctlErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &window)
	})
	return errors.Join(err, ioctlErr)
}

func (s *localShell) Close() error {
	s.close.Do(func() {
		// Hanging up the controlling PTY also notifies its foreground job.
		s.closeErr = s.master.Close()
		if err := s.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			s.closeErr = errors.Join(s.closeErr, err)
		}
		<-s.done
	})
	return s.closeErr
}
