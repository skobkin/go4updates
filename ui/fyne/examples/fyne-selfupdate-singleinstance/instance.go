package main

import (
	"context"
	"fmt"
	"net"
)

// This file is the point of the example: an application that allows only one
// instance of itself cannot start its new version from the restart handler. The
// new process would find the old one still holding the lock and give up. The
// handler therefore only records the request and quits, and the new version is
// started once the lock has been released.

// acquireLock takes the single-instance lock: only one process can listen on a
// loopback address, and the system releases it even if the process crashes. A
// real application may prefer a lock file or a named mutex, which an unrelated
// program cannot occupy by accident.
func acquireLock(address string) (release func(), err error) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("another instance is running: %w", err)
	}

	return func() { _ = listener.Close() }, nil
}

// runSingleInstance runs the application under the lock and, if it asks to be
// restarted, starts the new version after releasing it. Anything else that
// only one instance may own, such as an IPC server or a database, must be
// closed by then too.
func runSingleInstance(
	acquire func() (release func(), err error),
	run func() (restart bool),
	start func() error,
) error {
	release, err := acquire()
	if err != nil {
		return err
	}

	restart := func() bool {
		defer release()

		return run()
	}()

	if !restart {
		return nil
	}

	return start()
}
