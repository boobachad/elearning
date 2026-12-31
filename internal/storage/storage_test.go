package storage_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/internal/storage/s3test"
)

func getTestMinIOClient(t *testing.T) (*minio.Client, string) {
	t.Helper()
	endpoint, accessKey, secretKey, bucket := s3test.Endpoint(t, "test")

	client, err := storage.NewMinIOClient(config.Config{
		S3Endpoint:  endpoint,
		S3Bucket:    bucket,
		S3AccessKey: accessKey,
		S3SecretKey: secretKey,
		S3Region:    "us-east-1",
		S3UseSSL:    false,
	})
	if err != nil {
		t.Fatalf("NewMinIOClient: %v", err)
	}
	return client, bucket
}

type storageFixture struct {
	pool            *pgxpool.Pool
	minioClient     *minio.Client
	svc             *storage.Service
	admin           auth.SessionPrincipal
	faculty         auth.SessionPrincipal
	peerFaculty     auth.SessionPrincipal
	guest           auth.SessionPrincipal
	student         auth.SessionPrincipal
	specialStudent  auth.SessionPrincipal
	academicGroupID uuid.UUID
	specialGroupID  uuid.UUID
	subjectID       uuid.UUID
	academicSessID  uuid.UUID
	specialSessID   uuid.UUID
}

func setupStorageFixture(t *testing.T) storageFixture {
	t.Helper()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	minioClient, bucket := getTestMinIOClient(t)
	svc := storage.NewService(pool, minioClient, bucket)
	if err := svc.EnsureBucket(ctx); err != nil {
		t.Fatalf("EnsureBucket: %v", err)
	}

	pSvc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}
	acSvc := academic.NewService(pool, time.UTC)

	adminSum, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Admin", Email: "admin@storage.test", Roles: []auth.Role{auth.RoleAdmin},
	})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	facEmp := "FAC-S1"
	facSum, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty One", Email: "fac1@storage.test", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &facEmp,
	})
	if err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	peerEmp := "FAC-S2"
	peerSum, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty Peer", Email: "fac2@storage.test", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &peerEmp,
	})
	if err != nil {
		t.Fatalf("create peer faculty: %v", err)
	}
	guestEmp := "GST-S1"
	guestSum, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest One", Email: "guest1@storage.test", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &guestEmp,
	})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	stuEnr := "ENR-S1"
	stuSum, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student One", Email: "stu1@storage.test", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &stuEnr,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}
	stu2Enr := "ENR-S2"
	stu2Sum, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student Two", Email: "stu2@storage.test", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &stu2Enr,
	})
	if err != nil {
		t.Fatalf("create student 2: %v", err)
	}

	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	college := "SOE"
	batch := "2026"
	today := time.Now().UTC()
	ag, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &college, "batch": &batch},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	sub, err := acSvc.CreateSubject(ctx, "CS101", "Intro CS")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, sub.ID, []uuid.UUID{ag.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stuSum.ID, ag.ID, today.AddDate(0, 0, -5), nil); err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}

	sg, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Robotics Club",
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu2Sum.ID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupInstructors(ctx, sg.Slug, []uuid.UUID{facSum.ID}); err != nil {
		t.Fatalf("AddSpecialGroupInstructors: %v", err)
	}

	var academicSessID, specialSessID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id)
		VALUES ('sess0001', 'Lecture 1', 'ACADEMIC', $1, $2)
		RETURNING id
	`, sub.ID, facSum.ID).Scan(&academicSessID); err != nil {
		t.Fatalf("insert academic session: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO session_groups (session_id, group_type, academic_group_id)
		VALUES ($1, 'ACADEMIC', $2)
	`, academicSessID, ag.ID); err != nil {
		t.Fatalf("insert academic session group: %v", err)
	}

	if err := pool.QueryRow(ctx, `
		INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id)
		VALUES ('sess0002', 'Club Kickoff', 'SPECIAL', NULL, $1)
		RETURNING id
	`, facSum.ID).Scan(&specialSessID); err != nil {
		t.Fatalf("insert special session: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO session_groups (session_id, group_type, special_group_id)
		VALUES ($1, 'SPECIAL', $2)
	`, specialSessID, sg.ID); err != nil {
		t.Fatalf("insert special session group: %v", err)
	}

	return storageFixture{
		pool:            pool,
		minioClient:     minioClient,
		svc:             svc,
		admin:           auth.SessionPrincipal{PersonID: adminSum.ID, ActiveRole: auth.RoleAdmin},
		faculty:         auth.SessionPrincipal{PersonID: facSum.ID, ActiveRole: auth.RoleFaculty},
		peerFaculty:     auth.SessionPrincipal{PersonID: peerSum.ID, ActiveRole: auth.RoleFaculty},
		guest:           auth.SessionPrincipal{PersonID: guestSum.ID, ActiveRole: auth.RoleGuestInstructor},
		student:         auth.SessionPrincipal{PersonID: stuSum.ID, ActiveRole: auth.RoleStudent},
		specialStudent:  auth.SessionPrincipal{PersonID: stu2Sum.ID, ActiveRole: auth.RoleStudent},
		academicGroupID: ag.ID,
		specialGroupID:  sg.ID,
		subjectID:       sub.ID,
		academicSessID:  academicSessID,
		specialSessID:   specialSessID,
	}
}

func sha256Of(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func httpPutPresigned(t *testing.T, rawURL string, data []byte, contentType string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, rawURL, bytes.NewReader(data))
	if err != nil {
		t.Fatalf("new PUT request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("PUT presigned url: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close PUT response body: %v", err)
		}
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("presigned PUT failed: status=%d body=%s", resp.StatusCode, string(body))
	}
}

func httpGetPresigned(t *testing.T, rawURL string) ([]byte, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("new GET request: %v", err)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET presigned url: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close GET response body: %v", err)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("presigned GET failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read GET body: %v", err)
	}
	return data, resp.Header
}

func makeZipBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("inside.txt")
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := f.Write([]byte("hello zip")); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestNormalizeMaterialName(t *testing.T) {
	t.Parallel()
	// NFD "Cafe\u0301  Notes .pdf" -> NFC + underscores.
	got, err := storage.NormalizeMaterialName("  Cafe\u0301   Lecture  Notes.pdf ")
	if err != nil {
		t.Fatalf("NormalizeMaterialName: %v", err)
	}
	if got != "Caf\u00e9_Lecture_Notes.pdf" {
		t.Fatalf("unexpected normalized name: %q", got)
	}

	for _, bad := range []string{"", "   ", "a/b.pdf", `a\b.pdf`, ".", "..", "bad\x00name.pdf"} {
		if _, err := storage.NormalizeMaterialName(bad); err == nil {
			t.Fatalf("expected error for invalid name %q", bad)
		}
	}
}

func TestPresignCompleteDownloadReplaceMoveDeleteAndNoPeeping(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupStorageFixture(t)

	pdfPayload := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	secName := "Week 1 Slides"
	presignRes, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:   fx.academicSessID,
		SectionName: &secName,
		Filename:    "  Lecture  01.pdf ",
		ContentType: "application/pdf",
		SizeBytes:   int64(len(pdfPayload)),
		SHA256Hex:   sha256Of(pdfPayload),
	})
	if err != nil {
		t.Fatalf("PresignUpload: %v", err)
	}

	// Completing before S3 PUT must fail with UPLOAD_NOT_FOUND and leave row PENDING.
	_, err = fx.svc.CompleteUpload(ctx, fx.faculty, presignRes.FileID)
	if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeUploadNotFound {
		t.Fatalf("expected UPLOAD_NOT_FOUND before PUT, got %v", err)
	}

	// Upload directly to S3 using vanilla presigned PUT.
	httpPutPresigned(t, presignRes.UploadURL, pdfPayload, "application/pdf")

	completed, err := fx.svc.CompleteUpload(ctx, fx.faculty, presignRes.FileID)
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	if completed.UploadStatus != storage.UploadStatusComplete || completed.Filename != "Lecture_01.pdf" {
		t.Fatalf("unexpected completed file: %+v", completed)
	}

	// Duplicate collision (case-insensitive) in same section must return 409 FILE_ALREADY_EXISTS.
	_, err = fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:         fx.academicSessID,
		MaterialSectionID: &presignRes.MaterialSectionID,
		Filename:          "lecture_01.PDF",
		ContentType:       "application/pdf",
		SizeBytes:         int64(len(pdfPayload)),
		SHA256Hex:         sha256Of(pdfPayload),
	})
	if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeFileAlreadyExists || sErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 FILE_ALREADY_EXISTS, got %v", err)
	}

	// Download works for author, admin, and enrolled student; blocked for peer faculty & unallocated guest.
	dlAuthor, err := fx.svc.PresignDownload(ctx, fx.faculty, completed.ID)
	if err != nil {
		t.Fatalf("PresignDownload author: %v", err)
	}
	gotBytes, hdrs := httpGetPresigned(t, dlAuthor.DownloadURL)
	if !bytes.Equal(gotBytes, pdfPayload) {
		t.Fatalf("downloaded bytes mismatch")
	}
	if disp := hdrs.Get("Content-Disposition"); !strings.Contains(disp, "Lecture_01.pdf") {
		t.Fatalf("expected Content-Disposition with filename, got %q", disp)
	}

	if _, err := fx.svc.PresignDownload(ctx, fx.student, completed.ID); err != nil {
		t.Fatalf("PresignDownload enrolled student: %v", err)
	}
	if _, err := fx.svc.PresignDownload(ctx, fx.admin, completed.ID); err != nil {
		t.Fatalf("PresignDownload admin: %v", err)
	}
	if _, err := fx.svc.PresignDownload(ctx, fx.peerFaculty, completed.ID); !isForbidden(err) {
		t.Fatalf("expected 403 No Peeping for peer faculty, got %v", err)
	}
	if _, err := fx.svc.PresignDownload(ctx, fx.guest, completed.ID); !isForbidden(err) {
		t.Fatalf("expected 403 for unallocated guest, got %v", err)
	}
	if _, err := fx.svc.PresignDownload(ctx, fx.specialStudent, completed.ID); !isForbidden(err) {
		t.Fatalf("expected 403 for non-member student, got %v", err)
	}

	// Atomic replacement: replace Lecture_01.pdf with new content & verify old S3 object is gone.
	v2Payload := []byte("%PDF-1.7\n%updated lecture content\n")
	replacePresign, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:         fx.academicSessID,
		MaterialSectionID: &presignRes.MaterialSectionID,
		Filename:          "Lecture 01.pdf",
		ContentType:       "application/pdf",
		SizeBytes:         int64(len(v2Payload)),
		SHA256Hex:         sha256Of(v2Payload),
		ReplaceFileID:     &completed.ID,
	})
	if err != nil {
		t.Fatalf("PresignUpload replacement: %v", err)
	}
	httpPutPresigned(t, replacePresign.UploadURL, v2Payload, "application/pdf")
	replaced, err := fx.svc.CompleteUpload(ctx, fx.faculty, replacePresign.FileID)
	if err != nil {
		t.Fatalf("CompleteUpload replacement: %v", err)
	}

	// Old file row and old S3 object must be removed (zero version history).
	if _, err := fx.svc.PresignDownload(ctx, fx.faculty, completed.ID); !isNotFound(err) {
		t.Fatalf("expected 404 for superseded file ID, got %v", err)
	}
	dlV2, err := fx.svc.PresignDownload(ctx, fx.faculty, replaced.ID)
	if err != nil {
		t.Fatalf("PresignDownload replaced file: %v", err)
	}
	gotV2, _ := httpGetPresigned(t, dlV2.DownloadURL)
	if !bytes.Equal(gotV2, v2Payload) {
		t.Fatalf("replaced file content mismatch")
	}

	// Move file to a second section, verify PENDING files cannot be moved, then delete completed file.
	var sec2ID uuid.UUID
	if err := fx.pool.QueryRow(ctx, `INSERT INTO material_sections (session_id, name) VALUES ($1, 'Archive_Target') RETURNING id`, fx.academicSessID).Scan(&sec2ID); err != nil {
		t.Fatalf("insert second section: %v", err)
	}
	pendingPayload := []byte("pending-not-ready")
	pendingPresign, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:         fx.academicSessID,
		MaterialSectionID: &replaced.MaterialSectionID,
		Filename:          "pending_move.txt",
		ContentType:       "text/plain",
		SizeBytes:         int64(len(pendingPayload)),
		SHA256Hex:         sha256Of(pendingPayload),
	})
	if err != nil {
		t.Fatalf("PresignUpload pending: %v", err)
	}
	if _, err := fx.svc.MoveFile(ctx, fx.faculty, pendingPresign.FileID, sec2ID); !isNotFound(err) {
		t.Fatalf("expected 404 moving PENDING file, got %v", err)
	}
	if err := fx.svc.DeleteFile(ctx, fx.faculty, pendingPresign.FileID); err != nil {
		t.Fatalf("DeleteFile pending: %v", err)
	}
	moved, err := fx.svc.MoveFile(ctx, fx.faculty, replaced.ID, sec2ID)
	if err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	if moved.MaterialSectionID != sec2ID {
		t.Fatalf("expected MaterialSectionID=%s, got %s", sec2ID, moved.MaterialSectionID)
	}

	if err := fx.svc.DeleteFile(ctx, fx.faculty, moved.ID); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	if _, err := fx.svc.PresignDownload(ctx, fx.faculty, moved.ID); !isNotFound(err) {
		t.Fatalf("expected 404 after DeleteFile, got %v", err)
	}
}

func TestArchiveRejectionSizeCapLockGuardAndOrphanSweep(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupStorageFixture(t)

	// Archive extension rejected at presign.
	secName := "Readings"
	_, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:   fx.academicSessID,
		SectionName: &secName,
		Filename:    "bundle.zip",
		ContentType: "application/zip",
		SizeBytes:   100,
		SHA256Hex:   strings.Repeat("a", 64),
	})
	if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeArchivesProhibited {
		t.Fatalf("expected ARCHIVES_PROHIBITED for .zip extension, got %v", err)
	}

	// File > 200 MB rejected at presign.
	_, err = fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:   fx.academicSessID,
		SectionName: &secName,
		Filename:    "huge.pdf",
		ContentType: "application/pdf",
		SizeBytes:   storage.MaxFileSizeBytes + 1,
		SHA256Hex:   strings.Repeat("b", 64),
	})
	if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeFileTooLarge {
		t.Fatalf("expected FILE_TOO_LARGE, got %v", err)
	}

	// Disguised ZIP renamed to .pdf rejected via magic-byte inspection on CompleteUpload.
	zipBytes := makeZipBytes(t)
	spoofPresign, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:   fx.academicSessID,
		SectionName: &secName,
		Filename:    "spoofed.pdf",
		ContentType: "application/pdf",
		SizeBytes:   int64(len(zipBytes)),
		SHA256Hex:   sha256Of(zipBytes),
	})
	if err != nil {
		t.Fatalf("PresignUpload spoofed: %v", err)
	}
	httpPutPresigned(t, spoofPresign.UploadURL, zipBytes, "application/pdf")
	_, err = fx.svc.CompleteUpload(ctx, fx.faculty, spoofPresign.FileID)
	if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeArchivesProhibited {
		t.Fatalf("expected ARCHIVES_PROHIBITED for spoofed zip magic bytes, got %v", err)
	}

	// Orphan cleanup sweeps aged PENDING upload and frees filename.
	orphanPayload := []byte("plain text notes")
	orphanPresign, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:         fx.academicSessID,
		MaterialSectionID: &spoofPresign.MaterialSectionID,
		Filename:          "orphan.txt",
		ContentType:       "text/plain",
		SizeBytes:         int64(len(orphanPayload)),
		SHA256Hex:         sha256Of(orphanPayload),
	})
	if err != nil {
		t.Fatalf("PresignUpload orphan: %v", err)
	}
	httpPutPresigned(t, orphanPresign.UploadURL, orphanPayload, "text/plain")
	if _, err := fx.pool.Exec(ctx, `UPDATE file_objects SET created_at = now() - interval '25 hours' WHERE id = $1`, orphanPresign.FileID); err != nil {
		t.Fatalf("age orphan file_objects row: %v", err)
	}
	swept, err := fx.svc.CleanupOrphans(ctx, 24*time.Hour)
	if err != nil {
		t.Fatalf("CleanupOrphans: %v", err)
	}
	if swept != 1 {
		t.Fatalf("expected 1 swept orphan, got %d", swept)
	}

	// Same filename can now be presigned again cleanly.
	if _, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:         fx.academicSessID,
		MaterialSectionID: &spoofPresign.MaterialSectionID,
		Filename:          "orphan.txt",
		ContentType:       "text/plain",
		SizeBytes:         int64(len(orphanPayload)),
		SHA256Hex:         sha256Of(orphanPayload),
	}); err != nil {
		t.Fatalf("re-presign after orphan sweep failed: %v", err)
	}

	// Locked session (>24h after ended_at) blocks PresignUpload even for ADMIN.
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = now() - interval '26 hours', ended_at = now() - interval '25 hours' WHERE id = $1`, fx.academicSessID); err != nil {
		t.Fatalf("lock session: %v", err)
	}
	_, err = fx.svc.PresignUpload(ctx, fx.admin, storage.PresignUploadInput{
		SessionID:         fx.academicSessID,
		MaterialSectionID: &spoofPresign.MaterialSectionID,
		Filename:          "after_lock.txt",
		ContentType:       "text/plain",
		SizeBytes:         int64(len(orphanPayload)),
		SHA256Hex:         sha256Of(orphanPayload),
	})
	if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeSessionLocked || sErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 SESSION_LOCKED even for ADMIN, got %v", err)
	}
}

func TestSpecialGroupRemovalAndHistoricalTenureDownload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupStorageFixture(t)

	// Upload a file to special session.
	payload := []byte("special group handout")
	secName := "Handouts"
	pre, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID:   fx.specialSessID,
		SectionName: &secName,
		Filename:    "handout.txt",
		ContentType: "text/plain",
		SizeBytes:   int64(len(payload)),
		SHA256Hex:   sha256Of(payload),
	})
	if err != nil {
		t.Fatalf("PresignUpload special: %v", err)
	}
	httpPutPresigned(t, pre.UploadURL, payload, "text/plain")
	comp, err := fx.svc.CompleteUpload(ctx, fx.faculty, pre.FileID)
	if err != nil {
		t.Fatalf("CompleteUpload special: %v", err)
	}

	// Special group member can download initially.
	if _, err := fx.svc.PresignDownload(ctx, fx.specialStudent, comp.ID); err != nil {
		t.Fatalf("special student download before removal: %v", err)
	}

	// Soft-end special group member -> immediate revocation.
	if _, err := fx.pool.Exec(ctx, `UPDATE special_group_memberships SET ended_at = GREATEST(now(), joined_at + interval '1 microsecond') WHERE special_group_id = $1 AND person_id = $2 AND ended_at IS NULL`, fx.specialGroupID, fx.specialStudent.PersonID); err != nil {
		t.Fatalf("remove special group member: %v", err)
	}
	if _, err := fx.svc.PresignDownload(ctx, fx.specialStudent, comp.ID); !isForbidden(err) {
		t.Fatalf("expected 403 after special group removal, got %v", err)
	}
}

func isForbidden(err error) bool {
	sErr, ok := storage.AsError(err)
	return ok && sErr.Status == http.StatusForbidden
}

func isNotFound(err error) bool {
	sErr, ok := storage.AsError(err)
	return ok && sErr.Status == http.StatusNotFound
}

func TestSubBatchSwitchStrictTenureFileDownload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupStorageFixture(t)

	// Create A1 and A2 on ag, switch student from A1 -> A2 at tMinus2, and attach file to A2 session created at tMinus5.
	var agID uuid.UUID
	if err := fx.pool.QueryRow(ctx, `SELECT academic_group_id FROM academic_group_memberships WHERE student_id = $1 AND ended_at IS NULL`, fx.student.PersonID).Scan(&agID); err != nil {
		t.Fatalf("lookup agID: %v", err)
	}
	var parentMemID uuid.UUID
	var memStart time.Time
	if err := fx.pool.QueryRow(ctx, `SELECT id, started_at FROM academic_group_memberships WHERE student_id = $1 AND ended_at IS NULL`, fx.student.PersonID).Scan(&parentMemID, &memStart); err != nil {
		t.Fatalf("lookup parentMemID: %v", err)
	}

	var sbA1, sbA2 uuid.UUID
	if err := fx.pool.QueryRow(ctx, `INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'stora101', 'A1') RETURNING id`, agID).Scan(&sbA1); err != nil {
		t.Fatalf("insert A1: %v", err)
	}
	if err := fx.pool.QueryRow(ctx, `INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'stora202', 'A2') RETURNING id`, agID).Scan(&sbA2); err != nil {
		t.Fatalf("insert A2: %v", err)
	}

	tMinus2 := memStart.Add(48 * time.Hour)
	tMinus3 := memStart.Add(24 * time.Hour)
	if _, err := fx.pool.Exec(ctx,
		`INSERT INTO academic_sub_batch_memberships (academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at)
		 VALUES ($1, $2, $3, $4, $5, $6), ($1, $7, $3, $4, $6, NULL)`,
		agID, sbA1, parentMemID, fx.student.PersonID, memStart, tMinus2, sbA2,
	); err != nil {
		t.Fatalf("insert sub-batch history: %v", err)
	}

	var subID, facID uuid.UUID
	if err := fx.pool.QueryRow(ctx, `SELECT id FROM subjects LIMIT 1`).Scan(&subID); err != nil {
		t.Fatalf("lookup subject: %v", err)
	}
	facID = fx.faculty.PersonID

	var a2EarlySessID uuid.UUID
	if err := fx.pool.QueryRow(ctx, `
		INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id, started_at, created_at)
		VALUES ('sba2sess', 'A2 Early Lab', 'ACADEMIC', $1, $2, $3, $3)
		RETURNING id
	`, subID, facID, tMinus3).Scan(&a2EarlySessID); err != nil {
		t.Fatalf("insert A2 early session: %v", err)
	}
	if _, err := fx.pool.Exec(ctx, `INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id) VALUES ($1, 'ACADEMIC', $2, $3)`, a2EarlySessID, agID, sbA2); err != nil {
		t.Fatalf("insert session_group: %v", err)
	}

	payload := []byte("a2 early lab handout")
	secName := "Lab"
	pre, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID: a2EarlySessID, SectionName: &secName, Filename: "a2.txt",
		ContentType: "text/plain", SizeBytes: int64(len(payload)), SHA256Hex: sha256Of(payload),
	})
	if err != nil {
		t.Fatalf("PresignUpload: %v", err)
	}
	httpPutPresigned(t, pre.UploadURL, payload, "text/plain")
	comp, err := fx.svc.CompleteUpload(ctx, fx.faculty, pre.FileID)
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}

	if _, err := fx.svc.PresignDownload(ctx, fx.student, comp.ID); !isForbidden(err) {
		t.Fatalf("expected 403 for student downloading pre-switch A2 file, got %v", err)
	}
}

func makeZipEntriesBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestCompleteUploadRejectsSHA256MismatchMacroDocsAndMaintenanceGC(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupStorageFixture(t)
	sec := "Security"

	// 1. A1: Streaming SHA-256 verification rejects wrong bytes even when size matches.
	declaredPayload := []byte("expected pdf content payload bytes!!")
	actualPayload := []byte("tampered pdf content payload bytes!!")
	pre, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID: fx.academicSessID, SectionName: &sec, Filename: "verified.txt",
		ContentType: "text/plain", SizeBytes: int64(len(declaredPayload)), SHA256Hex: sha256Of(declaredPayload),
	})
	if err != nil {
		t.Fatalf("PresignUpload: %v", err)
	}
	httpPutPresigned(t, pre.UploadURL, actualPayload, "text/plain")
	if _, err := fx.svc.CompleteUpload(ctx, fx.faculty, pre.FileID); err == nil {
		t.Fatalf("expected CHECKSUM_MISMATCH error")
	} else if sErr, ok := storage.AsError(err); !ok || sErr.Status != http.StatusBadRequest || sErr.Code != storage.ErrCodeChecksumMismatch {
		t.Fatalf("expected 400 CHECKSUM_MISMATCH, got %v", err)
	}
	var uploadStatus string
	if err := fx.pool.QueryRow(ctx, `SELECT upload_status FROM file_objects WHERE id = $1`, pre.FileID).Scan(&uploadStatus); err != nil || uploadStatus != storage.UploadStatusFailed {
		t.Fatalf("expected FAILED upload_status after checksum mismatch, got %q err=%v", uploadStatus, err)
	}

	// 2. A5: Presign rejects .docm/.xlsm/.pptm macro extensions; CompleteUpload rejects disguised ZIP with vbaProject.bin.
	macroData := makeZipEntriesBytes(t, map[string]string{
		"[Content_Types].xml": "<Types></Types>",
		"word/vbaProject.bin": "dummy vba macro",
	})
	for _, badExt := range []string{"sheet.docm", "budget.xlsm", "deck.pptm"} {
		_, mErr := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
			SessionID: fx.academicSessID, SectionName: &sec, Filename: badExt,
			ContentType: "application/octet-stream", SizeBytes: int64(len(macroData)), SHA256Hex: sha256Of(macroData),
		})
		if sErr, ok := storage.AsError(mErr); !ok || sErr.Code != storage.ErrCodeMacroDocumentRejected {
			t.Fatalf("expected MACRO_DOCUMENT_REJECTED for %s, got %v", badExt, mErr)
		}
	}

	preDisguised, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID: fx.academicSessID, SectionName: &sec, Filename: "disguised.docx",
		ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		SizeBytes:   int64(len(macroData)), SHA256Hex: sha256Of(macroData),
	})
	if err != nil {
		t.Fatalf("PresignUpload disguised.docx: %v", err)
	}
	httpPutPresigned(t, preDisguised.UploadURL, macroData, "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	if _, err := fx.svc.CompleteUpload(ctx, fx.faculty, preDisguised.FileID); err == nil {
		t.Fatalf("expected MACRO_DOCUMENT_REJECTED for disguised docx")
	} else if sErr, ok := storage.AsError(err); !ok || sErr.Code != storage.ErrCodeMacroDocumentRejected {
		t.Fatalf("expected 400 MACRO_DOCUMENT_REJECTED, got %v", err)
	}

	// 3. A8: Custom MaxUploadBytes cap enforced in PresignUpload.
	fx.svc.WithMaxUploadBytes(16)
	_, capErr := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
		SessionID: fx.academicSessID, SectionName: &sec, Filename: "toolarge.txt",
		ContentType: "text/plain", SizeBytes: 17, SHA256Hex: sha256Of([]byte(strings.Repeat("x", 17))),
	})
	if sErr, ok := storage.AsError(capErr); !ok || sErr.Code != storage.ErrCodeFileTooLarge {
		t.Fatalf("expected FILE_TOO_LARGE above custom limit, got %v", capErr)
	}

	// 4. D3: Maintenance pass prunes person_sessions > 90d and FAILED file_objects > 30d under advisory lock.
	if _, err := fx.pool.Exec(ctx, `
		INSERT INTO person_sessions (person_id, token_hash, active_role, created_at, last_seen_at, idle_expires_at, revoked_at)
		VALUES ($1, '\x010203', 'FACULTY', now() - interval '95 days', now() - interval '95 days', now() - interval '91 days', NULL)
	`, fx.faculty.PersonID); err != nil {
		t.Fatalf("insert stale session: %v", err)
	}
	if _, err := fx.pool.Exec(ctx, `
		UPDATE file_objects SET created_at = now() - interval '35 days' WHERE id = $1
	`, pre.FileID); err != nil {
		t.Fatalf("backdate failed file_object: %v", err)
	}
	stats, acquired, err := fx.svc.RunMaintenancePass(ctx, time.Hour, true)
	if err != nil || !acquired || stats.SessionsPruned < 1 || stats.FailedFilesPruned < 1 {
		t.Fatalf("unexpected RunMaintenancePass result: stats=%+v acquired=%v err=%v", stats, acquired, err)
	}
}

func TestStorageABBALockOrderingNoDeadlocks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupStorageFixture(t)

	// Upload two files into the same academic session, then concurrently complete a third upload
	// while deleting one file across workers to verify session-first lock ordering prevents 40P01 deadlocks.
	sec := "Notes"
	fileIDs := make([]uuid.UUID, 0, 6)
	for i := range 6 {
		payload := []byte(fmt.Sprintf("concurrent-file-%d", i))
		pre, err := fx.svc.PresignUpload(ctx, fx.faculty, storage.PresignUploadInput{
			SessionID:   fx.academicSessID,
			SectionName: &sec,
			Filename:    fmt.Sprintf("f%d.txt", i),
			ContentType: "text/plain",
			SizeBytes:   int64(len(payload)),
			SHA256Hex:   sha256Of(payload),
		})
		if err != nil {
			t.Fatalf("PresignUpload %d: %v", i, err)
		}
		httpPutPresigned(t, pre.UploadURL, payload, "text/plain")
		fileIDs = append(fileIDs, pre.FileID)
	}

	var mu sync.Mutex
	var deadlocks []error
	var wg sync.WaitGroup
	for i := range 3 {
		completeID := fileIDs[i]
		deleteID := fileIDs[i+3]
		// Pre-complete the delete target so DeleteFile exercises full session+file locking.
		if _, err := fx.svc.CompleteUpload(ctx, fx.faculty, deleteID); err != nil {
			t.Fatalf("pre-complete delete target %d: %v", i, err)
		}
		wg.Go(func() {
			if _, err := fx.svc.CompleteUpload(ctx, fx.faculty, completeID); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == pgutil.ErrCodeDeadlockDetected {
					mu.Lock()
					deadlocks = append(deadlocks, err)
					mu.Unlock()
				}
			}
		})
		wg.Go(func() {
			if err := fx.svc.DeleteFile(ctx, fx.faculty, deleteID); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == pgutil.ErrCodeDeadlockDetected {
					mu.Lock()
					deadlocks = append(deadlocks, err)
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	if len(deadlocks) > 0 {
		t.Fatalf("detected %d storage deadlock(s): %v", len(deadlocks), deadlocks)
	}
}
