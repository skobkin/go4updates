package update

import (
	"errors"
	"fmt"
	"io"
	"testing"
)

func TestErrorKeepsTheCauseInTheChain(t *testing.T) {
	err := fmt.Errorf("applying: %w", &Error{Summary: "The download failed", Retryable: true, Err: io.ErrUnexpectedEOF})

	var typed *Error
	if !errors.As(err, &typed) || !typed.Retryable {
		t.Fatalf("errors.As did not find the retryable *Error in %v", err)
	}

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("cause lost from %v", err)
	}

	if got, want := typed.Error(), "The download failed: unexpected EOF"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	if got, want := (&Error{Summary: "No update is available"}).Error(), "No update is available"; got != want {
		t.Errorf("Error() without a cause = %q, want %q", got, want)
	}
}
