package storage

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// MaxFileSizeBytes is the maximum allowed file size (200 MiB).
const MaxFileSizeBytes int64 = 200 * 1024 * 1024

// PresignTTL is the expiration duration for presigned PUT and GET URLs.
const PresignTTL = 15 * time.Minute

// Domain error codes returned by storage operations.
const (
	ErrCodeBadRequest          = "BAD_REQUEST"
	ErrCodeForbidden           = "FORBIDDEN"
	ErrCodeNotFound            = "NOT_FOUND"
	ErrCodeSessionLocked       = "SESSION_LOCKED"
	ErrCodeArchivesProhibited  = "ARCHIVES_PROHIBITED"
	ErrCodeFileTooLarge        = "FILE_TOO_LARGE"
	ErrCodeInvalidSHA256       = "INVALID_SHA256"
	ErrCodeFileAlreadyExists   = "FILE_ALREADY_EXISTS"
	ErrCodeUploadNotFound      = "UPLOAD_NOT_FOUND"
	ErrCodeSizeMismatch        = "SIZE_MISMATCH"
	ErrCodeUploadFailed        = "UPLOAD_FAILED"
	ErrCodeStorageUnavailable  = "STORAGE_UNAVAILABLE"
)

// UploadStatus values for FileObject.
const (
	UploadStatusPending  = "PENDING"
	UploadStatusComplete = "COMPLETE"
	UploadStatusFailed   = "FAILED"
)

// Error represents a domain error in storage operations mapped to an HTTP status.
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

// AsError extracts a *storage.Error from err if present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func newError(status int, code, message string, cause error) *Error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
		Err:     cause,
	}
}

func badRequestError(code, message string) *Error {
	return newError(http.StatusBadRequest, code, message, nil)
}

func forbiddenError(code, message string) *Error {
	return newError(http.StatusForbidden, code, message, nil)
}

func notFoundError(message string) *Error {
	return newError(http.StatusNotFound, ErrCodeNotFound, message, nil)
}

func conflictError(code, message string) *Error {
	return newError(http.StatusConflict, code, message, nil)
}

// FileObject represents a persisted binary material inside a MaterialSection.
type FileObject struct {
	ID                uuid.UUID
	MaterialSectionID uuid.UUID
	SessionID         uuid.UUID
	Filename          string
	ObjectKey         string
	ContentType       string
	SizeBytes         int64
	SHA256Hex         string
	UploadStatus      string
	UploadedBy        uuid.UUID
	CreatedAt         time.Time
	CompletedAt       *time.Time
}

// PresignUploadInput captures parameters for initiating a direct-to-S3 file upload.
type PresignUploadInput struct {
	SessionID         uuid.UUID
	MaterialSectionID *uuid.UUID
	SectionName       *string
	Filename          string
	ContentType       string
	SizeBytes         int64
	SHA256Hex         string
	ReplaceFileID     *uuid.UUID
}

// PresignUploadResult holds the pending FileObject ID and vanilla presigned PUT URL.
type PresignUploadResult struct {
	FileID            uuid.UUID
	MaterialSectionID uuid.UUID
	ObjectKey         string
	UploadURL         string
	Method            string
	ExpiresAt         time.Time
}

// PresignDownloadResult holds a presigned GET URL and metadata for downloading a FileObject.
type PresignDownloadResult struct {
	FileID      uuid.UUID
	Filename    string
	ContentType string
	SizeBytes   int64
	DownloadURL string
	ExpiresAt   time.Time
}
