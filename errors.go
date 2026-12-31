package roborocksdk

import (
	"errors"
	"fmt"
)

var (
	// ErrUnauthorized means the account's credentials are no longer accepted
	// and the user has to log in again.
	ErrUnauthorized = errors.New("roborocksdk: not authorized")
	// ErrInvalidCode means the emailed login code was wrong or has expired.
	ErrInvalidCode = errors.New("roborocksdk: invalid login code")
	// ErrAccountNotFound means no Roborock account uses the email address.
	// Mi Home accounts are not Roborock accounts.
	ErrAccountNotFound = errors.New("roborocksdk: account not found")
	// ErrRateLimited means too many login codes were requested.
	ErrRateLimited = errors.New("roborocksdk: too many requests")
	// ErrAgreementRequired means the user agreement has to be accepted in the
	// Roborock app first.
	ErrAgreementRequired = errors.New("roborocksdk: user agreement not accepted")
	// ErrUnsupportedDevice means the device does not use protocol version 1.0.
	ErrUnsupportedDevice = errors.New("roborocksdk: unsupported device")
	// ErrUnsupportedMethod means the vacuum does not know the method called.
	ErrUnsupportedMethod = errors.New("roborocksdk: method not supported by the vacuum")
	// ErrNothingToResume means there is no unfinished cleaning.
	ErrNothingToResume = errors.New("roborocksdk: no cleaning to resume")
	// ErrClosed means the Device was closed.
	ErrClosed = errors.New("roborocksdk: device is closed")
)

// APIError is an error reported by Roborock's cloud. Use [errors.Is] with the
// sentinel errors of this package to recognise the common ones.
type APIError struct {
	Path       string // the endpoint called
	StatusCode int    // the HTTP status
	Code       int    // Roborock's own code, if any
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("roborocksdk: %s: %s (HTTP status %d, code %d)", e.Path, e.Message, e.StatusCode, e.Code)
}

// Is reports whether e corresponds to one of this package's sentinel errors.
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.StatusCode == 401 || e.Code == 2010
	case ErrInvalidCode:
		return e.Code == 2018
	case ErrAccountNotFound:
		return e.Code == 2008 || e.Code == 3039
	case ErrRateLimited:
		return e.StatusCode == 429 || e.Code == 9002
	case ErrAgreementRequired:
		return e.Code == 3006 || e.Code == 3009
	}
	return false
}

// DeviceError is an error a vacuum returned in response to a command.
type DeviceError struct {
	Method  string
	Code    int
	Message string
}

func (e *DeviceError) Error() string {
	if e.Code == 0 {
		return fmt.Sprintf("roborocksdk: %s: vacuum answered %q", e.Method, e.Message)
	}
	return fmt.Sprintf("roborocksdk: %s: vacuum returned error %d: %s", e.Method, e.Code, e.Message)
}
