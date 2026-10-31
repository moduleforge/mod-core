package apiresp

import "net/http"

// ActionRequiredError is an error that WriteError renders as the
// action-required envelope with the action code's bound status. A service
// or an Authorizer returns it (or wraps it with fmt.Errorf("...: %w", err))
// when a request cannot proceed until the client completes a flow, such as
// a step-up re-authentication, and the HTTP layer needs no special-casing:
// the handler's existing WriteError call renders the action.
//
// Build one with ActionRequired; the fields are unexported, so that is the
// only way to obtain a usable value. A value is immutable after
// construction, so it is safe to hold in a package-level var and to return
// from many concurrent requests. Callers match it with errors.Is (pointer
// identity) or recover it with errors.As against *ActionRequiredError.
type ActionRequiredError struct {
	action  ActionCode
	message string
	path    string
	data    any
}

// ActionRequired builds the error WriteError renders as the action-required
// envelope for action, via WriteActionRequired.
//
// Caller obligations are those of WriteActionRequired:
//   - message MUST be safe to show to the end user.
//   - path MUST be application-relative (no URL scheme, no "//"-prefixed
//     authority). ActionRequired panics if it is not, so the programmer
//     error surfaces where the error is built rather than where it is
//     written. As with WriteActionRequired, callers' HTTP servers MUST
//     install panic-recovery middleware.
//   - data MUST contain only minimal, non-sensitive state the destination
//     needs to render the action; it MUST NOT carry internal identifiers,
//     tokens, or other server-internal state. Nil (including a typed nil)
//     omits the "data" member.
//
// Example, a module declaring its step-up error from its own registered
// ActionCode:
//
//	var stepUpCode = apiresp.ActionCode{Code: "users.step_up_required", Status: http.StatusConflict}
//
//	var ErrStepUpRequired = apiresp.ActionRequired(stepUpCode, "Confirm your identity to continue.", "/step-up", nil)
//
//	// In a service or Authorizer:
//	return fmt.Errorf("remove login method: %w", ErrStepUpRequired)
//
//	// In a handler, unchanged:
//	apiresp.WriteError(w, r, err) // 409 {"action":{"code":"users.step_up_required",...}}
func ActionRequired(action ActionCode, message, path string, data any) error {
	if !isAppRelativePath(path) {
		panic("apiresp: ActionRequired: action.path is not application-relative (open-redirect guard): " + path)
	}
	return &ActionRequiredError{action: action, message: message, path: path, data: data}
}

// Error implements the error interface. The text is for logs only and is
// never sent to clients: WriteError renders the action envelope from the
// carried fields, not from this string.
func (e *ActionRequiredError) Error() string {
	if e == nil {
		return "action required: <nil>"
	}
	return "action required: " + e.action.Code
}

// Unwrap keeps status-consistent classification: it returns ErrConflict for
// a 409 action, ErrForbidden for a 403 action, and nil for any other status
// (503 included). A caller that branches on errors.Is(err, ErrConflict)
// therefore still sees a 409 step-up refusal as a conflict.
func (e *ActionRequiredError) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.action.Status {
	case http.StatusConflict:
		return ErrConflict
	case http.StatusForbidden:
		return ErrForbidden
	default:
		return nil
	}
}

// Action returns the ActionCode the error was built with.
func (e *ActionRequiredError) Action() ActionCode {
	if e == nil {
		return ActionCode{}
	}
	return e.action
}
