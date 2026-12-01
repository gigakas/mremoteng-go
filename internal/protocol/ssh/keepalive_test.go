package ssh

import (
	"errors"
	"testing"
	"time"
)

func TestRunKeepAlive_PeerStopsAnswering_ClosesAfterMaxMisses(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	closedConn := make(chan struct{})
	go runKeepAlive(func() error { <-block; return nil }, func() { close(closedConn) },
		make(chan struct{}), 10*time.Millisecond, 10*time.Millisecond, 3)
	select {
	case <-closedConn:
	case <-time.After(2 * time.Second):
		t.Fatal("a peer that never answers must get the connection closed")
	}
}

func TestRunKeepAlive_HealthyPeer_NeverCloses(t *testing.T) {
	closed := make(chan struct{})
	closedConn := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		runKeepAlive(func() error { return nil }, func() { closedConn <- struct{}{} },
			closed, 5*time.Millisecond, 50*time.Millisecond, 3)
		close(done)
	}()
	time.Sleep(100 * time.Millisecond)
	close(closed)
	<-done
	select {
	case <-closedConn:
		t.Fatal("a healthy connection must not be closed")
	default:
	}
}

func TestRunKeepAlive_ProbeError_ClosesImmediately(t *testing.T) {
	closedConn := make(chan struct{})
	go runKeepAlive(func() error { return errors.New("broken pipe") }, func() { close(closedConn) },
		make(chan struct{}), 5*time.Millisecond, time.Second, 3)
	select {
	case <-closedConn:
	case <-time.After(2 * time.Second):
		t.Fatal("a failed probe must close the connection")
	}
}

func TestRekeyThreshold_IsWellBelowOpenSSHDefault(t *testing.T) {
	if rekeyThreshold >= 1<<30 {
		t.Fatalf("rekeyThreshold = %d, want it below 1 GiB so the client rekeys first", rekeyThreshold)
	}
}

func TestTransferConcurrency_EnvOverride_AcceptsOnlySaneValues(t *testing.T) {
	cases := map[string]int{"": defaultConcurrency, "abc": defaultConcurrency, "0": defaultConcurrency, "500": defaultConcurrency, "1": 1, "64": 64}
	for value, want := range cases {
		t.Setenv(concurrencyEnv, value)
		if got := transferConcurrency(); got != want {
			t.Errorf("%s=%q -> %d, want %d", concurrencyEnv, value, got, want)
		}
	}
}

func TestTransferConcurrency_Default_IsSixtyFour(t *testing.T) {
	t.Setenv(concurrencyEnv, "")
	if got := transferConcurrency(); got != 64 {
		t.Fatalf("default concurrency = %d, want 64", got)
	}
}
