//go:build !linux

package ui

import (
	"errors"

	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
)

const localTerminalAvailable = false

func openLocalShell(sshclient.TermSize, shellSession) (shellSession, error) {
	return nil, errors.New("local terminals are only available on Linux")
}
