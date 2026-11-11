package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/text/unicode/norm"
)

const sniffHeaderBytes = 4096

var sha256HexRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

var prohibitedArchiveExtensions = []string{
	".zip",
	".tar",
	".gz",
	".tgz",
	".bz2",
	".xz",
	".7z",
	".rar",
}

var prohibitedArchiveMIMEs = map[string]bool{
	"application/zip":              true,
	"application/x-zip-compressed": true,
	"application/x-tar":            true,
	"application/gzip":             true,
	"application/x-gzip":           true,
	"application/x-7z-compressed":  true,
	"application/vnd.rar":          true,
	"application/x-rar-compressed": true,
	"application/x-bzip2":          true,
	"application/x-xz":             true,
	"application/x-archive":        true,
	"application/x-cpio":           true,
	"application/zstd":             true,
	"application/x-lzip":           true,
	"application/x-lzma":           true,
}

// Service manages portable S3 object storage via minio-go/v7 and file_objects metadata in PostgreSQL.
type Service struct {
	pool        *pgxpool.Pool
	queries     *db.Queries
	minioClient *minio.Client
	bucket      string
}

// NewService constructs a concrete storage Service over PostgreSQL and minio-go/v7.
func NewService(pool *pgxpool.Pool, minioClient *minio.Client, bucket string) *Service {
	return &Service{
		pool:        pool,
		queries:     db.New(pool),
		minioClient: minioClient,
		bucket:      strings.TrimSpace(bucket),
	}
}

// NewMinIOClient constructs a portable S3-compatible minio.Client strictly from Config.
func NewMinIOClient(cfg config.Config) (*minio.Client, error) {
	endpoint, useSSL, err := ParseS3Endpoint(cfg.S3Endpoint, cfg.S3UseSSL)
	if err != nil {
		return nil, err
	}
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
		Secure: useSSL,
		Region: cfg.S3Region,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}
	return client, nil
}

// ParseS3Endpoint normalizes an S3 endpoint (stripping any http/https scheme) for minio-go/v7
// and derives the effective TLS setting.
func ParseS3Endpoint(rawEndpoint string, defaultUseSSL bool) (string, bool, error) {
	trimmed := strings.TrimSpace(rawEndpoint)
	if trimmed == "" {
		return "", false, errors.New("S3_ENDPOINT is required")
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" {
			return "", false, fmt.Errorf("invalid S3_ENDPOINT %q", rawEndpoint)
		}
		useSSL := defaultUseSSL || strings.EqualFold(u.Scheme, "https")
		return u.Host, useSSL, nil
	}
	return strings.TrimSuffix(trimmed, "/"), defaultUseSSL, nil
}

// BuildS3Origin returns the scheme://host[:port] origin for CSP connect-src headers.
func BuildS3Origin(rawEndpoint string, useSSL bool) string {
	host, effectiveSSL, err := ParseS3Endpoint(rawEndpoint, useSSL)
	if err != nil || host == "" {
		return ""
	}
	scheme := "http"
	if effectiveSSL {
		scheme = "https"
	}
	return scheme + "://" + host
}

// NormalizeMaterialName applies Unicode NFC normalization, rejects slashes and control characters,
// trims surrounding whitespace, and collapses internal whitespace into underscores.
func NormalizeMaterialName(raw string) (string, error) {
	nfc := norm.NFC.String(raw)
	if strings.ContainsAny(nfc, `/\`) {
		return "", badRequestError(ErrCodeBadRequest, "Material and file names must not contain slashes")
	}
	for _, r := range nfc {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return "", badRequestError(ErrCodeBadRequest, "Material and file names must not contain control characters")
		}
	}
	fields := strings.Fields(nfc)
	if len(fields) == 0 {
		return "", badRequestError(ErrCodeBadRequest, "Name cannot be empty")
	}
	normalized := strings.Join(fields, "_")
	if normalized == "." || normalized == ".." {
		return "", badRequestError(ErrCodeBadRequest, "Invalid file or section name")
	}
	return normalized, nil
}

// IsProhibitedArchiveFilename reports whether filename carries a prohibited archive extension.
func IsProhibitedArchiveFilename(filename string) bool {
	lower := strings.ToLower(strings.TrimSpace(filename))
	for _, ext := range prohibitedArchiveExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// IsProhibitedArchiveMIME reports whether a detected MIME type is a prohibited compressed archive.
func IsProhibitedArchiveMIME(mimeType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	return prohibitedArchiveMIMEs[base]
}

// EnsureBucket verifies the configured S3 bucket exists and creates it when absent.
func (s *Service) EnsureBucket(ctx context.Context) error {
	if s.minioClient == nil {
		return newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured", nil)
	}
	exists, err := s.minioClient.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("check bucket %q: %w", s.bucket, err)
	}
	if !exists {
		if err := s.minioClient.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{}); err != nil {
			return fmt.Errorf("create bucket %q: %w", s.bucket, err)
		}
	}
	return nil
}

// PresignUpload validates preflight constraints, creates a PENDING file_objects row,
// and returns a vanilla PresignedPutObject URL (without x-amz-checksum-sha256).
func (s *Service) PresignUpload(ctx context.Context, actor auth.SessionPrincipal, input PresignUploadInput) (PresignUploadResult, error) {
	if s.minioClient == nil {
		return PresignUploadResult{}, newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured", nil)
	}

	filename, err := NormalizeMaterialName(input.Filename)
	if err != nil {
		return PresignUploadResult{}, err
	}
	if IsProhibitedArchiveFilename(filename) {
		return PresignUploadResult{}, badRequestError(ErrCodeArchivesProhibited, "Compressed archive files are prohibited")
	}
	if input.SizeBytes <= 0 {
		return PresignUploadResult{}, badRequestError(ErrCodeBadRequest, "File size must be positive")
	}
	if input.SizeBytes > MaxFileSizeBytes {
		return PresignUploadResult{}, badRequestError(ErrCodeFileTooLarge, "File exceeds the 200 MB size limit")
	}
	shaHex := strings.ToLower(strings.TrimSpace(input.SHA256Hex))
	if !sha256HexRe.MatchString(shaHex) {
		return PresignUploadResult{}, badRequestError(ErrCodeInvalidSHA256, "sha256_hex must be a 64-character hex digest")
	}
	contentType := strings.TrimSpace(input.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	var sectionNameNormalized *string
	if input.SectionName != nil {
		normSection, secErr := NormalizeMaterialName(*input.SectionName)
		if secErr != nil {
			return PresignUploadResult{}, secErr
		}
		sectionNameNormalized = &normSection
	}
	if input.MaterialSectionID == nil && sectionNameNormalized == nil {
		return PresignUploadResult{}, badRequestError(ErrCodeBadRequest, "Either material_section_id or section_name is required")
	}

	fileID := uuid.New()
	objectKey := fmt.Sprintf("sessions/%s/%s/%s", input.SessionID, fileID, path.Base(filename))
	var resolvedSectionID uuid.UUID

	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		sess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, pgUUID(input.SessionID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Teaching session not found")
			}
			return fmt.Errorf("lock teaching session: %w", err)
		}
		if err := EnsureSessionWriteAccess(ctx, qtx, db.GetSessionAuthAndLockStateRow(sess), actor); err != nil {
			return err
		}
		if sess.LifecycleState == "LOCKED" {
			return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
		}

		var sec db.MaterialSection
		if input.MaterialSectionID != nil {
			sec, err = qtx.GetMaterialSectionByIDAndSessionForUpdate(ctx, db.GetMaterialSectionByIDAndSessionForUpdateParams{
				ID:        pgUUID(*input.MaterialSectionID),
				SessionID: pgUUID(input.SessionID),
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return notFoundError("Material section not found")
				}
				return fmt.Errorf("load material section: %w", err)
			}
		} else {
			sec, err = qtx.GetMaterialSectionBySessionAndNameLowerForUpdate(ctx, db.GetMaterialSectionBySessionAndNameLowerForUpdateParams{
				SessionID: pgUUID(input.SessionID),
				Lower:     *sectionNameNormalized,
			})
			if err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("find material section by name: %w", err)
				}
				sec, err = qtx.InsertMaterialSection(ctx, db.InsertMaterialSectionParams{
					SessionID: pgUUID(input.SessionID),
					Name:      *sectionNameNormalized,
				})
				if err != nil {
					return fmt.Errorf("create material section: %w", err)
				}
			}
		}

		resolvedSectionID, err = uuidFromPG(sec.ID)
		if err != nil {
			return fmt.Errorf("decode material section id: %w", err)
		}

		var replacePG pgtype.UUID
		if input.ReplaceFileID != nil {
			target, fErr := qtx.GetFileObjectByIDForUpdate(ctx, pgUUID(*input.ReplaceFileID))
			if fErr != nil {
				if errors.Is(fErr, pgx.ErrNoRows) {
					return notFoundError("File to replace not found")
				}
				return fmt.Errorf("load file to replace: %w", fErr)
			}
			targetSessID, sErr := uuidFromPG(target.SessionID)
			if sErr != nil {
				return fmt.Errorf("decode target session id: %w", sErr)
			}
			targetSecID, secErr := uuidFromPG(target.MaterialSectionID)
			if secErr != nil {
				return fmt.Errorf("decode target section id: %w", secErr)
			}
			if targetSessID != input.SessionID || targetSecID != resolvedSectionID || target.UploadStatus != UploadStatusComplete {
				return notFoundError("Completed file to replace not found in target section")
			}
			replacePG = pgUUID(*input.ReplaceFileID)
		}

		collides, err := qtx.CheckFileCollisionInSection(ctx, db.CheckFileCollisionInSectionParams{
			MaterialSectionID: sec.ID,
			Lower:             filename,
			ExcludeFileID:     replacePG,
		})
		if err != nil {
			return fmt.Errorf("check file collision: %w", err)
		}
		if collides {
			return conflictError(ErrCodeFileAlreadyExists, fmt.Sprintf("File %q already exists in this material section", filename))
		}

		if _, err := qtx.CreatePendingFileObject(ctx, db.CreatePendingFileObjectParams{
			ID:                pgUUID(fileID),
			MaterialSectionID: sec.ID,
			SessionID:         pgUUID(input.SessionID),
			Filename:          filename,
			ObjectKey:         objectKey,
			ContentType:       contentType,
			SizeBytes:         input.SizeBytes,
			Sha256Hex:         shaHex,
			UploadedBy:        pgUUID(actor.PersonID),
			ReplaceFileID:     replacePG,
		}); err != nil {
			if isUniqueViolation(err, "uq_file_objects_section_filename_lower") {
				return conflictError(ErrCodeFileAlreadyExists, fmt.Sprintf("File %q already exists in this material section", filename))
			}
			return fmt.Errorf("create pending file object: %w", err)
		}
		return nil
	})
	if err != nil {
		return PresignUploadResult{}, err
	}

	presignedURL, err := s.minioClient.PresignedPutObject(ctx, s.bucket, objectKey, PresignTTL)
	if err != nil {
		if markErr := s.queries.MarkFileObjectFailed(ctx, pgUUID(fileID)); markErr != nil {
			return PresignUploadResult{}, errors.Join(fmt.Errorf("presign put object: %w", err), fmt.Errorf("mark pending file failed: %w", markErr))
		}
		return PresignUploadResult{}, fmt.Errorf("presign put object: %w", err)
	}

	return PresignUploadResult{
		FileID:            fileID,
		MaterialSectionID: resolvedSectionID,
		ObjectKey:         objectKey,
		UploadURL:         presignedURL.String(),
		Method:            http.MethodPut,
		ExpiresAt:         time.Now().UTC().Add(PresignTTL),
	}, nil
}

// CompleteUpload verifies the uploaded object exists in S3 with the expected byte size,
// inspects magic bytes with gabriel-vasile/mimetype to reject disguised archives, and
// atomically transitions the file_objects row to COMPLETE (superseding replace_file_id if set).
func (s *Service) CompleteUpload(ctx context.Context, actor auth.SessionPrincipal, fileID uuid.UUID) (FileObject, error) {
	if s.minioClient == nil {
		return FileObject{}, newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured", nil)
	}

	row, err := s.queries.GetFileObjectByID(ctx, pgUUID(fileID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return FileObject{}, notFoundError("File object not found")
		}
		return FileObject{}, fmt.Errorf("load file object: %w", err)
	}

	sess, err := s.queries.GetSessionAuthAndLockState(ctx, row.SessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return FileObject{}, notFoundError("Teaching session not found")
		}
		return FileObject{}, fmt.Errorf("load teaching session: %w", err)
	}
	if err := EnsureSessionWriteAccess(ctx, s.queries, sess, actor); err != nil {
		return FileObject{}, err
	}
	if sess.LifecycleState == "LOCKED" {
		return FileObject{}, forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}

	switch row.UploadStatus {
	case UploadStatusComplete:
		return ToFileObject(row)
	case UploadStatusFailed:
		return FileObject{}, conflictError(ErrCodeUploadFailed, "File upload has already failed")
	}

	info, err := s.minioClient.StatObject(ctx, s.bucket, row.ObjectKey, minio.StatObjectOptions{})
	if err != nil {
		if isMinioNotFound(err) {
			return FileObject{}, badRequestError(ErrCodeUploadNotFound, "Uploaded object not found in storage")
		}
		return FileObject{}, fmt.Errorf("stat object: %w", err)
	}
	if info.Size != row.SizeBytes {
		if remErr := s.removeSingleObject(ctx, row.ObjectKey); remErr != nil {
			return FileObject{}, errors.Join(badRequestError(ErrCodeSizeMismatch, "Uploaded object size does not match declared size"), remErr)
		}
		if markErr := s.queries.MarkFileObjectFailed(ctx, row.ID); markErr != nil {
			return FileObject{}, fmt.Errorf("mark size mismatch failed: %w", markErr)
		}
		return FileObject{}, badRequestError(ErrCodeSizeMismatch, fmt.Sprintf("Uploaded size %d does not match declared size %d", info.Size, row.SizeBytes))
	}

	headerBytes, err := s.readObjectHeader(ctx, row.ObjectKey, row.SizeBytes)
	if err != nil {
		return FileObject{}, err
	}
	detected := mimetype.Detect(headerBytes)
	if IsProhibitedArchiveMIME(detected.String()) {
		if remErr := s.removeSingleObject(ctx, row.ObjectKey); remErr != nil {
			return FileObject{}, errors.Join(badRequestError(ErrCodeArchivesProhibited, "Compressed archive files are prohibited"), remErr)
		}
		if markErr := s.queries.MarkFileObjectFailed(ctx, row.ID); markErr != nil {
			return FileObject{}, fmt.Errorf("mark prohibited archive failed: %w", markErr)
		}
		return FileObject{}, badRequestError(ErrCodeArchivesProhibited, fmt.Sprintf("Compressed archive MIME type %q is prohibited", detected.String()))
	}

	var completed db.FileObject
	var supersededObjectKey string
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		lockedFile, err := qtx.GetFileObjectByIDForUpdate(ctx, pgUUID(fileID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("File object not found")
			}
			return fmt.Errorf("lock file object: %w", err)
		}
		lockedSess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, lockedFile.SessionID)
		if err != nil {
			return fmt.Errorf("lock session for complete: %w", err)
		}
		if lockedSess.LifecycleState == "LOCKED" {
			return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
		}
		if lockedFile.UploadStatus == UploadStatusComplete {
			completed = lockedFile
			return nil
		}
		if lockedFile.UploadStatus == UploadStatusFailed {
			return conflictError(ErrCodeUploadFailed, "File upload has already failed")
		}

		if lockedFile.ReplaceFileID.Valid {
			oldKey, delErr := qtx.DeleteFileObjectByID(ctx, lockedFile.ReplaceFileID)
			if delErr != nil && !errors.Is(delErr, pgx.ErrNoRows) {
				return fmt.Errorf("delete superseded file row: %w", delErr)
			}
			if delErr == nil {
				supersededObjectKey = oldKey
			}
		}

		completed, err = qtx.CompleteFileObject(ctx, lockedFile.ID)
		if err != nil {
			if isUniqueViolation(err, "uq_file_objects_section_filename_lower") {
				return conflictError(ErrCodeFileAlreadyExists, fmt.Sprintf("File %q already exists in this material section", lockedFile.Filename))
			}
			return fmt.Errorf("complete file object: %w", err)
		}
		return nil
	})
	if err != nil {
		return FileObject{}, err
	}

	if supersededObjectKey != "" {
		if remErr := s.removeSingleObject(ctx, supersededObjectKey); remErr != nil {
			slog.Warn("failed to delete superseded S3 object", "object_key", supersededObjectKey, "error", remErr)
		}
	}

	return ToFileObject(completed)
}

// PresignDownload verifies session read visibility and No Peeping before issuing
// a short-lived PresignedGetObject URL for a COMPLETE FileObject.
func (s *Service) PresignDownload(ctx context.Context, viewer auth.SessionPrincipal, fileID uuid.UUID) (PresignDownloadResult, error) {
	if s.minioClient == nil {
		return PresignDownloadResult{}, newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured", nil)
	}

	row, err := s.queries.GetFileObjectByID(ctx, pgUUID(fileID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PresignDownloadResult{}, notFoundError("File object not found")
		}
		return PresignDownloadResult{}, fmt.Errorf("load file object: %w", err)
	}
	sess, err := s.queries.GetSessionAuthAndLockState(ctx, row.SessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PresignDownloadResult{}, notFoundError("Teaching session not found")
		}
		return PresignDownloadResult{}, fmt.Errorf("load teaching session: %w", err)
	}
	if err := EnsureSessionReadAccess(ctx, s.queries, sess, viewer); err != nil {
		return PresignDownloadResult{}, err
	}
	if row.UploadStatus != UploadStatusComplete {
		return PresignDownloadResult{}, notFoundError("Completed file object not found")
	}

	safeName := strings.ReplaceAll(row.Filename, `"`, `_`)
	reqParams := make(url.Values)
	reqParams.Set("response-content-disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	if row.ContentType != "" {
		reqParams.Set("response-content-type", row.ContentType)
	}

	presignedURL, err := s.minioClient.PresignedGetObject(ctx, s.bucket, row.ObjectKey, PresignTTL, reqParams)
	if err != nil {
		return PresignDownloadResult{}, fmt.Errorf("presign get object: %w", err)
	}

	return PresignDownloadResult{
		FileID:      fileID,
		Filename:    row.Filename,
		ContentType: row.ContentType,
		SizeBytes:   row.SizeBytes,
		DownloadURL: presignedURL.String(),
		ExpiresAt:   time.Now().UTC().Add(PresignTTL),
	}, nil
}

// MoveFile moves a FileObject between MaterialSections of the same non-locked TeachingSession,
// rejecting filename collisions in the target section with 409 FILE_ALREADY_EXISTS.
func (s *Service) MoveFile(ctx context.Context, actor auth.SessionPrincipal, fileID, targetSectionID uuid.UUID) (FileObject, error) {
	var updated db.FileObject
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		fileRow, err := qtx.GetFileObjectByIDForUpdate(ctx, pgUUID(fileID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("File object not found")
			}
			return fmt.Errorf("lock file object: %w", err)
		}
		sess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, fileRow.SessionID)
		if err != nil {
			return fmt.Errorf("lock teaching session: %w", err)
		}
		if err := EnsureSessionWriteAccess(ctx, qtx, db.GetSessionAuthAndLockStateRow(sess), actor); err != nil {
			return err
		}
		if sess.LifecycleState == "LOCKED" {
			return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
		}
		if fileRow.UploadStatus != UploadStatusComplete {
			return notFoundError("Completed file object not found")
		}

		targetSec, err := qtx.GetMaterialSectionByIDAndSessionForUpdate(ctx, db.GetMaterialSectionByIDAndSessionForUpdateParams{
			ID:        pgUUID(targetSectionID),
			SessionID: fileRow.SessionID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Target material section not found in this session")
			}
			return fmt.Errorf("lock target material section: %w", err)
		}

		currentSecID, err := uuidFromPG(fileRow.MaterialSectionID)
		if err != nil {
			return fmt.Errorf("decode current material_section_id: %w", err)
		}
		if currentSecID == targetSectionID {
			updated = fileRow
			return nil
		}

		collides, err := qtx.CheckFileCollisionInSection(ctx, db.CheckFileCollisionInSectionParams{
			MaterialSectionID: targetSec.ID,
			Lower:             fileRow.Filename,
			ExcludeFileID:     pgUUID(fileID),
		})
		if err != nil {
			return fmt.Errorf("check target section collision: %w", err)
		}
		if collides {
			return conflictError(ErrCodeFileAlreadyExists, fmt.Sprintf("File %q already exists in target section", fileRow.Filename))
		}

		updated, err = qtx.MoveFileObjectSection(ctx, db.MoveFileObjectSectionParams{
			ID:                fileRow.ID,
			MaterialSectionID: targetSec.ID,
		})
		if err != nil {
			if isUniqueViolation(err, "uq_file_objects_section_filename_lower") {
				return conflictError(ErrCodeFileAlreadyExists, fmt.Sprintf("File %q already exists in target section", fileRow.Filename))
			}
			return fmt.Errorf("move file object: %w", err)
		}
		return nil
	})
	if err != nil {
		return FileObject{}, err
	}
	return ToFileObject(updated)
}

// DeleteFile deletes a FileObject from a non-locked TeachingSession and removes its S3 object.
func (s *Service) DeleteFile(ctx context.Context, actor auth.SessionPrincipal, fileID uuid.UUID) error {
	var objectKey string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		fileRow, err := qtx.GetFileObjectByIDForUpdate(ctx, pgUUID(fileID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("File object not found")
			}
			return fmt.Errorf("lock file object: %w", err)
		}
		sess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, fileRow.SessionID)
		if err != nil {
			return fmt.Errorf("lock teaching session: %w", err)
		}
		if err := EnsureSessionWriteAccess(ctx, qtx, db.GetSessionAuthAndLockStateRow(sess), actor); err != nil {
			return err
		}
		if sess.LifecycleState == "LOCKED" {
			return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
		}

		objectKey, err = qtx.DeleteFileObjectByID(ctx, fileRow.ID)
		if err != nil {
			return fmt.Errorf("delete file object: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if objectKey != "" && s.minioClient != nil {
		if remErr := s.removeSingleObject(ctx, objectKey); remErr != nil {
			slog.Warn("failed to remove deleted S3 object", "object_key", objectKey, "error", remErr)
		}
	}
	return nil
}

// RemoveObjects deletes a list of object keys from S3 (best-effort cleanup after DB delete).
func (s *Service) RemoveObjects(ctx context.Context, objectKeys []string) error {
	if s.minioClient == nil || len(objectKeys) == 0 {
		return nil
	}
	var errs []error
	for _, key := range objectKeys {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if err := s.removeSingleObject(ctx, key); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CleanupOrphans sweeps PENDING file_objects older than maxAge, removes any uploaded S3 objects,
// and marks those stale rows as FAILED so their filenames are released.
func (s *Service) CleanupOrphans(ctx context.Context, maxAge time.Duration) (int, error) {
	if maxAge <= 0 {
		return 0, badRequestError(ErrCodeBadRequest, "maxAge must be positive")
	}
	cutoff := time.Now().UTC().Add(-maxAge)
	rows, err := s.queries.ListOrphanPendingFiles(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
	if err != nil {
		return 0, fmt.Errorf("list orphan pending files: %w", err)
	}

	swept := 0
	for _, r := range rows {
		if s.minioClient != nil && r.ObjectKey != "" {
			if remErr := s.removeSingleObject(ctx, r.ObjectKey); remErr != nil {
				return swept, fmt.Errorf("remove orphan object %q: %w", r.ObjectKey, remErr)
			}
		}
		if markErr := s.queries.MarkOrphanPendingFileFailed(ctx, r.ID); markErr != nil {
			return swept, fmt.Errorf("mark orphan file failed: %w", markErr)
		}
		swept++
	}
	return swept, nil
}

// StartOrphanCleanupWorker runs CleanupOrphans periodically until ctx is cancelled.
func (s *Service) StartOrphanCleanupWorker(ctx context.Context, interval, maxAge time.Duration, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	if interval <= 0 {
		interval = time.Hour
	}
	if maxAge <= 0 {
		maxAge = 24 * time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			swept, err := s.CleanupOrphans(ctx, maxAge)
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("orphan upload cleanup failed", "error", err)
				continue
			}
			if swept > 0 {
				logger.Info("swept orphan pending uploads", "count", swept)
			}
		}
	}
}

// EnsureSessionWriteAccess enforces instructor ownership and active allocation checks on session mutations.
func EnsureSessionWriteAccess(ctx context.Context, q *db.Queries, sess db.GetSessionAuthAndLockStateRow, actor auth.SessionPrincipal) error {
	switch actor.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement:
		return nil
	case auth.RoleFaculty:
		instructorID, err := uuidFromPG(sess.InstructorID)
		if err != nil {
			return fmt.Errorf("decode session instructor_id: %w", err)
		}
		if instructorID != actor.PersonID {
			return forbiddenError(ErrCodeForbidden, "Only the conducting instructor or administration may modify this session")
		}
		if sess.GroupType == "SPECIAL" {
			return ensureAllSpecialAllocations(ctx, q, sess.ID, actor.PersonID)
		}
		return nil
	case auth.RoleGuestInstructor:
		instructorID, err := uuidFromPG(sess.InstructorID)
		if err != nil {
			return fmt.Errorf("decode session instructor_id: %w", err)
		}
		if instructorID != actor.PersonID {
			return forbiddenError(ErrCodeForbidden, "Only the conducting instructor or administration may modify this session")
		}
		if sess.GroupType == "ACADEMIC" {
			return ensureAllAcademicAllocations(ctx, q, sess.ID, actor.PersonID)
		}
		return ensureAllSpecialAllocations(ctx, q, sess.ID, actor.PersonID)
	default:
		return forbiddenError(ErrCodeForbidden, "Insufficient permissions")
	}
}

// EnsureSessionReadAccess enforces group visibility, historical student tenure, and No Peeping.
func EnsureSessionReadAccess(ctx context.Context, q *db.Queries, sess db.GetSessionAuthAndLockStateRow, viewer auth.SessionPrincipal) error {
	switch viewer.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement:
		return nil
	case auth.RoleFaculty:
		instructorID, err := uuidFromPG(sess.InstructorID)
		if err != nil {
			return fmt.Errorf("decode session instructor_id: %w", err)
		}
		if sess.GroupType == "SPECIAL" {
			cnt, err := q.CountActiveSpecialAllocationsForSession(ctx, db.CountActiveSpecialAllocationsForSessionParams{
				SessionID:    sess.ID,
				InstructorID: pgUUID(viewer.PersonID),
			})
			if err != nil {
				return fmt.Errorf("check faculty special group allocation: %w", err)
			}
			if cnt == 0 {
				return forbiddenError(ErrCodeForbidden, "Instructor is not allocated to any participating special group")
			}
		}
		if instructorID != viewer.PersonID {
			return forbiddenError(ErrCodeForbidden, "Peer instructors cannot view session contents")
		}
		return nil
	case auth.RoleGuestInstructor:
		instructorID, err := uuidFromPG(sess.InstructorID)
		if err != nil {
			return fmt.Errorf("decode session instructor_id: %w", err)
		}
		var cnt int64
		if sess.GroupType == "ACADEMIC" {
			cnt, err = q.CountActiveAcademicAllocationsForSession(ctx, db.CountActiveAcademicAllocationsForSessionParams{
				SessionID:    sess.ID,
				InstructorID: pgUUID(viewer.PersonID),
			})
		} else {
			cnt, err = q.CountActiveSpecialAllocationsForSession(ctx, db.CountActiveSpecialAllocationsForSessionParams{
				SessionID:    sess.ID,
				InstructorID: pgUUID(viewer.PersonID),
			})
		}
		if err != nil {
			return fmt.Errorf("check guest instructor allocation: %w", err)
		}
		if cnt == 0 {
			return forbiddenError(ErrCodeForbidden, "Guest instructor is not allocated to any participating group")
		}
		if instructorID != viewer.PersonID {
			return forbiddenError(ErrCodeForbidden, "Peer instructors cannot view session contents")
		}
		return nil
	case auth.RoleStudent:
		eligible, err := q.IsStudentEligibleForSession(ctx, db.IsStudentEligibleForSessionParams{
			ID:        sess.ID,
			StudentID: pgUUID(viewer.PersonID),
		})
		if err != nil {
			return fmt.Errorf("check student session eligibility: %w", err)
		}
		if !eligible {
			return forbiddenError(ErrCodeForbidden, "Student does not have access to this teaching session")
		}
		return nil
	default:
		return forbiddenError(ErrCodeForbidden, "Insufficient permissions")
	}
}

func ensureAllAcademicAllocations(ctx context.Context, q *db.Queries, sessionPG pgtype.UUID, instructorID uuid.UUID) error {
	return ensureAllGroupAllocations(ctx, q, sessionPG, instructorID, true)
}

func ensureAllSpecialAllocations(ctx context.Context, q *db.Queries, sessionPG pgtype.UUID, instructorID uuid.UUID) error {
	return ensureAllGroupAllocations(ctx, q, sessionPG, instructorID, false)
}

func ensureAllGroupAllocations(ctx context.Context, q *db.Queries, sessionPG pgtype.UUID, instructorID uuid.UUID, academic bool) error {
	total, err := q.CountSessionGroups(ctx, sessionPG)
	if err != nil {
		return fmt.Errorf("count session groups: %w", err)
	}
	var allocated int64
	if academic {
		allocated, err = q.CountActiveAcademicAllocationsForSession(ctx, db.CountActiveAcademicAllocationsForSessionParams{
			SessionID:    sessionPG,
			InstructorID: pgUUID(instructorID),
		})
	} else {
		allocated, err = q.CountActiveSpecialAllocationsForSession(ctx, db.CountActiveSpecialAllocationsForSessionParams{
			SessionID:    sessionPG,
			InstructorID: pgUUID(instructorID),
		})
	}
	if err != nil {
		return fmt.Errorf("count active instructor allocations: %w", err)
	}
	if total == 0 || allocated < total {
		return forbiddenError(ErrCodeForbidden, "Instructor lacks active allocation for all participating groups")
	}
	return nil
}

func (s *Service) readObjectHeader(ctx context.Context, objectKey string, totalSize int64) ([]byte, error) {
	opts := minio.GetObjectOptions{}
	if totalSize > 0 {
		end := min(totalSize-1, int64(sniffHeaderBytes-1))
		if err := opts.SetRange(0, end); err != nil {
			return nil, fmt.Errorf("set header read range: %w", err)
		}
	}
	obj, err := s.minioClient.GetObject(ctx, s.bucket, objectKey, opts)
	if err != nil {
		return nil, fmt.Errorf("get object header: %w", err)
	}
	defer func() {
		if closeErr := obj.Close(); closeErr != nil {
			slog.Warn("close s3 object reader", "object_key", objectKey, "error", closeErr)
		}
	}()

	buf, err := io.ReadAll(io.LimitReader(obj, sniffHeaderBytes))
	if err != nil {
		return nil, fmt.Errorf("read object header: %w", err)
	}
	return buf, nil
}

func (s *Service) removeSingleObject(ctx context.Context, objectKey string) error {
	err := s.minioClient.RemoveObject(ctx, s.bucket, objectKey, minio.RemoveObjectOptions{})
	if err != nil && !isMinioNotFound(err) {
		return fmt.Errorf("remove object %q: %w", objectKey, err)
	}
	return nil
}

func isMinioNotFound(err error) bool {
	if err == nil {
		return false
	}
	resp := minio.ToErrorResponse(err)
	return resp.Code == "NoSuchKey" || resp.Code == "NotFound" || resp.StatusCode == http.StatusNotFound
}

func isUniqueViolation(err error, constraintName string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return constraintName == "" || pgErr.ConstraintName == constraintName
	}
	return false
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func uuidFromPG(id pgtype.UUID) (uuid.UUID, error) {
	if !id.Valid {
		return uuid.Nil, errors.New("null uuid")
	}
	return uuid.UUID(id.Bytes), nil
}

// ToFileObject converts a sqlc db.FileObject row into a storage.FileObject.
func ToFileObject(r db.FileObject) (FileObject, error) {
	id, err := uuidFromPG(r.ID)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode file id: %w", err)
	}
	secID, err := uuidFromPG(r.MaterialSectionID)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode material_section_id: %w", err)
	}
	sessID, err := uuidFromPG(r.SessionID)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode session_id: %w", err)
	}
	uploadedBy, err := uuidFromPG(r.UploadedBy)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode uploaded_by: %w", err)
	}
	var completedAt *time.Time
	if r.CompletedAt.Valid {
		t := r.CompletedAt.Time.UTC()
		completedAt = &t
	}
	return FileObject{
		ID:                id,
		MaterialSectionID: secID,
		SessionID:         sessID,
		Filename:          r.Filename,
		ObjectKey:         r.ObjectKey,
		ContentType:       r.ContentType,
		SizeBytes:         r.SizeBytes,
		SHA256Hex:         r.Sha256Hex,
		UploadStatus:      r.UploadStatus,
		UploadedBy:        uploadedBy,
		CreatedAt:         r.CreatedAt.Time.UTC(),
		CompletedAt:       completedAt,
	}, nil
}
