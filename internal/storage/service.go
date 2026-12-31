package storage

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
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

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/text/unicode/norm"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/ziputil"
)

const (
	sniffHeaderBytes    = 4096
	maxZipEntries       = 5000
	maxZipManifestBytes = 256 * 1024
)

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

var prohibitedMacroExtensions = []string{
	".docm",
	".xlsm",
	".pptm",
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
const defaultMaxConcurrentVerifications = 4

type Service struct {
	pool           *pgxpool.Pool
	queries        *db.Queries
	minioClient    *minio.Client
	presignClient  *minio.Client
	bucket         string
	maxUploadBytes int64
	verifySem      chan struct{}
}

// NewService constructs a concrete storage Service over PostgreSQL and minio-go/v7.
func NewService(pool *pgxpool.Pool, minioClient *minio.Client, bucket string) *Service {
	return &Service{
		pool:           pool,
		queries:        db.New(pool),
		minioClient:    minioClient,
		presignClient:  minioClient,
		bucket:         strings.TrimSpace(bucket),
		maxUploadBytes: MaxFileSizeBytes,
		verifySem:      make(chan struct{}, defaultMaxConcurrentVerifications),
	}
}

// SetPresignClient configures a separate minio.Client for signing browser-facing presigned URLs
// (for example when the server reaches S3 over container DNS while browsers reach a host-mapped port).
func (s *Service) SetPresignClient(client *minio.Client) {
	if client != nil {
		s.presignClient = client
	}
}

func (s *Service) presigner() *minio.Client {
	if s.presignClient != nil {
		return s.presignClient
	}
	return s.minioClient
}

// WithMaxUploadBytes configures the maximum upload size enforced by PresignUpload.
func (s *Service) WithMaxUploadBytes(limit int64) *Service {
	if limit > 0 {
		s.maxUploadBytes = limit
	}
	return s
}

// MaxUploadBytes returns the configured maximum allowed file size in bytes.
func (s *Service) MaxUploadBytes() int64 {
	if s.maxUploadBytes > 0 {
		return s.maxUploadBytes
	}
	return MaxFileSizeBytes
}

// NewMinIOClient constructs a portable S3-compatible minio.Client strictly from Config.
func NewMinIOClient(cfg config.Config) (*minio.Client, error) {
	return newMinIOClient(cfg.S3Endpoint, cfg.S3UseSSL, cfg)
}

// NewMinIOPresignClient constructs a minio.Client targeting S3PublicEndpoint for browser-facing presigned URLs.
func NewMinIOPresignClient(cfg config.Config) (*minio.Client, error) {
	endpoint := cfg.S3PublicEndpoint
	if strings.TrimSpace(endpoint) == "" {
		endpoint = cfg.S3Endpoint
	}
	return newMinIOClient(endpoint, cfg.S3PublicUseSSL, cfg)
}

func newMinIOClient(rawEndpoint string, defaultUseSSL bool, cfg config.Config) (*minio.Client, error) {
	endpoint, useSSL, err := parseS3Endpoint(rawEndpoint, defaultUseSSL)
	if err != nil {
		return nil, err
	}
	lookup := minio.BucketLookupAuto
	switch strings.ToLower(strings.TrimSpace(cfg.S3BucketLookup)) {
	case config.S3BucketLookupPath:
		lookup = minio.BucketLookupPath
	case config.S3BucketLookupDNS:
		lookup = minio.BucketLookupDNS
	}
	client, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
		Secure:       useSSL,
		Region:       cfg.S3Region,
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}
	return client, nil
}

// parseS3Endpoint normalizes an S3 endpoint (stripping any http/https scheme) for minio-go/v7
// and derives the effective TLS setting.
func parseS3Endpoint(rawEndpoint string, defaultUseSSL bool) (string, bool, error) {
	trimmed := strings.TrimSpace(rawEndpoint)
	if trimmed == "" {
		return "", false, errors.New("S3_ENDPOINT is required")
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" || u.User != nil {
			return "", false, fmt.Errorf("invalid S3_ENDPOINT %q", rawEndpoint)
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return "", false, fmt.Errorf("invalid S3_ENDPOINT scheme %q", u.Scheme)
		}
		return u.Host, scheme == "https", nil
	}
	return strings.TrimSuffix(trimmed, "/"), defaultUseSSL, nil
}

// BuildS3Origin returns the scheme://host[:port] origin for CSP connect-src headers.
func BuildS3Origin(rawEndpoint string, useSSL bool) string {
	host, effectiveSSL, err := parseS3Endpoint(rawEndpoint, useSSL)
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

// isProhibitedArchiveFilename reports whether filename carries a prohibited archive extension.
func isProhibitedArchiveFilename(filename string) bool {
	lower := strings.ToLower(strings.TrimSpace(filename))
	for _, ext := range prohibitedArchiveExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// isProhibitedArchiveMIME reports whether a detected MIME type is a prohibited compressed archive.
func isProhibitedArchiveMIME(mimeType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	return prohibitedArchiveMIMEs[base]
}

// isProhibitedMacroFilename reports whether filename carries a prohibited macro-enabled Office extension.
func isProhibitedMacroFilename(filename string) bool {
	lower := strings.ToLower(strings.TrimSpace(filename))
	for _, ext := range prohibitedMacroExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// isProhibitedMacroMIME reports whether mimeType denotes a macro-enabled Office document.
func isProhibitedMacroMIME(mimeType string) bool {
	lower := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	return strings.Contains(lower, "macroenabled")
}

func formatByteLimit(bytes int64) string {
	const mib = 1024 * 1024
	if bytes%mib == 0 {
		return fmt.Sprintf("%d MB", bytes/mib)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/float64(mib))
}

// EnsureBucket verifies the configured S3 bucket exists and creates it when absent.
func (s *Service) EnsureBucket(ctx context.Context) error {
	if s.minioClient == nil {
		return newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured")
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
		return PresignUploadResult{}, newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured")
	}

	norm, err := validatePresignUploadInput(input, s.MaxUploadBytes())
	if err != nil {
		return PresignUploadResult{}, err
	}
	filename, shaHex, contentType, sectionNameNormalized := norm.filename, norm.shaHex, norm.contentType, norm.sectionName

	fileID := uuid.New()
	objectKey := fmt.Sprintf("sessions/%s/%s/%s", input.SessionID, fileID, path.Base(filename))
	var resolvedSectionID uuid.UUID

	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		sess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, pgutil.UUID(input.SessionID))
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

		sec, err := resolveOrCreateMaterialSectionTx(ctx, qtx, input.SessionID, input.MaterialSectionID, sectionNameNormalized)
		if err != nil {
			return err
		}
		resolvedSectionID, err = pgutil.UUIDFromPG(sec.ID)
		if err != nil {
			return fmt.Errorf("decode material section id: %w", err)
		}

		replacePG, err := validateReplaceFileTx(ctx, qtx, input.SessionID, resolvedSectionID, input.ReplaceFileID)
		if err != nil {
			return err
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
			ID:                pgutil.UUID(fileID),
			MaterialSectionID: sec.ID,
			SessionID:         pgutil.UUID(input.SessionID),
			Filename:          filename,
			ObjectKey:         objectKey,
			ContentType:       contentType,
			SizeBytes:         input.SizeBytes,
			Sha256Hex:         shaHex,
			UploadedBy:        pgutil.UUID(actor.PersonID),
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

	presignedURL, err := s.presigner().PresignedPutObject(ctx, s.bucket, objectKey, PresignTTL)
	if err != nil {
		if markErr := s.queries.MarkFileObjectFailed(ctx, pgutil.UUID(fileID)); markErr != nil {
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
		return FileObject{}, newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured")
	}

	row, err := s.queries.GetFileObjectByID(ctx, pgutil.UUID(fileID))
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

	if err := s.verifyUploadedObject(ctx, row); err != nil {
		return FileObject{}, err
	}

	var completed db.FileObject
	var supersededObjectKey string
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var txErr error
		completed, supersededObjectKey, txErr = finalizeCompletedUploadTx(ctx, s.queries.WithTx(tx), fileID)
		return txErr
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
		return PresignDownloadResult{}, newError(http.StatusServiceUnavailable, ErrCodeStorageUnavailable, "Object storage client is not configured")
	}

	row, err := s.queries.GetFileObjectByID(ctx, pgutil.UUID(fileID))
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

	presignedURL, err := s.presigner().PresignedGetObject(ctx, s.bucket, row.ObjectKey, PresignTTL, reqParams)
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

		fileRow, err := lockWritableCompletedFileTx(ctx, qtx, actor, fileID)
		if err != nil {
			return err
		}

		targetSec, err := qtx.GetMaterialSectionByIDAndSessionForUpdate(ctx, db.GetMaterialSectionByIDAndSessionForUpdateParams{
			ID:        pgutil.UUID(targetSectionID),
			SessionID: fileRow.SessionID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Target material section not found in this session")
			}
			return fmt.Errorf("lock target material section: %w", err)
		}

		currentSecID, err := pgutil.UUIDFromPG(fileRow.MaterialSectionID)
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
			ExcludeFileID:     pgutil.UUID(fileID),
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

		initialFile, err := qtx.GetFileObjectByID(ctx, pgutil.UUID(fileID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("File object not found")
			}
			return fmt.Errorf("load file object: %w", err)
		}
		sess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, initialFile.SessionID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("File object not found")
			}
			return fmt.Errorf("lock teaching session: %w", err)
		}
		fileRow, err := qtx.GetFileObjectByIDForUpdate(ctx, pgutil.UUID(fileID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("File object not found")
			}
			return fmt.Errorf("lock file object: %w", err)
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

	if len(rows) == 0 {
		return 0, nil
	}
	ids := make([]pgtype.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	// Atomically claim PENDING -> FAILED in one batch before touching S3 so a racing CompleteUpload cannot commit a dangling row.
	claimedRows, markErr := s.queries.MarkOrphanPendingFilesFailedBatch(ctx, ids)
	if markErr != nil {
		return 0, fmt.Errorf("mark orphan files failed: %w", markErr)
	}
	var removeErrs []error
	for _, r := range claimedRows {
		if s.minioClient != nil && r.ObjectKey != "" {
			if remErr := s.removeSingleObject(ctx, r.ObjectKey); remErr != nil {
				slog.Warn("remove orphan s3 object failed after marking row FAILED", "object_key", r.ObjectKey, "error", remErr)
				removeErrs = append(removeErrs, fmt.Errorf("remove orphan object %q: %w", r.ObjectKey, remErr))
			}
		}
	}
	return len(claimedRows), errors.Join(removeErrs...)
}

// StartOrphanCleanupWorker runs periodic maintenance (orphan PENDING sweep + daily retention pruning)
// under a PostgreSQL advisory lock until ctx is cancelled.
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

	var lastPruneAt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runDaily := lastPruneAt.IsZero() || time.Since(lastPruneAt) >= 24*time.Hour
			stats, locked, err := s.RunMaintenancePass(ctx, maxAge, runDaily)
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("storage maintenance pass failed", "error", err)
				continue
			}
			if !locked {
				continue
			}
			if runDaily {
				lastPruneAt = time.Now().UTC()
			}
			if stats.OrphansSwept > 0 || stats.SessionsPruned > 0 || stats.FailedFilesPruned > 0 {
				logger.Info("storage maintenance pass complete",
					"orphans_swept", stats.OrphansSwept,
					"sessions_pruned", stats.SessionsPruned,
					"failed_files_pruned", stats.FailedFilesPruned,
				)
			}
		}
	}
}

// MaintenanceStats summarizes records swept or pruned during a background maintenance pass.
type MaintenanceStats struct {
	OrphansSwept      int
	SessionsPruned    int64
	FailedFilesPruned int64
}

// RunMaintenancePass acquires a session-level PostgreSQL advisory lock so only one replica
// sweeps orphan PENDING uploads and prunes expired sessions (>90d) and FAILED file rows (>30d).
func (s *Service) RunMaintenancePass(ctx context.Context, orphanMaxAge time.Duration, pruneRetention bool) (MaintenanceStats, bool, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return MaintenanceStats{}, false, fmt.Errorf("acquire maintenance connection: %w", err)
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('elearn_maintenance_gc'))`).Scan(&locked); err != nil {
		return MaintenanceStats{}, false, fmt.Errorf("try maintenance advisory lock: %w", err)
	}
	if !locked {
		return MaintenanceStats{}, false, nil
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, unlockErr := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtext('elearn_maintenance_gc'))`); unlockErr != nil {
			slog.Warn("release maintenance advisory lock failed", "error", unlockErr)
		}
	}()

	swept, err := s.CleanupOrphans(ctx, orphanMaxAge)
	if err != nil {
		return MaintenanceStats{}, true, err
	}
	stats := MaintenanceStats{OrphansSwept: swept}

	if pruneRetention {
		now := time.Now().UTC()
		sessionsCutoff := pgtype.Timestamptz{Time: now.Add(-90 * 24 * time.Hour), Valid: true}
		prunedSessions, err := s.queries.PruneOldPersonSessions(ctx, sessionsCutoff)
		if err != nil {
			return stats, true, fmt.Errorf("prune old person_sessions: %w", err)
		}
		stats.SessionsPruned = prunedSessions

		filesCutoff := pgtype.Timestamptz{Time: now.Add(-30 * 24 * time.Hour), Valid: true}
		prunedFiles, err := s.queries.PruneOldFailedFileObjects(ctx, filesCutoff)
		if err != nil {
			return stats, true, fmt.Errorf("prune old failed file_objects: %w", err)
		}
		stats.FailedFilesPruned = prunedFiles
	}

	return stats, true, nil
}

// EnsureSessionWriteAccess enforces instructor ownership and active allocation checks on session mutations.
func EnsureSessionWriteAccess(ctx context.Context, q *db.Queries, sess db.GetSessionAuthAndLockStateRow, actor auth.SessionPrincipal) error {
	switch actor.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement:
		return nil
	case auth.RoleFaculty:
		instructorID, err := pgutil.UUIDFromPG(sess.InstructorID)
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
		instructorID, err := pgutil.UUIDFromPG(sess.InstructorID)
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
		instructorID, err := pgutil.UUIDFromPG(sess.InstructorID)
		if err != nil {
			return fmt.Errorf("decode session instructor_id: %w", err)
		}
		if sess.GroupType == "SPECIAL" {
			cnt, err := q.CountActiveSpecialAllocationsForSession(ctx, db.CountActiveSpecialAllocationsForSessionParams{
				SessionID:    sess.ID,
				InstructorID: pgutil.UUID(viewer.PersonID),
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
		instructorID, err := pgutil.UUIDFromPG(sess.InstructorID)
		if err != nil {
			return fmt.Errorf("decode session instructor_id: %w", err)
		}
		var cnt int64
		if sess.GroupType == "ACADEMIC" {
			cnt, err = q.CountActiveAcademicAllocationsForSession(ctx, db.CountActiveAcademicAllocationsForSessionParams{
				SessionID:    sess.ID,
				InstructorID: pgutil.UUID(viewer.PersonID),
			})
		} else {
			cnt, err = q.CountActiveSpecialAllocationsForSession(ctx, db.CountActiveSpecialAllocationsForSessionParams{
				SessionID:    sess.ID,
				InstructorID: pgutil.UUID(viewer.PersonID),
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
			StudentID: pgutil.UUID(viewer.PersonID),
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
			InstructorID: pgutil.UUID(instructorID),
		})
	} else {
		allocated, err = q.CountActiveSpecialAllocationsForSession(ctx, db.CountActiveSpecialAllocationsForSessionParams{
			SessionID:    sessionPG,
			InstructorID: pgutil.UUID(instructorID),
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

func (s *Service) failAndRemoveUpload(ctx context.Context, fileID pgtype.UUID, objectKey string, domainErr *Error) error {
	if markErr := s.queries.MarkFileObjectFailed(ctx, fileID); markErr != nil {
		return fmt.Errorf("mark failed upload %s: %w", domainErr.Code, markErr)
	}
	if remErr := s.removeSingleObject(ctx, objectKey); remErr != nil {
		slog.Warn("remove failed upload object from s3 failed", "object_key", objectKey, "error", remErr)
		return errors.Join(domainErr, remErr)
	}
	return domainErr
}

func (s *Service) streamAndVerifyUploadedObject(ctx context.Context, row db.FileObject) error {
	if s.verifySem != nil {
		select {
		case s.verifySem <- struct{}{}:
			defer func() { <-s.verifySem }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	obj, err := s.minioClient.GetObject(ctx, s.bucket, row.ObjectKey, minio.GetObjectOptions{})
	if err != nil {
		return fmt.Errorf("get uploaded object: %w", err)
	}
	defer func() {
		if closeErr := obj.Close(); closeErr != nil {
			slog.Warn("close s3 object reader", "object_key", row.ObjectKey, "error", closeErr)
		}
	}()

	expectedDigest, decErr := hex.DecodeString(strings.ToLower(strings.TrimSpace(row.Sha256Hex)))
	if decErr != nil || len(expectedDigest) != sha256.Size {
		return badRequestError(ErrCodeInvalidSHA256, "Stored sha256_hex is invalid")
	}

	actualDigest, headerBytes, totalRead, err := readAndHashUploadedStream(obj, row.SizeBytes)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(actualDigest, expectedDigest) != 1 {
		return badRequestError(ErrCodeChecksumMismatch, "Uploaded object SHA-256 digest does not match declared sha256_hex")
	}
	isZipMagic := len(headerBytes) >= 2 && headerBytes[0] == 'P' && headerBytes[1] == 'K'
	detected := mimetype.Detect(headerBytes)
	detectedMIME := detected.String()
	if isProhibitedMacroMIME(detectedMIME) {
		return badRequestError(ErrCodeMacroDocumentRejected, "Macro-enabled Office documents are prohibited")
	}
	if isProhibitedArchiveMIME(detectedMIME) {
		return badRequestError(ErrCodeArchivesProhibited, fmt.Sprintf("Compressed archive MIME type %q is prohibited", detectedMIME))
	}

	if isZipMagic {
		if err := inspectZipDocumentContainer(obj, totalRead); err != nil {
			return err
		}
	}

	return nil
}

func inspectZipDocumentContainer(r io.ReaderAt, size int64) error {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return badRequestError(ErrCodeInvalidFileType, "Malformed ZIP container document")
	}
	if len(zr.File) > maxZipEntries {
		return badRequestError(ErrCodeInvalidFileType, fmt.Sprintf("ZIP container exceeds maximum %d entries", maxZipEntries))
	}

	var hasOOXMLContentTypes, hasOOXMLRoot bool
	var hasODFOrEPUBMarker bool

	for _, entry := range zr.File {
		lowerName := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(entry.Name, "\\", "/")))
		if isProhibitedMacroZipEntry(lowerName) {
			return badRequestError(ErrCodeMacroDocumentRejected, "Macro-enabled Office documents are prohibited")
		}
		ooxmlCT, ooxmlRoot, odfMarker, inspectErr := classifyZipDocumentEntry(entry, lowerName)
		if inspectErr != nil {
			return inspectErr
		}
		hasOOXMLContentTypes = hasOOXMLContentTypes || ooxmlCT
		hasOOXMLRoot = hasOOXMLRoot || ooxmlRoot
		hasODFOrEPUBMarker = hasODFOrEPUBMarker || odfMarker
	}

	if (hasOOXMLContentTypes && hasOOXMLRoot) || hasODFOrEPUBMarker {
		return nil
	}
	return badRequestError(ErrCodeArchivesProhibited, "Compressed archive files are prohibited")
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
	return pgutil.IsUniqueConstraint(err, constraintName)
}

// ToFileObject converts a sqlc db.FileObject row into a storage.FileObject.
func ToFileObject(r db.FileObject) (FileObject, error) {
	id, err := pgutil.UUIDFromPG(r.ID)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode file id: %w", err)
	}
	secID, err := pgutil.UUIDFromPG(r.MaterialSectionID)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode material_section_id: %w", err)
	}
	sessID, err := pgutil.UUIDFromPG(r.SessionID)
	if err != nil {
		return FileObject{}, fmt.Errorf("decode session_id: %w", err)
	}
	uploadedBy, err := pgutil.UUIDFromPG(r.UploadedBy)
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

type normalizedPresignInput struct {
	filename    string
	shaHex      string
	contentType string
	sectionName *string
}

func validatePresignUploadInput(input PresignUploadInput, limitBytes int64) (normalizedPresignInput, error) {
	filename, err := NormalizeMaterialName(input.Filename)
	if err != nil {
		return normalizedPresignInput{}, err
	}
	if isProhibitedArchiveFilename(filename) {
		return normalizedPresignInput{}, badRequestError(ErrCodeArchivesProhibited, "Compressed archive files are prohibited")
	}
	if isProhibitedMacroFilename(filename) {
		return normalizedPresignInput{}, badRequestError(ErrCodeMacroDocumentRejected, "Macro-enabled Office documents are prohibited")
	}
	if input.SizeBytes <= 0 {
		return normalizedPresignInput{}, badRequestError(ErrCodeBadRequest, "File size must be positive")
	}
	if input.SizeBytes > limitBytes {
		return normalizedPresignInput{}, badRequestError(ErrCodeFileTooLarge, fmt.Sprintf("File exceeds the %s size limit", formatByteLimit(limitBytes)))
	}
	shaHex := strings.ToLower(strings.TrimSpace(input.SHA256Hex))
	if !sha256HexRe.MatchString(shaHex) {
		return normalizedPresignInput{}, badRequestError(ErrCodeInvalidSHA256, "sha256_hex must be a 64-character hex digest")
	}
	contentType := strings.TrimSpace(input.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if isProhibitedMacroMIME(contentType) {
		return normalizedPresignInput{}, badRequestError(ErrCodeMacroDocumentRejected, "Macro-enabled Office documents are prohibited")
	}

	var sectionName *string
	if input.SectionName != nil {
		normSection, secErr := NormalizeMaterialName(*input.SectionName)
		if secErr != nil {
			return normalizedPresignInput{}, secErr
		}
		sectionName = &normSection
	}
	if input.MaterialSectionID == nil && sectionName == nil {
		return normalizedPresignInput{}, badRequestError(ErrCodeBadRequest, "Either material_section_id or section_name is required")
	}
	return normalizedPresignInput{
		filename:    filename,
		shaHex:      shaHex,
		contentType: contentType,
		sectionName: sectionName,
	}, nil
}

func resolveOrCreateMaterialSectionTx(
	ctx context.Context,
	qtx *db.Queries,
	sessionID uuid.UUID,
	materialSectionID *uuid.UUID,
	sectionName *string,
) (db.MaterialSection, error) {
	if materialSectionID != nil {
		sec, err := qtx.GetMaterialSectionByIDAndSessionForUpdate(ctx, db.GetMaterialSectionByIDAndSessionForUpdateParams{
			ID:        pgutil.UUID(*materialSectionID),
			SessionID: pgutil.UUID(sessionID),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return db.MaterialSection{}, notFoundError("Material section not found")
			}
			return db.MaterialSection{}, fmt.Errorf("load material section: %w", err)
		}
		return sec, nil
	}

	sec, err := qtx.GetMaterialSectionBySessionAndNameLowerForUpdate(ctx, db.GetMaterialSectionBySessionAndNameLowerForUpdateParams{
		SessionID: pgutil.UUID(sessionID),
		Lower:     *sectionName,
	})
	if err == nil {
		return sec, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.MaterialSection{}, fmt.Errorf("find material section by name: %w", err)
	}
	sec, err = qtx.InsertMaterialSection(ctx, db.InsertMaterialSectionParams{
		SessionID: pgutil.UUID(sessionID),
		Name:      *sectionName,
	})
	if err != nil {
		return db.MaterialSection{}, fmt.Errorf("create material section: %w", err)
	}
	return sec, nil
}

func validateReplaceFileTx(
	ctx context.Context,
	qtx *db.Queries,
	sessionID, resolvedSectionID uuid.UUID,
	replaceFileID *uuid.UUID,
) (pgtype.UUID, error) {
	if replaceFileID == nil {
		return pgtype.UUID{}, nil
	}
	target, fErr := qtx.GetFileObjectByIDForUpdate(ctx, pgutil.UUID(*replaceFileID))
	if fErr != nil {
		if errors.Is(fErr, pgx.ErrNoRows) {
			return pgtype.UUID{}, notFoundError("File to replace not found")
		}
		return pgtype.UUID{}, fmt.Errorf("load file to replace: %w", fErr)
	}
	targetSessID, sErr := pgutil.UUIDFromPG(target.SessionID)
	if sErr != nil {
		return pgtype.UUID{}, fmt.Errorf("decode target session id: %w", sErr)
	}
	targetSecID, secErr := pgutil.UUIDFromPG(target.MaterialSectionID)
	if secErr != nil {
		return pgtype.UUID{}, fmt.Errorf("decode target section id: %w", secErr)
	}
	if targetSessID != sessionID || targetSecID != resolvedSectionID || target.UploadStatus != UploadStatusComplete {
		return pgtype.UUID{}, notFoundError("Completed file to replace not found in target section")
	}
	return pgutil.UUID(*replaceFileID), nil
}

func (s *Service) verifyUploadedObject(ctx context.Context, row db.FileObject) error {
	info, err := s.minioClient.StatObject(ctx, s.bucket, row.ObjectKey, minio.StatObjectOptions{})
	if err != nil {
		if isMinioNotFound(err) {
			return badRequestError(ErrCodeUploadNotFound, "Uploaded object not found in storage")
		}
		return fmt.Errorf("stat object: %w", err)
	}
	if info.Size > s.MaxUploadBytes() {
		return s.failAndRemoveUpload(ctx, row.ID, row.ObjectKey, badRequestError(ErrCodeSizeMismatch, fmt.Sprintf("Uploaded size %d exceeds maximum allowed %d bytes", info.Size, s.MaxUploadBytes())))
	}
	if info.Size != row.SizeBytes {
		return s.failAndRemoveUpload(ctx, row.ID, row.ObjectKey, badRequestError(ErrCodeSizeMismatch, fmt.Sprintf("Uploaded size %d does not match declared size %d", info.Size, row.SizeBytes)))
	}
	if isProhibitedMacroFilename(row.Filename) || isProhibitedMacroMIME(row.ContentType) {
		return s.failAndRemoveUpload(ctx, row.ID, row.ObjectKey, badRequestError(ErrCodeMacroDocumentRejected, "Macro-enabled Office documents are prohibited"))
	}

	if verifyErr := s.streamAndVerifyUploadedObject(ctx, row); verifyErr != nil {
		if sErr, ok := errors.AsType[*Error](verifyErr); ok {
			return s.failAndRemoveUpload(ctx, row.ID, row.ObjectKey, sErr)
		}
		return verifyErr
	}
	return nil
}

func lockWritableCompletedFileTx(ctx context.Context, qtx *db.Queries, actor auth.SessionPrincipal, fileID uuid.UUID) (db.FileObject, error) {
	initialFile, err := qtx.GetFileObjectByID(ctx, pgutil.UUID(fileID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.FileObject{}, notFoundError("File object not found")
		}
		return db.FileObject{}, fmt.Errorf("load file object: %w", err)
	}
	sess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, initialFile.SessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.FileObject{}, notFoundError("File object not found")
		}
		return db.FileObject{}, fmt.Errorf("lock teaching session: %w", err)
	}
	fileRow, err := qtx.GetFileObjectByIDForUpdate(ctx, pgutil.UUID(fileID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.FileObject{}, notFoundError("File object not found")
		}
		return db.FileObject{}, fmt.Errorf("lock file object: %w", err)
	}
	if err := EnsureSessionWriteAccess(ctx, qtx, db.GetSessionAuthAndLockStateRow(sess), actor); err != nil {
		return db.FileObject{}, err
	}
	if sess.LifecycleState == "LOCKED" {
		return db.FileObject{}, forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}
	if fileRow.UploadStatus != UploadStatusComplete {
		return db.FileObject{}, notFoundError("Completed file object not found")
	}
	return fileRow, nil
}

func readAndHashUploadedStream(r io.Reader, declaredSize int64) ([]byte, []byte, int64, error) {
	hasher := sha256.New()
	var headerBuf bytes.Buffer
	headerBuf.Grow(sniffHeaderBytes)

	limited := io.LimitReader(r, declaredSize+1)
	buf := make([]byte, 32*1024)
	var totalRead int64

	for {
		n, readErr := limited.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			totalRead += int64(n)
			if totalRead > declaredSize {
				return nil, nil, 0, badRequestError(ErrCodeSizeMismatch, fmt.Sprintf("Uploaded size exceeds declared size %d", declaredSize))
			}
			if _, wErr := hasher.Write(chunk); wErr != nil {
				return nil, nil, 0, fmt.Errorf("hash uploaded object: %w", wErr)
			}
			if headerBuf.Len() < sniffHeaderBytes {
				need := min(sniffHeaderBytes-headerBuf.Len(), len(chunk))
				headerBuf.Write(chunk[:need])
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, nil, 0, fmt.Errorf("stream uploaded object: %w", readErr)
		}
	}

	if totalRead != declaredSize {
		return nil, nil, 0, badRequestError(ErrCodeSizeMismatch, fmt.Sprintf("Uploaded size %d does not match declared size %d", totalRead, declaredSize))
	}
	return hasher.Sum(nil), headerBuf.Bytes(), totalRead, nil
}

func isProhibitedMacroZipEntry(lowerName string) bool {
	return strings.Contains(lowerName, "vbaproject") ||
		strings.Contains(lowerName, "vbadata") ||
		strings.HasPrefix(lowerName, "xl/macrosheets/") ||
		strings.HasPrefix(lowerName, "xl/intlmacrosheets/") ||
		strings.HasPrefix(lowerName, "xl/dialogsheets/") ||
		strings.Contains(lowerName, "/activex/") ||
		strings.HasPrefix(lowerName, "activex/") ||
		(strings.Contains(lowerName, "/embeddings/") && strings.HasSuffix(lowerName, ".bin")) ||
		strings.HasSuffix(lowerName, ".xlsb")
}

func classifyZipDocumentEntry(entry *zip.File, lowerName string) (ooxmlCT, ooxmlRoot, odfMarker bool, err error) {
	switch {
	case lowerName == "[content_types].xml":
		content, readErr := ziputil.ReadEntryBounded(entry, maxZipManifestBytes)
		if readErr != nil {
			return false, false, false, badRequestError(ErrCodeInvalidFileType, "Invalid OOXML [Content_Types].xml manifest")
		}
		lowerXML := strings.ToLower(string(content))
		if strings.Contains(lowerXML, "macroenabled") || strings.Contains(lowerXML, "vbaproject") {
			return false, false, false, badRequestError(ErrCodeMacroDocumentRejected, "Macro-enabled Office documents are prohibited")
		}
		return true, false, false, nil
	case lowerName == "mimetype":
		content, readErr := ziputil.ReadEntryBounded(entry, maxZipManifestBytes)
		if readErr != nil {
			return false, false, false, badRequestError(ErrCodeInvalidFileType, "Invalid container mimetype entry")
		}
		mt := strings.ToLower(strings.TrimSpace(string(content)))
		return false, false, strings.HasPrefix(mt, "application/vnd.oasis.opendocument.") || mt == "application/epub+zip", nil
	case strings.HasPrefix(lowerName, "word/") || strings.HasPrefix(lowerName, "xl/") || strings.HasPrefix(lowerName, "ppt/"):
		return false, true, false, nil
	case lowerName == "meta-inf/container.xml":
		content, readErr := ziputil.ReadEntryBounded(entry, maxZipManifestBytes)
		if readErr != nil {
			return false, false, false, badRequestError(ErrCodeInvalidFileType, "Invalid container META-INF/container.xml manifest")
		}
		lowerXML := strings.ToLower(string(content))
		return false, false, strings.Contains(lowerXML, "rootfile") || strings.Contains(lowerXML, "urn:oasis:names:tc:opendocument"), nil
	default:
		return false, false, false, nil
	}
}

func finalizeCompletedUploadTx(ctx context.Context, qtx *db.Queries, fileID uuid.UUID) (db.FileObject, string, error) {
	initialFile, err := qtx.GetFileObjectByID(ctx, pgutil.UUID(fileID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.FileObject{}, "", notFoundError("File object not found")
		}
		return db.FileObject{}, "", fmt.Errorf("load file object: %w", err)
	}
	lockedSess, err := qtx.GetSessionAuthAndLockStateForUpdate(ctx, initialFile.SessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.FileObject{}, "", notFoundError("File object not found")
		}
		return db.FileObject{}, "", fmt.Errorf("lock session for complete: %w", err)
	}
	lockedFile, err := qtx.GetFileObjectByIDForUpdate(ctx, pgutil.UUID(fileID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.FileObject{}, "", notFoundError("File object not found")
		}
		return db.FileObject{}, "", fmt.Errorf("lock file object: %w", err)
	}
	if lockedSess.LifecycleState == "LOCKED" {
		return db.FileObject{}, "", forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}
	if lockedFile.UploadStatus == UploadStatusComplete {
		return lockedFile, "", nil
	}
	if lockedFile.UploadStatus == UploadStatusFailed {
		return db.FileObject{}, "", conflictError(ErrCodeUploadFailed, "File upload has already failed")
	}

	var supersededObjectKey string
	if lockedFile.ReplaceFileID.Valid {
		oldKey, delErr := qtx.DeleteFileObjectByID(ctx, lockedFile.ReplaceFileID)
		if delErr != nil && !errors.Is(delErr, pgx.ErrNoRows) {
			return db.FileObject{}, "", fmt.Errorf("delete superseded file row: %w", delErr)
		}
		if delErr == nil {
			supersededObjectKey = oldKey
		}
	}

	completed, err := qtx.CompleteFileObject(ctx, lockedFile.ID)
	if err != nil {
		if isUniqueViolation(err, "uq_file_objects_section_filename_lower") {
			return db.FileObject{}, "", conflictError(ErrCodeFileAlreadyExists, fmt.Sprintf("File %q already exists in this material section", lockedFile.Filename))
		}
		return db.FileObject{}, "", fmt.Errorf("complete file object: %w", err)
	}
	return completed, supersededObjectKey, nil
}
