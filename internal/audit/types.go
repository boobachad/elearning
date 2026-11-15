package audit

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const (
	// OutcomeSuccess records a completed mutating operation.
	OutcomeSuccess = "SUCCESS"
	// OutcomeFailure records a rejected or failed mutating operation.
	OutcomeFailure = "FAILURE"

	// OutcomeFilterAll matches both SUCCESS and FAILURE records.
	OutcomeFilterAll = "ALL"

	// RedactedValue replaces secret values in logs and audit metadata.
	RedactedValue = "[REDACTED]"

	defaultListLimit = 50
	maxListLimit     = 200
)

// Error code returned for invalid audit query parameters.
const ErrCodeBadRequest = "BAD_REQUEST"

// Error represents a domain validation failure in audit queries.
type Error struct {
	Status  int
	Code    string
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error {
	return e.Err
}

// AsError extracts an *audit.Error from err if present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func badRequestError(message string) *Error {
	return &Error{
		Status:  http.StatusBadRequest,
		Code:    ErrCodeBadRequest,
		Message: message,
	}
}

// Entry captures an append-only audit log mutation event to persist.
type Entry struct {
	ActorID         *uuid.UUID
	ActorName       string
	ActorEmail      string
	ActorActiveRole string
	Operation       string
	TargetType      string
	TargetID        string
	Outcome         string
	Metadata        map[string]any
	RequestID       string
}

// LogItem represents a persisted append-only audit log row.
type LogItem struct {
	ID              uuid.UUID      `json:"id"`
	ActorID         *uuid.UUID     `json:"actor_id,omitempty"`
	ActorName       string         `json:"actor_name"`
	ActorEmail      string         `json:"actor_email"`
	ActorActiveRole string         `json:"actor_active_role"`
	Operation       string         `json:"operation"`
	TargetType      string         `json:"target_type"`
	TargetID        string         `json:"target_id"`
	Outcome         string         `json:"outcome"`
	Metadata        map[string]any `json:"metadata"`
	RequestID       string         `json:"request_id"`
	CreatedAt       time.Time      `json:"created_at"`
}

// ListFilter specifies optional filters and pagination for listing audit logs.
type ListFilter struct {
	Outcome   string
	Operation string
	Query     string
	From      *time.Time
	To        *time.Time
	Limit     int
	Offset    int
}

// ListResult holds paginated audit log entries and the total matching count.
type ListResult struct {
	Items []LogItem
	Total int64
}
