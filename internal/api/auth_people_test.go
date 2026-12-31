package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
)

type authCookies struct {
	session string
	csrf    string
}

type httpResult struct {
	status  int
	cookies []*http.Cookie
	body    []byte
}

func doJSONRequest(t *testing.T, method, url string, body any, cookies *authCookies, extraCookies ...*http.Cookie) httpResult {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookies != nil {
		if cookies.session != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: cookies.session})
		}
		if cookies.csrf != "" {
			req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: cookies.csrf})
			req.Header.Set(auth.CSRFHeaderName, cookies.csrf)
		}
	}
	for _, c := range extraCookies {
		req.AddCookie(c)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s: %v", method, url, err)
	}
	respBytes, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if readErr != nil {
		t.Fatalf("read response: %v", readErr)
	}
	if closeErr != nil {
		t.Fatalf("close response body: %v", closeErr)
	}
	return httpResult{
		status:  resp.StatusCode,
		cookies: resp.Cookies(),
		body:    respBytes,
	}
}

func extractAuthCookies(t *testing.T, cookies []*http.Cookie) authCookies {
	t.Helper()
	var out authCookies
	for _, c := range cookies {
		switch c.Name {
		case auth.SessionCookieName:
			out.session = c.Value
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("session cookie must be HttpOnly; SameSite=Lax, got HttpOnly=%v SameSite=%v", c.HttpOnly, c.SameSite)
			}
		case auth.CSRFCookieName:
			out.csrf = c.Value
			if c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("csrf cookie must be SameSite=Lax, got %v", c.SameSite)
			}
		}
	}
	if out.session == "" || out.csrf == "" {
		t.Fatalf("expected both session and csrf cookies, got %+v", out)
	}
	return out
}

func googleSignIn(t *testing.T, baseURL, token string, force bool) httpResult {
	t.Helper()
	return doJSONRequest(
		t,
		http.MethodPost,
		baseURL+"/api/v1/auth/google",
		map[string]any{
			"credential":   token,
			"g_csrf_token": "gcsrf-123",
			"force":        force,
		},
		nil,
		&http.Cookie{Name: auth.GoogleCSRFCookieName, Value: "gcsrf-123"},
	)
}

func TestFullAuthAndSessionTakeoverHTTPFlow(t *testing.T) {
	t.Parallel()
	srv, pool := newAuthTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}

	// Public /api/v1/auth/config exposes runtime google_client_id and sets g_csrf_token cookie.
	cfgRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/auth/config", nil, nil)
	if cfgRes.status != http.StatusOK {
		t.Fatalf("expected 200 for /api/v1/auth/config, got %d (%s)", cfgRes.status, cfgRes.body)
	}
	var authCfg api.AuthConfigResponse
	if err := json.Unmarshal(cfgRes.body, &authCfg); err != nil || authCfg.GoogleClientId != "test-google-client" {
		t.Fatalf("expected google_client_id=test-google-client, got %s (err=%v)", cfgRes.body, err)
	}
	var gCsrfCookieVal string
	for _, c := range cfgRes.cookies {
		if c.Name == auth.GoogleCSRFCookieName {
			gCsrfCookieVal = c.Value
		}
	}
	if gCsrfCookieVal == "" {
		t.Fatalf("expected /api/v1/auth/config to set g_csrf_token cookie")
	}

	// Unauthenticated /persons/me fails 401.
	res := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/me", nil, nil)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /persons/me, got %d", res.status)
	}

	// Unknown email via Google SSO fails 401 ACCOUNT_NOT_REGISTERED.
	res = googleSignIn(t, srv.URL, "unknown-tok", false)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unknown google email, got %d (%s)", res.status, res.body)
	}

	// Valid Google SSO signs in Admin and sets cookies.
	res = googleSignIn(t, srv.URL, "admin-tok", false)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 for admin google login, got %d (%s)", res.status, res.body)
	}
	cookies1 := extractAuthCookies(t, res.cookies)

	// Duplicate Google SSO without force returns 409 SESSION_ALREADY_ACTIVE.
	res = googleSignIn(t, srv.URL, "admin-tok", false)
	if res.status != http.StatusConflict {
		t.Fatalf("expected 409 SESSION_ALREADY_ACTIVE, got %d (%s)", res.status, res.body)
	}
	var errResp api.ErrorResponse
	if err := json.Unmarshal(res.body, &errResp); err != nil || errResp.Code != auth.ErrCodeSessionAlreadyActive {
		t.Fatalf("expected SESSION_ALREADY_ACTIVE, got %s", res.body)
	}

	// Force takeover revokes cookies1 and issues cookies2.
	res = googleSignIn(t, srv.URL, "admin-tok", true)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 for forced takeover, got %d (%s)", res.status, res.body)
	}
	cookies2 := extractAuthCookies(t, res.cookies)

	// Old session cookie1 immediately fails 401.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/me", nil, &cookies1)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for superseded session cookie, got %d", res.status)
	}

	// PUT /api/v1/auth/password without CSRF header fails 403.
	res = doJSONRequest(
		t,
		http.MethodPut,
		srv.URL+"/api/v1/auth/password",
		map[string]any{"new_password": "correct-horse-battery-staple"},
		&authCookies{session: cookies2.session},
	)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for missing CSRF on PUT /auth/password, got %d", res.status)
	}

	// PUT /api/v1/auth/password with CSRF succeeds 200.
	res = doJSONRequest(
		t,
		http.MethodPut,
		srv.URL+"/api/v1/auth/password",
		map[string]any{"new_password": "correct-horse-battery-staple"},
		&cookies2,
	)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 setting password, got %d (%s)", res.status, res.body)
	}

	// POST /api/v1/auth/logout revokes session and clears cookies.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/logout", nil, &cookies2)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 logout, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/me", nil, &cookies2)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", res.status)
	}

	// POST /api/v1/auth/login (CSRF exempt) works with newly set Argon2id password.
	res = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/auth/login",
		map[string]any{
			"email":    "admin@example.edu",
			"password": "correct-horse-battery-staple",
		},
		nil,
	)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 password login, got %d (%s)", res.status, res.body)
	}
	cookies3 := extractAuthCookies(t, res.cookies)
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/me", nil, &cookies3)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 /persons/me after password login, got %d", res.status)
	}
}

func TestPeopleGovernanceRoleSwitchRevocationAndUniformDashboardHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAuthTestServer(t)
	ctx := context.Background()

	admin, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}

	res := googleSignIn(t, srv.URL, "admin-tok", false)
	adminCookies := extractAuthCookies(t, res.cookies)

	// Admin creates MANAGEMENT, FACULTY+STUDENT, and STUDENT.
	create := func(payload map[string]any) api.PersonSummary {
		r := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons", payload, &adminCookies)
		if r.status != http.StatusCreated {
			t.Fatalf("create person failed %d: %s", r.status, r.body)
		}
		var out api.PersonSummary
		if err := json.Unmarshal(r.body, &out); err != nil {
			t.Fatalf("decode created person: %v", err)
		}
		return out
	}

	mgmt := create(map[string]any{
		"name":        "Manager",
		"email":       "mgmt@example.edu",
		"roles":       []string{"MANAGEMENT"},
		"employee_id": "EMP-M1",
	})
	faculty := create(map[string]any{
		"name":              "Prof Dual",
		"email":             "faculty@example.edu",
		"roles":             []string{"FACULTY", "STUDENT"},
		"employee_id":       "EMP-F1",
		"enrollment_number": "ENR-F1",
	})
	student := create(map[string]any{
		"name":              "Student Solo",
		"email":             "student@example.edu",
		"roles":             []string{"STUDENT"},
		"enrollment_number": "ENR-S1",
	})

	// Sign in mgmt, faculty, student.
	mgmtCookies := extractAuthCookies(t, googleSignIn(t, srv.URL, "mgmt-tok", false).cookies)
	facCookies := extractAuthCookies(t, googleSignIn(t, srv.URL, "faculty-tok", false).cookies)
	stuCookies := extractAuthCookies(t, googleSignIn(t, srv.URL, "student-tok", false).cookies)

	// Vertical hierarchy guard: MANAGEMENT cannot create ADMIN, deactivate ADMIN, or unlink Google.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons", map[string]any{
		"name":  "Bad Admin",
		"email": "bad@example.edu",
		"roles": []string{"ADMIN"},
	}, &mgmtCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 when MANAGEMENT creates ADMIN, got %d", res.status)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons/"+admin.ID.String()+"/deactivate", nil, &mgmtCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 when MANAGEMENT deactivates ADMIN, got %d", res.status)
	}
	res = doJSONRequest(t, http.MethodDelete, srv.URL+"/api/v1/persons/"+uuid.UUID(student.Id).String()+"/google", nil, &mgmtCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 when MANAGEMENT unlinks Google, got %d", res.status)
	}

	// STUDENT is blocked (403 FORBIDDEN) from the institutional /people directory (CapPeopleDirectoryRead),
	// while staff (FACULTY) still receives 200 OK with all 4 people.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/people", nil, &stuCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 /people for STUDENT, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/people", nil, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 /people for FACULTY, got %d (%s)", res.status, res.body)
	}
	var dir api.PeopleListResponse
	if err := json.Unmarshal(res.body, &dir); err != nil || len(dir.Items) != 4 {
		t.Fatalf("expected 4 people in directory, got %+v err=%v", dir, err)
	}

	// Non-owner (both STUDENT and ADMIN) viewing /persons/{faculty_id} MUST NOT see "session_activity" key in JSON.
	for _, viewer := range []struct {
		name    string
		cookies authCookies
	}{
		{"STUDENT", stuCookies},
		{"ADMIN", adminCookies},
	} {
		res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/"+uuid.UUID(faculty.Id).String(), nil, &viewer.cookies)
		if res.status != http.StatusOK {
			t.Fatalf("%s GET /persons/{id}: expected 200, got %d (%s)", viewer.name, res.status, res.body)
		}
		var rawMap map[string]any
		if err := json.Unmarshal(res.body, &rawMap); err != nil {
			t.Fatalf("decode raw dashboard JSON: %v", err)
		}
		if _, exists := rawMap["session_activity"]; exists {
			t.Fatalf("%s non-owner dashboard MUST omit session_activity key completely, got JSON: %s", viewer.name, res.body)
		}
	}

	// Owner viewing /persons/{self_id} DOES see "session_activity" populated.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/"+uuid.UUID(faculty.Id).String(), nil, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("owner GET /persons/{id}: expected 200, got %d (%s)", res.status, res.body)
	}
	var ownerRaw map[string]any
	if err := json.Unmarshal(res.body, &ownerRaw); err != nil {
		t.Fatalf("decode owner raw JSON: %v", err)
	}
	if _, exists := ownerRaw["session_activity"]; !exists {
		t.Fatalf("owner dashboard MUST include session_activity key, got JSON: %s", res.body)
	}

	// Faculty switches context to STUDENT, then fails switching to ungranted ADMIN.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/switch-context", map[string]any{"role": "STUDENT"}, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("switch-context to STUDENT failed %d: %s", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/switch-context", map[string]any{"role": "ADMIN"}, &facCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 switch-context to ungranted ADMIN, got %d", res.status)
	}

	// Removing STUDENT role while faculty's active_role == STUDENT revokes session immediately -> next request 401.
	res = doJSONRequest(t, http.MethodDelete, srv.URL+"/api/v1/persons/"+uuid.UUID(faculty.Id).String()+"/roles/STUDENT", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("remove STUDENT role failed %d: %s", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/me", nil, &facCookies)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 after active_role removed, got %d", res.status)
	}

	// ADMIN cannot deactivate their own account.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons/"+admin.ID.String()+"/deactivate", nil, &adminCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 when ADMIN self-deactivates, got %d (%s)", res.status, res.body)
	}

	// ADMIN unlinks Google for mgmt, and deactivates student (revoking student's active session immediately).
	res = doJSONRequest(t, http.MethodDelete, srv.URL+"/api/v1/persons/"+uuid.UUID(mgmt.Id).String()+"/google", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("ADMIN unlink google failed %d: %s", res.status, res.body)
	}
	var unlinkedPerson api.PersonSummary
	if err := json.Unmarshal(res.body, &unlinkedPerson); err != nil || unlinkedPerson.GoogleLinked {
		t.Fatalf("expected google_linked=false after unlink, got %s (err=%v)", res.body, err)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons/"+uuid.UUID(student.Id).String()+"/deactivate", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("ADMIN deactivate student failed %d: %s", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/me", nil, &stuCookies)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for deactivated student's active session, got %d", res.status)
	}

	// Closed DB pool masks internal error as 500 INTERNAL_ERROR with details: nil.
	pool.Close()
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/login", map[string]any{
		"email":    "admin@example.edu",
		"password": "anything",
	}, nil)
	if res.status != http.StatusInternalServerError {
		t.Fatalf("expected 500 when DB unavailable, got %d (%s)", res.status, res.body)
	}
	var maskedErr api.ErrorResponse
	if err := json.Unmarshal(res.body, &maskedErr); err != nil || maskedErr.Code != "INTERNAL_ERROR" || maskedErr.Details != nil {
		t.Fatalf("expected masked INTERNAL_ERROR response, got %s", res.body)
	}
}

func TestListPeopleRoleFilterAPI(t *testing.T) {
	t.Parallel()
	srv, pool := newAuthTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}
	empG := "EMP-GR1"
	guest, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest Prof", Email: "guest-role@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empG,
	})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enrS := "ENR-SR1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student", Email: "stu-role@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrS,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}

	loginRes := googleSignIn(t, srv.URL, "admin-tok", false)
	if loginRes.status != http.StatusOK {
		t.Fatalf("admin login: %d (%s)", loginRes.status, loginRes.body)
	}
	adminCookies := extractAuthCookies(t, loginRes.cookies)

	res := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/people?role=GUEST_INSTRUCTOR", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 /people?role=GUEST_INSTRUCTOR, got %d (%s)", res.status, res.body)
	}
	var list api.PeopleListResponse
	if err := json.Unmarshal(res.body, &list); err != nil || len(list.Items) != 1 || uuid.UUID(list.Items[0].Id) != guest.ID {
		t.Fatalf("expected 1 GUEST_INSTRUCTOR, got %+v err=%v", list, err)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/people?role=INVALID_ROLE", nil, &adminCookies)
	if res.status != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid role query, got %d (%s)", res.status, res.body)
	}
}

func TestPeoplePaginationUpdateAndReactivateAPI(t *testing.T) {
	t.Parallel()
	srv, pool := newAuthTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr2 := person.NewService(pool, time.UTC)
	if svcErr2 != nil {
		panic(svcErr2)
	}
	enrA, enrB := "ENR-PAG1", "ENR-PAG2"
	stuA, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Alice Pag", Email: "alice-pag@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrA,
	})
	if err != nil {
		t.Fatalf("create Alice: %v", err)
	}
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Bob Pag", Email: "bob-pag@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrB,
	}); err != nil {
		t.Fatalf("create Bob: %v", err)
	}

	loginRes := googleSignIn(t, srv.URL, "admin-tok", false)
	if loginRes.status != http.StatusOK {
		t.Fatalf("admin login: %d (%s)", loginRes.status, loginRes.body)
	}
	adminCookies := extractAuthCookies(t, loginRes.cookies)

	// Paginated GET /api/v1/people returns total_count, limit, offset cleanly.
	pageRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/people?limit=1&offset=1", nil, &adminCookies)
	if pageRes.status != http.StatusOK {
		t.Fatalf("GET /people paginated: %d (%s)", pageRes.status, pageRes.body)
	}
	var page api.PeopleListResponse
	if err := json.Unmarshal(pageRes.body, &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if page.TotalCount != 3 || page.Limit != 1 || page.Offset != 1 || len(page.Items) != 1 {
		t.Fatalf("unexpected paginated PeopleListResponse: %+v", page)
	}

	// PATCH /api/v1/persons/{id}
	patchRes := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/persons/"+stuA.ID.String(), map[string]any{
		"name":              "Alice Updated",
		"email":             "alice-updated@example.edu",
		"phone":             "+919999999999",
		"enrollment_number": "ENR-PAG1-NEW",
	}, &adminCookies)
	if patchRes.status != http.StatusOK {
		t.Fatalf("PATCH /persons/{id}: %d (%s)", patchRes.status, patchRes.body)
	}
	var updated api.PersonSummary
	if err := json.Unmarshal(patchRes.body, &updated); err != nil || updated.Name != "Alice Updated" || updated.Email != "alice-updated@example.edu" {
		t.Fatalf("unexpected PATCH person summary: %+v err=%v", updated, err)
	}

	// Deactivate then POST /api/v1/persons/{id}/reactivate
	deactRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons/"+stuA.ID.String()+"/deactivate", nil, &adminCookies)
	if deactRes.status != http.StatusOK {
		t.Fatalf("deactivate: %d (%s)", deactRes.status, deactRes.body)
	}
	reactRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons/"+stuA.ID.String()+"/reactivate", nil, &adminCookies)
	if reactRes.status != http.StatusOK {
		t.Fatalf("reactivate: %d (%s)", reactRes.status, reactRes.body)
	}
	var reactivated api.PersonSummary
	if err := json.Unmarshal(reactRes.body, &reactivated); err != nil || reactivated.AccountStatus != api.ACTIVE {
		t.Fatalf("expected ACTIVE after reactivate, got %+v err=%v", reactivated, err)
	}
}
