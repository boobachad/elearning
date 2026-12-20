package storage

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/apperr"
)

// MaxFileSizeBytes is the maximum allowed file size (200 MiB).
const MaxFileSizeBytes int64 = 200 * 1024 * 1024

// PresignTTL is the expiration duration for presigned PUT and GET URLs.
const PresignTTL = 15 * time.Minute

// Domain error codes returned by storage operations.
const (
	ErrCodeBadRequest            = "BAD_REQUEST"
	ErrCodeForbidden             = "FORBIDDEN"
	ErrCodeNotFound              = "NOT_FOUND"
	ErrCodeSessionLocked         = "SESSION_LOCKED"
	ErrCodeArchivesProhibited    = "ARCHIVES_PROHIBITED"
	ErrCodeMacroDocumentRejected = "MACRO_DOCUMENT_REJECTED"
	ErrCodeInvalidFileType       = "INVALID_FILE_TYPE"
	ErrCodeFileTooLarge          = "FILE_TOO_LARGE"
	ErrCodeInvalidSHA256         = "INVALID_SHA256"
	ErrCodeChecksumMismatch      = "CHECKSUM_MISMATCH"
	ErrCodeFileAlreadyExists     = "FILE_ALREADY_EXISTS"
	ErrCodeUploadNotFound        = "UPLOAD_NOT_FOUND"
	ErrCodeSizeMismatch          = "SIZE_MISMATCH"
	ErrCodeUploadFailed          = "UPLOAD_FAILED"
	ErrCodeStorageUnavailable    = "STORAGE_UNAVAILABLE"
)

// UploadStatus values for FileObject.
const (
	UploadStatusPending  = "PENDING"
	UploadStatusComplete = "COMPLETE"
	UploadStatusFailed   = "FAILED"
)

// Error represents a domain error in storage operations mapped to an HTTP status.
type Error = apperr.Error

// AsError extracts a *storage.Error from err if present.
func AsError(err error) (*Error, bool) {
	return apperr.As(err)
}

func newError(status int, code, message string) *Error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
	}
}

func badRequestError(code, message string) *Error {
	return newError(http.StatusBadRequest, code, message)
}

func forbiddenError(code, message string) *Error {
	return newError(http.StatusForbidden, code, message)
}

func notFoundError(message string) *Error {
	return newError(http.StatusNotFound, ErrCodeNotFound, message)
}

func conflictError(code, message string) *Error {
	return newError(http.StatusConflict, code, message)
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
