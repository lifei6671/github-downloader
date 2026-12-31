package app

import "errors"

// Only a successfully discovered root can leave this refresh awaiting a file.
type relayFileFailure struct{ error }

func (e relayFileFailure) Unwrap() error { return e.error }

// RelayUpdateResult describes what an explicit refresh actually applied.
// Discovering a newer signed root alone does not activate a new list.
type RelayUpdateResult string

const (
	RelayUpdated         RelayUpdateResult = "relay_updated"
	RelayUnchanged       RelayUpdateResult = "relay_unchanged"
	RelayInactive        RelayUpdateResult = "relay_inactive"
	RelayPending         RelayUpdateResult = "relay_pending"
	RelayRevocationsOnly RelayUpdateResult = "relay_revoked_only"
	RelayExpired         RelayUpdateResult = "relay_expired"
	RelayNoPublication   RelayUpdateResult = "relay_no_publication"
	RelayRefreshFailed   RelayUpdateResult = "relay_refresh_failed"
)

func (s RelayUpdateStatus) Result(err error) RelayUpdateResult {
	var file relayFileFailure
	switch {
	case s.Authorized && s.Pending && errors.As(err, &file):
		return RelayPending
	case err != nil:
		return RelayRefreshFailed
	case !s.Authorized:
		return RelayInactive
	case s.RevocationsOnly:
		return RelayRevocationsOnly
	case s.Expired:
		return RelayExpired
	case s.Pending:
		return RelayPending
	case s.Latest == emptyCount:
		return RelayNoPublication
	case s.Unchanged:
		return RelayUnchanged
	default:
		return RelayUpdated
	}
}
