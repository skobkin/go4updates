package main

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
)

func TestRunSingleInstance(t *testing.T) {
	errLocked := errors.New("locked")

	tests := []struct {
		name    string
		restart bool
		lockErr error
		want    []string
	}{
		{name: "restart starts only after the release", restart: true, want: []string{"acquire", "run", "release", "start"}},
		{name: "a plain exit starts nothing", want: []string{"acquire", "run", "release"}},
		{name: "a second instance does not run", lockErr: errLocked, want: []string{"acquire"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var steps []string

			err := runSingleInstance(
				func() (func(), error) {
					steps = append(steps, "acquire")

					return func() { steps = append(steps, "release") }, tc.lockErr
				},
				func() bool {
					steps = append(steps, "run")

					return tc.restart
				},
				func() error {
					steps = append(steps, "start")

					return nil
				},
			)

			if !errors.Is(err, tc.lockErr) {
				t.Fatalf("err = %v, want %v", err, tc.lockErr)
			}

			if !slices.Equal(steps, tc.want) {
				t.Fatalf("steps = %v, want %v", steps, tc.want)
			}
		})
	}
}

func TestAcquireLockIsExclusiveUntilReleased(t *testing.T) {
	// Borrow a free port for the test.
	probe, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	address := probe.Addr().String()

	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}

	release, err := acquireLock(address)
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}

	if _, err := acquireLock(address); err == nil {
		t.Fatal("a second acquire succeeded while the lock was held")
	}

	release()

	again, err := acquireLock(address)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}

	again()
}
