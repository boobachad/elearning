package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/web"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	tcminio "github.com/testcontainers/testcontainers-go/modules/minio"
	"google.golang.org/api/idtoken"
)

var (
	apiMinioOnce     sync.Once
	apiMinioEndpoint string
	apiMinioErr      error
)

func getAPITestMinIO(t *testing.T) (string, string) {
	t.Helper()
	apiMinioOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		ctr, err := tcminio.Run(
			ctx,
			"cgr.dev/chainguard/minio:latest",
			tcminio.WithUsername("minioadmin"),
			tcminio.WithPassword("minioadmin_dev_password"),
		)
		if err != nil {
			apiMinioErr = fmt.Errorf("start minio container: %w", err)
			return
		}
		conn, err := ctr.ConnectionString(ctx)
		if err != nil {
			apiMinioErr = fmt.Errorf("minio connection string: %w", err)
			return
		}
		apiMinioEndpoint = conn
	})
	if apiMinioErr != nil {
		t.Fatalf("initialize api test minio: %v", apiMinioErr)
	}
	bucket := "apitest-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	return apiMinioEndpoint, bucket
}

func newSessionStorageTestServer(t *testing.T) (*httptest.Server, *pgxpool.Pool, string) {
	t.Helper()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	s3Endpoint, bucket := getAPITestMinIO(t)

	minioClient, err := storage.NewMinIOClient(config.Config{
		S3Endpoint:  s3Endpoint,
		S3Bucket:    bucket,
		S3AccessKey: "minioadmin",
		S3SecretKey: "minioadmin_dev_password",
		S3Region:    "us-east-1",
		S3UseSSL:    false,
	})
	if err != nil {
		t.Fatalf("NewMinIOClient: %v", err)
	}
	storageSvc := storage.NewService(pool, minioClient, bucket)
	if err := storageSvc.EnsureBucket(ctx); err != nil {
		t.Fatalf("EnsureBucket: %v", err)
	}
	sessionSvc := session.NewService(pool, storageSvc, time.UTC)

	authSvc := auth.NewService(pool, auth.Config{
		GoogleClientID: "test-google-client",
		SessionIdleTTL: 14 * 24 * time.Hour,
		SessionMaxTTL:  30 * 24 * time.Hour,
	})
	authSvc.ValidateIDToken = func(_ context.Context, token, _ string) (*idtoken.Payload, error) {
		emails := map[string]struct{ sub, email string }{
			"admin-tok":   {sub: "sub-admin", email: "admin@example.edu"},
			"faculty-tok": {sub: "sub-faculty", email: "faculty@example.edu"},
			"peer-tok":    {sub: "sub-peer", email: "peer@example.edu"},
			"student-tok": {sub: "sub-student", email: "student@example.edu"},
		}
		if entry, ok := emails[token]; ok {
			return &idtoken.Payload{
				Subject: entry.sub,
				Claims:  map[string]any{"email": entry.email, "email_verified": true},
			}, nil
		}
		return nil, errors.New("bad token")
	}

	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		InstitutionLocation: time.UTC,
		S3Endpoint:          s3Endpoint,
		S3UseSSL:            false,
		AuthService:         authSvc,
		PersonService:       person.NewService(pool, time.UTC),
		AcademicService:     academic.NewService(pool, time.UTC),
		StorageService:      storageSvc,
		SessionService:      sessionSvc,
	})

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, pool, s3Endpoint
}

func apiSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func apiPutPresigned(t *testing.T, rawURL string, data []byte, contentType string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, rawURL, bytes.NewReader(data))
	if err != nil {
		t.Fatalf("new PUT request: %v", err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT presigned url: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close PUT response body: %v", err)
		}
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("presigned PUT status=%d body=%s", resp.StatusCode, string(b))
	}
}

func apiMakeZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("payload.txt")
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := w.Write([]byte("zip payload")); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestSessionAndPortableStorageEndToEndHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, pool, s3Endpoint := newSessionStorageTestServer(t)

	// Verify CSP includes S3Endpoint origin in connect-src while keeping font-src 'self'.
	healthReq, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/health", nil)
	if err != nil {
		t.Fatalf("new GET /health: %v", err)
	}
	healthResp, err := http.DefaultClient.Do(healthReq)
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	if err := healthResp.Body.Close(); err != nil {
		t.Fatalf("close health body: %v", err)
	}
	csp := healthResp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "http://"+s3Endpoint) || !strings.Contains(csp, "font-src 'self'") {
		t.Fatalf("unexpected CSP header: %q", csp)
	}

	// Seed accounts & cohort.
	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
	facEmp := "FAC-API-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty Author", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &facEmp,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	peerEmp := "FAC-API-2"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Peer Faculty", Email: "peer@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &peerEmp,
	}); err != nil {
		t.Fatalf("create peer: %v", err)
	}
	enr := "ENR-API-1"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student Viewer", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr,
	});
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	acSvc := academic.NewService(pool, time.UTC)
	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	college, batch := "SOC", "2026"
	today := time.Now().UTC()
	ag, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": &college, "batch": &batch}, EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	sub, err := acSvc.CreateSubject(ctx, "CS201", "Systems")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, sub.ID, []uuid.UUID{ag.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stu.ID, ag.ID, today.AddDate(0, 0, -3), nil); err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}

	adminC := signInRole(t, srv.URL, "admin-tok")
	facC := signInRole(t, srv.URL, "faculty-tok")
	peerC := signInRole(t, srv.URL, "peer-tok")
	stuC := signInRole(t, srv.URL, "student-tok")

	// Student cannot create session (403).
	res := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title":              "Forbidden Session",
		"group_type":         "ACADEMIC",
		"subject_id":         sub.ID,
		"academic_group_ids": []uuid.UUID{ag.ID},
	}, &stuC)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for student creating session, got %d (%s)", res.status, string(res.body))
	}

	// Faculty starts session via HTTP.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title":              "OS Processes",
		"group_type":         "ACADEMIC",
		"subject_id":         sub.ID,
		"academic_group_ids": []uuid.UUID{ag.ID},
	}, &facC)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201 creating session, got %d (%s)", res.status, string(res.body))
	}
	createdSess := decodeJSON[api.TeachingSessionDetail](t, res.body)

	// Add text blocks & reorder via HTTP.
	b1Res := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+createdSess.Slug+"/blocks", map[string]any{
		"content": "# Agenda",
	}, &facC)
	if b1Res.status != http.StatusCreated {
		t.Fatalf("expected 201 block 1, got %d (%s)", b1Res.status, string(b1Res.body))
	}
	b1 := decodeJSON[api.SessionTextBlock](t, b1Res.body)

	b2Res := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+createdSess.Slug+"/blocks", map[string]any{
		"content": "# Summary",
	}, &facC)
	if b2Res.status != http.StatusCreated {
		t.Fatalf("expected 201 block 2, got %d (%s)", b2Res.status, string(b2Res.body))
	}
	b2 := decodeJSON[api.SessionTextBlock](t, b2Res.body)

	reorderRes := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+createdSess.Slug+"/blocks/reorder", map[string]any{
		"block_ids": []uuid.UUID{uuid.UUID(b2.Id), uuid.UUID(b1.Id)},
	}, &facC)
	if reorderRes.status != http.StatusOK {
		t.Fatalf("expected 200 reorder, got %d (%s)", reorderRes.status, string(reorderRes.body))
	}

	// Create MaterialSection & presign/PUT/complete valid PDF.
	secRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+createdSess.Slug+"/sections", map[string]any{
		"name": "Lecture Notes",
	}, &facC)
	if secRes.status != http.StatusCreated {
		t.Fatalf("expected 201 create section, got %d (%s)", secRes.status, string(secRes.body))
	}
	sec := decodeJSON[api.MaterialSection](t, secRes.body)

	pdfBytes := []byte("%PDF-1.4\n%OS Lecture Slides\n")
	preRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/files/presign", map[string]any{
		"session_id":          createdSess.Id,
		"material_section_id": sec.Id,
		"filename":            "os slides.pdf",
		"content_type":        "application/pdf",
		"size_bytes":          len(pdfBytes),
		"sha256_hex":          apiSHA256Hex(pdfBytes),
	}, &facC)
	if preRes.status != http.StatusOK {
		t.Fatalf("expected 200 presign, got %d (%s)", preRes.status, string(preRes.body))
	}
	presigned := decodeJSON[api.PresignUploadResponse](t, preRes.body)
	apiPutPresigned(t, presigned.UploadUrl, pdfBytes, "application/pdf")

	compRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/files/complete", map[string]any{
		"file_id": presigned.FileId,
	}, &facC)
	if compRes.status != http.StatusOK {
		t.Fatalf("expected 200 complete, got %d (%s)", compRes.status, string(compRes.body))
	}
	compFile := decodeJSON[api.FileObject](t, compRes.body)

	// Spoofed ZIP renamed to .pdf rejected with 400 ARCHIVES_PROHIBITED on complete!
	zipBytes := apiMakeZip(t)
	spoofPre := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/files/presign", map[string]any{
		"session_id":          createdSess.Id,
		"material_section_id": sec.Id,
		"filename":            "fake.pdf",
		"content_type":        "application/pdf",
		"size_bytes":          len(zipBytes),
		"sha256_hex":          apiSHA256Hex(zipBytes),
	}, &facC)
	if spoofPre.status != http.StatusOK {
		t.Fatalf("expected 200 presign spoof, got %d (%s)", spoofPre.status, string(spoofPre.body))
	}
	spoofPreObj := decodeJSON[api.PresignUploadResponse](t, spoofPre.body)
	apiPutPresigned(t, spoofPreObj.UploadUrl, zipBytes, "application/pdf")

	spoofComp := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/files/complete", map[string]any{
		"file_id": spoofPreObj.FileId,
	}, &facC)
	if spoofComp.status != http.StatusBadRequest {
		t.Fatalf("expected 400 ARCHIVES_PROHIBITED, got %d (%s)", spoofComp.status, string(spoofComp.body))
	}
	spoofErr := decodeJSON[api.ErrorResponse](t, spoofComp.body)
	if spoofErr.Code != storage.ErrCodeArchivesProhibited {
		t.Fatalf("expected ARCHIVES_PROHIBITED, got %q", spoofErr.Code)
	}

	// No Peeping via HTTP: peer faculty gets metadata in list, 403 on detail & 403 on file download!
	listPeer := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions", nil, &peerC)
	if listPeer.status != http.StatusOK {
		t.Fatalf("expected 200 peer list, got %d", listPeer.status)
	}
	peerDetail := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+createdSess.Slug, nil, &peerC)
	if peerDetail.status != http.StatusForbidden {
		t.Fatalf("expected 403 No Peeping detail, got %d (%s)", peerDetail.status, string(peerDetail.body))
	}
	peerDL := doJSONRequest(t, http.MethodGet, fmt.Sprintf("%s/api/v1/files/%s/download", srv.URL, compFile.Id), nil, &peerC)
	if peerDL.status != http.StatusForbidden {
		t.Fatalf("expected 403 No Peeping download, got %d (%s)", peerDL.status, string(peerDL.body))
	}

	// Student can read detail and download file via presigned URL!
	stuDetail := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+createdSess.Slug, nil, &stuC)
	if stuDetail.status != http.StatusOK {
		t.Fatalf("expected 200 student detail, got %d (%s)", stuDetail.status, string(stuDetail.body))
	}
	detailObj := decodeJSON[api.TeachingSessionDetail](t, stuDetail.body)
	if len(detailObj.TextBlocks) != 2 || len(detailObj.MaterialSections) != 1 || len(detailObj.MaterialSections[0].Files) != 1 {
		t.Fatalf("unexpected student session detail counts: blocks=%d sections=%d", len(detailObj.TextBlocks), len(detailObj.MaterialSections))
	}
	stuDL := doJSONRequest(t, http.MethodGet, fmt.Sprintf("%s/api/v1/files/%s/download", srv.URL, compFile.Id), nil, &stuC)
	if stuDL.status != http.StatusOK {
		t.Fatalf("expected 200 student download presign, got %d (%s)", stuDL.status, string(stuDL.body))
	}
	dlObj := decodeJSON[api.PresignDownloadResponse](t, stuDL.body)
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlObj.DownloadUrl, nil)
	if err != nil {
		t.Fatalf("new GET presigned download: %v", err)
	}
	getResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("GET presigned download: %v", err)
	}
	dlBody, readErr := io.ReadAll(getResp.Body)
	closeErr := getResp.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read/close presigned download: readErr=%v closeErr=%v", readErr, closeErr)
	}
	if !bytes.Equal(dlBody, pdfBytes) {
		t.Fatalf("downloaded file mismatch")
	}

	// End session, then fast-forward 25h -> ADMIN receives 403 SESSION_LOCKED on mutations!
	endRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+createdSess.Slug+"/end", nil, &facC)
	if endRes.status != http.StatusOK {
		t.Fatalf("expected 200 end session, got %d (%s)", endRes.status, string(endRes.body))
	}
	if _, err := pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = now() - interval '26 hours', ended_at = now() - interval '25 hours' WHERE id = $1`, uuid.UUID(createdSess.Id)); err != nil {
		t.Fatalf("backdate ended_at: %v", err)
	}
	lockRes := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/sessions/"+createdSess.Slug, map[string]any{
		"title": "Locked Edit",
	}, &adminC)
	if lockRes.status != http.StatusForbidden {
		t.Fatalf("expected 403 SESSION_LOCKED for admin, got %d (%s)", lockRes.status, string(lockRes.body))
	}
	lockErr := decodeJSON[api.ErrorResponse](t, lockRes.body)
	if lockErr.Code != session.ErrCodeSessionLocked {
		t.Fatalf("expected SESSION_LOCKED, got %q", lockErr.Code)
	}
}

func TestSessionsPaginationAndCalendarSummaryHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, pool, _ := newSessionStorageTestServer(t)

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
	facEmp := "FAC-CAL-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty Cal", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &facEmp,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	enr := "ENR-CAL-1"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student Cal", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	acSvc := academic.NewService(pool, time.UTC)
	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	college, batch := "SOC", "2026"
	today := time.Now().UTC()
	ag, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": &college, "batch": &batch}, EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	sub, err := acSvc.CreateSubject(ctx, "CS301", "Compilers")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, sub.ID, []uuid.UUID{ag.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stu.ID, ag.ID, today.AddDate(0, -1, 0), nil); err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}

	facC := signInRole(t, srv.URL, "faculty-tok")
	stuC := signInRole(t, srv.URL, "student-tok")

	// Create 3 sessions at distinct timestamps; 1 LIVE at 2026-05-01T20:00:00Z, 2 ENDED on 2026-05-01T10:00:00Z and 2026-04-30T10:00:00Z.
	createAt := func(title string, started time.Time, end bool) api.TeachingSessionDetail {
		res := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
			"title":              title,
			"group_type":         "ACADEMIC",
			"subject_id":         sub.ID,
			"academic_group_ids": []uuid.UUID{ag.ID},
		}, &facC)
		if res.status != http.StatusCreated {
			t.Fatalf("create %s: %d (%s)", title, res.status, string(res.body))
		}
		det := decodeJSON[api.TeachingSessionDetail](t, res.body)
		if end {
			endRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+det.Slug+"/end", nil, &facC)
			if endRes.status != http.StatusOK {
				t.Fatalf("end %s: %d (%s)", title, endRes.status, string(endRes.body))
			}
			if _, err := pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $1, created_at = $1, ended_at = $2 WHERE id = $3`,
				started, started.Add(time.Hour), uuid.UUID(det.Id)); err != nil {
				t.Fatalf("update %s: %v", title, err)
			}
		} else {
			if _, err := pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $1, created_at = $1 WHERE id = $2`,
				started, uuid.UUID(det.Id)); err != nil {
				t.Fatalf("update %s: %v", title, err)
			}
		}
		return det
	}

	createAt("Lexing", time.Date(2026, 4, 30, 10, 0, 0, 0, time.UTC), true)
	createAt("Parsing", time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC), true)
	createAt("Codegen", time.Date(2026, 5, 1, 20, 0, 0, 0, time.UTC), false)

	// Invalid query parameters on /api/v1/sessions -> 400 BAD_REQUEST.
	for _, badURL := range []string{
		"/api/v1/sessions?limit=0",
		"/api/v1/sessions?limit=201",
		"/api/v1/sessions?offset=-1",
		"/api/v1/sessions?from=" + url.QueryEscape("2026-05-02T00:00:00Z") + "&to=" + url.QueryEscape("2026-05-01T00:00:00Z"),
	} {
		badRes := doJSONRequest(t, http.MethodGet, srv.URL+badURL, nil, &facC)
		if badRes.status != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d (%s)", badURL, badRes.status, string(badRes.body))
		}
	}

	// Paginated /api/v1/sessions with total_count.
	p1Res := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions?limit=2&offset=0", nil, &stuC)
	if p1Res.status != http.StatusOK {
		t.Fatalf("expected 200 paginated list, got %d (%s)", p1Res.status, string(p1Res.body))
	}
	p1 := decodeJSON[api.TeachingSessionListResponse](t, p1Res.body)
	if p1.TotalCount != 3 || len(p1.Items) != 2 || p1.Items[0].Title != "Codegen" || p1.Items[1].Title != "Parsing" {
		t.Fatalf("unexpected page 1 response: %+v", p1)
	}

	// Invalid calendar-summary requests -> 400 BAD_REQUEST.
	fromStr := url.QueryEscape("2026-04-30T00:00:00Z")
	toStr := url.QueryEscape("2026-05-05T00:00:00Z")
	over62 := url.QueryEscape("2026-07-05T00:00:00Z")
	for _, badURL := range []string{
		"/api/v1/sessions/calendar-summary",
		"/api/v1/sessions/calendar-summary?from=not-a-date&to=" + toStr,
		"/api/v1/sessions/calendar-summary?from=" + toStr + "&to=" + fromStr,
		"/api/v1/sessions/calendar-summary?from=" + fromStr + "&to=" + over62,
		"/api/v1/sessions/calendar-summary?from=" + fromStr + "&to=" + toStr + "&tz=Local",
		"/api/v1/sessions/calendar-summary?from=" + fromStr + "&to=" + toStr + "&tz=Mars/Olympus",
	} {
		badRes := doJSONRequest(t, http.MethodGet, srv.URL+badURL, nil, &facC)
		if badRes.status != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d (%s)", badURL, badRes.status, string(badRes.body))
		}
	}

	// Valid calendar-summary in Asia/Kolkata groups 2026-05-01T20:00:00Z onto 2026-05-02.
	calRes := doJSONRequest(t, http.MethodGet,
		srv.URL+"/api/v1/sessions/calendar-summary?from="+fromStr+"&to="+toStr+"&tz="+url.QueryEscape("Asia/Kolkata"),
		nil, &stuC,
	)
	if calRes.status != http.StatusOK {
		t.Fatalf("expected 200 calendar-summary, got %d (%s)", calRes.status, string(calRes.body))
	}
	cal := decodeJSON[api.SessionCalendarSummaryResponse](t, calRes.body)
	if len(cal.Days) != 3 ||
		cal.Days[0].Date.Format("2006-01-02") != "2026-04-30" || cal.Days[0].TotalCount != 1 || cal.Days[0].LiveCount != 0 ||
		cal.Days[1].Date.Format("2006-01-02") != "2026-05-01" || cal.Days[1].TotalCount != 1 || cal.Days[1].LiveCount != 0 ||
		cal.Days[2].Date.Format("2006-01-02") != "2026-05-02" || cal.Days[2].TotalCount != 1 || cal.Days[2].LiveCount != 1 {
		t.Fatalf("unexpected calendar-summary response: %+v", cal)
	}
}

func TestSubBatchSessionsParallelLiveLockAndTenureHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, pool, _ := newSessionStorageTestServer(t)

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
	facEmp := "FAC-SB-API"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty SB", Email: "faculty-sb@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &facEmp,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	enr := "ENR-SB-API"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student SB", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	acSvc := academic.NewService(pool, time.UTC)
	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	today := time.Now().UTC()
	colStr, batStr := "SOC", "2026"
	ag, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": &colStr, "batch": &batStr}, EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	sbA1, err := acSvc.CreateSubBatch(ctx, ag.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch A1: %v", err)
	}
	sbA2, err := acSvc.CreateSubBatch(ctx, ag.Slug, "A2")
	if err != nil {
		t.Fatalf("CreateSubBatch A2: %v", err)
	}
	sub, err := acSvc.CreateSubject(ctx, "CS301", "OS Lab")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, sub.ID, []uuid.UUID{ag.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}

	t1 := today.AddDate(0, 0, -10).Truncate(time.Second)
	t2 := today.AddDate(0, 0, -2).Truncate(time.Second)
	if _, err := acSvc.CreateInitialPlacement(ctx, stu.ID, ag.ID, t1, &sbA1.ID); err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}
	if _, err := acSvc.AssignSubBatchMemberships(ctx, ag.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu.ID, SubBatchID: &sbA2.ID},
	}, &t2); err != nil {
		t.Fatalf("AssignSubBatchMemberships: %v", err)
	}

	adminC := signInRole(t, srv.URL, "admin-tok")
	stuC := signInRole(t, srv.URL, "student-tok")
	// Use adminC (ADMIN has CapSessionCreate & CapSessionParticipantsUpdate) to start parallel A1 & A2 sessions.
	resA1 := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title": "A1 Lab", "group_type": "ACADEMIC", "subject_id": sub.ID,
		"academic_group_ids": []uuid.UUID{ag.ID}, "sub_batch_id": sbA1.ID,
	}, &adminC)
	if resA1.status != http.StatusCreated {
		t.Fatalf("expected 201 A1 LIVE session, got %d (%s)", resA1.status, string(resA1.body))
	}
	sessA1 := decodeJSON[api.TeachingSessionDetail](t, resA1.body)
	if sessA1.SubBatch == nil || sessA1.SubBatch.Id != sbA1.ID {
		t.Fatalf("expected SubBatch A1 on response, got %+v", sessA1.SubBatch)
	}

	resA2 := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title": "A2 Lab", "group_type": "ACADEMIC", "subject_id": sub.ID,
		"academic_group_ids": []uuid.UUID{ag.ID}, "sub_batch_id": sbA2.ID,
	}, &adminC)
	if resA2.status != http.StatusCreated {
		t.Fatalf("expected 201 parallel A2 LIVE session, got %d (%s)", resA2.status, string(resA2.body))
	}
	sessA2 := decodeJSON[api.TeachingSessionDetail](t, resA2.body)

	// Whole-group LIVE while A1/A2 are LIVE -> 409 GROUP_ALREADY_LIVE.
	resWhole := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title": "Whole Lecture", "group_type": "ACADEMIC", "subject_id": sub.ID,
		"academic_group_ids": []uuid.UUID{ag.ID},
	}, &adminC)
	if resWhole.status != http.StatusConflict {
		t.Fatalf("expected 409 GROUP_ALREADY_LIVE for whole-group alongside A1/A2, got %d (%s)", resWhole.status, string(resWhole.body))
	}

	// Empty-diff PUT /sessions/{slug}/groups on sub-batch session -> 400 BAD_REQUEST.
	resEdit := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sessA1.Slug+"/groups", map[string]any{
		"academic_group_ids": []uuid.UUID{ag.ID},
	}, &adminC)
	if resEdit.status != http.StatusBadRequest {
		t.Fatalf("expected 400 on PUT /groups for sub-batch session, got %d (%s)", resEdit.status, string(resEdit.body))
	}

	// Backdate sessA1 and sessA2 to T-5d (before stu switched A1 -> A2 at T-2d).
	tMinus5 := today.AddDate(0, 0, -5).Truncate(time.Second)
	if _, err := pool.Exec(ctx,
		`UPDATE teaching_sessions SET started_at = $1, created_at = $1 WHERE id = ANY($2::uuid[])`,
		tMinus5, []uuid.UUID{uuid.UUID(sessA1.Id), uuid.UUID(sessA2.Id)},
	); err != nil {
		t.Fatalf("backdate sessions: %v", err)
	}

	// Student sees sessA1 (200) and gets 403 on pre-switch sessA2.
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+sessA1.Slug, nil, &stuC); r.status != http.StatusOK {
		t.Fatalf("expected 200 for student on A1 session during A1 tenure, got %d (%s)", r.status, string(r.body))
	}
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+sessA2.Slug, nil, &stuC); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 for student on pre-switch A2 session, got %d (%s)", r.status, string(r.body))
	}
	listRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions", nil, &stuC)
	if listRes.status != http.StatusOK {
		t.Fatalf("GET /sessions: %d (%s)", listRes.status, string(listRes.body))
	}
	list := decodeJSON[api.TeachingSessionListResponse](t, listRes.body)
	if list.TotalCount != 1 || len(list.Items) != 1 || list.Items[0].Id != sessA1.Id {
		t.Fatalf("expected student to see only sessA1 in list, got %+v", list)
	}
}
