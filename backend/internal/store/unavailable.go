package store

import (
	"errors"
	"fmt"
)

// UnavailableError marks a storage failure that is not a missing record, such
// as DynamoDB throttling, a timeout or a network error. Handlers answer it
// with 503 and Retry-After, never with 401, 403, 404 or another 4xx.
type UnavailableError struct {
	Err error
}

func (e *UnavailableError) Error() string { return fmt.Sprintf("storage unavailable: %v", e.Err) }
func (e *UnavailableError) Unwrap() error { return e.Err }

// StorageFault returns nil for nil, ErrNotFound unchanged, and any other
// storage error wrapped as UnavailableError.
func StorageFault(err error) error {
	if err == nil || errors.Is(err, ErrNotFound) {
		return err
	}
	if IsUnavailable(err) {
		return err
	}
	return &UnavailableError{Err: err}
}

// IsUnavailable reports whether err is a storage failure other than not-found.
func IsUnavailable(err error) bool {
	var u *UnavailableError
	return errors.As(err, &u)
}

// MissingOrFault is for a lookup whose error is about to be reported as a
// client error: a missing record stays ErrNotFound, anything else becomes
// UnavailableError.
func MissingOrFault(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	return StorageFault(err)
}
