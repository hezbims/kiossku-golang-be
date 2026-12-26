package register

import "errors"

var (
	// ErrRateLimited indicates the auth provider throttled the registration attempt.
	ErrRateLimited = errors.New("registration rate limited")
	// ErrRegistrationPending indicates the signup outcome could not be confirmed.
	ErrRegistrationPending = errors.New("registration pending")
)
