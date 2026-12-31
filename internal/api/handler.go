package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
)

const (
	serviceName          = "elearning"
	readinessTimeout     = 2 * time.Second
	errCodeDBUnavailable = "DATABASE_UNAVAILABLE"
)

const maxConcurrentSpreadsheetParses = 4

// Server implements StrictServerInterface over concrete PostgreSQL and domain services.
type Server struct {
	pool               *pgxpool.Pool
	queries            *db.Queries
	auth               *auth.Service
	person             *person.Service
	academic           *academic.Service
	storage            *storage.Service
	session            *session.Service
	attendance         *attendance.Service
	csvImport          *csvimport.Service
	audit              *audit.Recorder
	logger             *slog.Logger
	metrics            *apiMetrics
	spreadsheetParseCh chan struct{}
}

// NewServer constructs an API strict-server handler.
func NewServer(
	pool *pgxpool.Pool,
	authSvc *auth.Service,
	personSvc *person.Service,
	academicSvc *academic.Service,
	storageSvc *storage.Service,
	sessionSvc *session.Service,
	attendanceSvc *attendance.Service,
	csvImportSvc *csvimport.Service,
	auditRecorder *audit.Recorder,
	logger *slog.Logger,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		pool:               pool,
		queries:            db.New(pool),
		auth:               authSvc,
		person:             personSvc,
		academic:           academicSvc,
		storage:            storageSvc,
		session:            sessionSvc,
		attendance:         attendanceSvc,
		csvImport:          csvImportSvc,
		audit:              auditRecorder,
		logger:             logger,
		metrics:            newAPIMetrics(),
		spreadsheetParseCh: make(chan struct{}, maxConcurrentSpreadsheetParses),
	}
}

func (s *Server) GetWorkspaceSummary(ctx context.Context, _ GetWorkspaceSummaryRequestObject) (GetWorkspaceSummaryResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetWorkspaceSummary401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	summary, err := s.academic.GetWorkspaceSummary(ctx, session)
	if err != nil {
		return nil, err
	}
	return GetWorkspaceSummary200JSONResponse{
		HierarchyConfigured: summary.HierarchyConfigured,
		BusinessToday:       openapi_types.Date{Time: summary.BusinessToday},
		AcademicGroupCount:  summary.AcademicGroupCount,
		SpecialGroupCount:   summary.SpecialGroupCount,
		SessionCount:        summary.SessionCount,
		SubjectCount:        summary.SubjectCount,
		PersonCount:         summary.PersonCount,
	}, nil
}

func (s *Server) GetHealthLive(_ context.Context, _ GetHealthLiveRequestObject) (GetHealthLiveResponseObject, error) {
	return GetHealthLive200JSONResponse{
		Status:    HealthResponseStatusOk,
		Service:   serviceName,
		Timestamp: time.Now().UTC(),
	}, nil
}

func (s *Server) GetHealthReady(ctx context.Context, _ GetHealthReadyRequestObject) (GetHealthReadyResponseObject, error) {
	if err := s.checkDatabase(ctx); err != nil {
		s.logger.Error("readiness check failed", "error", err)
		return GetHealthReady503JSONResponse{
			Code:    errCodeDBUnavailable,
			Message: "Database readiness check failed",
		}, nil
	}
	return GetHealthReady200JSONResponse{
		Status:    Ready,
		Database:  ReadinessResponseDatabaseOk,
		Timestamp: time.Now().UTC(),
	}, nil
}

func (s *Server) GetAuthConfig(ctx context.Context, _ GetAuthConfigRequestObject) (GetAuthConfigResponseObject, error) {
	req, ok := httpRequestFromContext(ctx)
	if !ok {
		return nil, errors.New("missing http request in context")
	}
	w, ok := responseWriterFromContext(ctx)
	if !ok {
		return nil, errors.New("missing response writer in context")
	}
	if err := s.auth.EnsureGoogleCSRFCookie(w, req); err != nil {
		return nil, err
	}
	return GetAuthConfig200JSONResponse{
		GoogleClientId: s.auth.GoogleClientID(),
		MaxUploadBytes: s.storage.MaxUploadBytes(),
	}, nil
}

func (s *Server) PostAuthGoogle(ctx context.Context, request PostAuthGoogleRequestObject) (PostAuthGoogleResponseObject, error) {
	if request.Body == nil {
		return PostAuthGoogle400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}
	req, ok := httpRequestFromContext(ctx)
	if !ok {
		return nil, errors.New("missing http request in context")
	}
	w, ok := responseWriterFromContext(ctx)
	if !ok {
		return nil, errors.New("missing response writer in context")
	}

	cookieCSRF := ""
	if c, err := req.Cookie(auth.GoogleCSRFCookieName); err == nil {
		cookieCSRF = c.Value
	}
	force := request.Body.Force != nil && *request.Body.Force

	issued, err := s.auth.AuthenticateGoogle(ctx, request.Body.Credential, cookieCSRF, request.Body.GCsrfToken, force)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		s.recordAudit(ctx, audit.Entry{
			ActorActiveRole: "ANONYMOUS",
			Operation:       "auth.google",
			TargetType:      "person_session",
			TargetID:        "anonymous",
			Outcome:         audit.OutcomeFailure,
			Metadata: map[string]any{
				"error_code": errResp.Code,
				"force":      force,
			},
		})
		switch status {
		case http.StatusBadRequest:
			return PostAuthGoogle400JSONResponse(errResp), nil
		case http.StatusUnauthorized:
			return PostAuthGoogle401JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PostAuthGoogle403JSONResponse(errResp), nil
		case http.StatusConflict:
			return PostAuthGoogle409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	current, err := s.person.GetMe(ctx, issued.Principal)
	if err != nil {
		return nil, err
	}
	s.auth.SetSessionCookies(w, issued)
	s.recordActorAudit(ctx, issued.Principal, "auth.google", "person_session", issued.Principal.SessionID.String(), audit.OutcomeSuccess, map[string]any{
		"force": force,
	})
	return PostAuthGoogle200JSONResponse(toCurrentPersonResponse(current)), nil
}

func (s *Server) PostAuthLogin(ctx context.Context, request PostAuthLoginRequestObject) (PostAuthLoginResponseObject, error) {
	if request.Body == nil {
		return PostAuthLogin400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}
	w, ok := responseWriterFromContext(ctx)
	if !ok {
		return nil, errors.New("missing response writer in context")
	}

	force := request.Body.Force != nil && *request.Body.Force
	emailAttempt := strings.ToLower(strings.TrimSpace(string(request.Body.Email)))
	issued, err := s.auth.AuthenticatePassword(ctx, string(request.Body.Email), request.Body.Password, force)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		s.recordAudit(ctx, audit.Entry{
			ActorEmail:      emailAttempt,
			ActorActiveRole: "ANONYMOUS",
			Operation:       "auth.login",
			TargetType:      "person_session",
			TargetID:        "anonymous",
			Outcome:         audit.OutcomeFailure,
			Metadata: map[string]any{
				"error_code": errResp.Code,
				"force":      force,
			},
		})
		switch status {
		case http.StatusBadRequest:
			return PostAuthLogin400JSONResponse(errResp), nil
		case http.StatusUnauthorized:
			return PostAuthLogin401JSONResponse(errResp), nil
		case http.StatusConflict:
			return PostAuthLogin409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	current, err := s.person.GetMe(ctx, issued.Principal)
	if err != nil {
		return nil, err
	}
	s.auth.SetSessionCookies(w, issued)
	s.recordActorAudit(ctx, issued.Principal, "auth.login", "person_session", issued.Principal.SessionID.String(), audit.OutcomeSuccess, map[string]any{
		"force": force,
	})
	return PostAuthLogin200JSONResponse(toCurrentPersonResponse(current)), nil
}

func (s *Server) PostAuthLogout(ctx context.Context, _ PostAuthLogoutRequestObject) (PostAuthLogoutResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PostAuthLogout401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	w, ok := responseWriterFromContext(ctx)
	if !ok {
		return nil, errors.New("missing response writer in context")
	}

	if err := s.auth.Logout(ctx, session.SessionID); err != nil {
		return nil, err
	}
	s.auth.ClearSessionCookies(w)
	s.recordActorAudit(ctx, session, "auth.logout", "person_session", session.SessionID.String(), audit.OutcomeSuccess, nil)
	return PostAuthLogout200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) PostAuthSwitchContext(ctx context.Context, request PostAuthSwitchContextRequestObject) (PostAuthSwitchContextResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PostAuthSwitchContext401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PostAuthSwitchContext400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.auth.SwitchContext(ctx, session.SessionID, session.PersonID, auth.Role(request.Body.Role))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		s.recordActorAudit(ctx, session, "auth.switch_context", "person_session", session.SessionID.String(), audit.OutcomeFailure, map[string]any{
			"from_role":  string(session.ActiveRole),
			"to_role":    string(request.Body.Role),
			"error_code": errResp.Code,
		})
		switch status {
		case http.StatusBadRequest:
			return PostAuthSwitchContext400JSONResponse(errResp), nil
		case http.StatusUnauthorized:
			return PostAuthSwitchContext401JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PostAuthSwitchContext403JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	current, err := s.person.GetMe(ctx, updated)
	if err != nil {
		return nil, err
	}
	s.recordActorAudit(ctx, session, "auth.switch_context", "person_session", session.SessionID.String(), audit.OutcomeSuccess, map[string]any{
		"from_role": string(session.ActiveRole),
		"to_role":   string(updated.ActiveRole),
	})
	return PostAuthSwitchContext200JSONResponse(toCurrentPersonResponse(current)), nil
}

func (s *Server) PutAuthPassword(ctx context.Context, request PutAuthPasswordRequestObject) (PutAuthPasswordResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return PutAuthPassword401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return PutAuthPassword400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	if err := s.auth.UpdatePassword(ctx, session.PersonID, request.Body.NewPassword); err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		s.recordActorAudit(ctx, session, "auth.password.update", "person", session.PersonID.String(), audit.OutcomeFailure, map[string]any{
			"error_code": errResp.Code,
		})
		switch status {
		case http.StatusBadRequest:
			return PutAuthPassword400JSONResponse(errResp), nil
		case http.StatusUnauthorized:
			return PutAuthPassword401JSONResponse(errResp), nil
		case http.StatusForbidden:
			return PutAuthPassword403JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "auth.password.update", "person", session.PersonID.String(), audit.OutcomeSuccess, nil)
	return PutAuthPassword200JSONResponse{Status: StatusResponseStatusOk}, nil
}

func (s *Server) GetPersonsMe(ctx context.Context, _ GetPersonsMeRequestObject) (GetPersonsMeResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetPersonsMe401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	current, err := s.person.GetMe(ctx, session)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusUnauthorized {
			return GetPersonsMe401JSONResponse(errResp), nil
		}
		return nil, err
	}
	return GetPersonsMe200JSONResponse(toCurrentPersonResponse(current)), nil
}

func (s *Server) ListPeople(ctx context.Context, request ListPeopleRequestObject) (ListPeopleResponseObject, error) {
	if _, ok := auth.SessionFromContext(ctx); !ok {
		return ListPeople401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	q := ""
	if request.Params.Q != nil {
		q = *request.Params.Q
	}
	statusFilter := ""
	if request.Params.Status != nil {
		statusFilter = string(*request.Params.Status)
	}
	roleFilter := ""
	if request.Params.Role != nil {
		roleFilter = string(*request.Params.Role)
	}
	limit := 50
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	offset := 0
	if request.Params.Offset != nil {
		offset = *request.Params.Offset
	}

	res, err := s.person.ListPeoplePaged(ctx, person.ListPeopleFilter{
		Query:  q,
		Status: statusFilter,
		Role:   roleFilter,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if handled && status == http.StatusBadRequest {
			return ListPeople400JSONResponse(errResp), nil
		}
		return nil, err
	}

	items := make([]PersonSummary, 0, len(res.Items))
	for _, p := range res.Items {
		items = append(items, toAPIPersonSummary(p))
	}
	return ListPeople200JSONResponse{
		Items:      items,
		TotalCount: res.TotalCount,
		Limit:      res.Limit,
		Offset:     res.Offset,
	}, nil
}

func (s *Server) CreatePerson(ctx context.Context, request CreatePersonRequestObject) (CreatePersonResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return CreatePerson401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return CreatePerson400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	roles := make([]auth.Role, 0, len(request.Body.Roles))
	for _, r := range request.Body.Roles {
		roles = append(roles, auth.Role(r))
	}

	created, err := s.person.CreatePerson(ctx, session.ActiveRole, person.CreatePersonInput{
		Name:             request.Body.Name,
		Email:            string(request.Body.Email),
		Phone:            request.Body.Phone,
		Roles:            roles,
		EnrollmentNumber: request.Body.EnrollmentNumber,
		EmployeeID:       request.Body.EmployeeId,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return CreatePerson400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return CreatePerson403JSONResponse(errResp), nil
		case http.StatusConflict:
			return CreatePerson409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "person.create", "person", created.ID.String(), audit.OutcomeSuccess, map[string]any{
		"roles": request.Body.Roles,
	})
	return CreatePerson201JSONResponse(toAPIPersonSummary(created)), nil
}

func (s *Server) GetPersonDashboard(ctx context.Context, request GetPersonDashboardRequestObject) (GetPersonDashboardResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return GetPersonDashboard401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	dash, err := s.person.GetPersonDashboard(ctx, session.PersonID, uuid.UUID(request.Id), session.SessionID)
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return GetPersonDashboard400JSONResponse(errResp), nil
		case http.StatusNotFound:
			return GetPersonDashboard404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	return GetPersonDashboard200JSONResponse(toAPIPersonDashboard(dash)), nil
}

func (s *Server) DeactivatePerson(ctx context.Context, request DeactivatePersonRequestObject) (DeactivatePersonResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return DeactivatePerson401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	updated, err := s.person.DeactivatePerson(ctx, session.PersonID, session.ActiveRole, uuid.UUID(request.Id))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return DeactivatePerson400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return DeactivatePerson403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return DeactivatePerson404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "person.deactivate", "person", updated.ID.String(), audit.OutcomeSuccess, nil)
	return DeactivatePerson200JSONResponse(toAPIPersonSummary(updated)), nil
}

func (s *Server) ReactivatePerson(ctx context.Context, request ReactivatePersonRequestObject) (ReactivatePersonResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return ReactivatePerson401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	updated, err := s.person.ReactivatePerson(ctx, session.ActiveRole, uuid.UUID(request.Id))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return ReactivatePerson400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return ReactivatePerson403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return ReactivatePerson404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "person.reactivate", "person", updated.ID.String(), audit.OutcomeSuccess, nil)
	return ReactivatePerson200JSONResponse(toAPIPersonSummary(updated)), nil
}

func (s *Server) UpdatePerson(ctx context.Context, request UpdatePersonRequestObject) (UpdatePersonResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UpdatePerson401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return UpdatePerson400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.person.UpdatePerson(ctx, session.ActiveRole, uuid.UUID(request.Id), person.UpdatePersonInput{
		Name:             request.Body.Name,
		Email:            string(request.Body.Email),
		Phone:            request.Body.Phone,
		EnrollmentNumber: request.Body.EnrollmentNumber,
		EmployeeID:       request.Body.EmployeeId,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UpdatePerson400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UpdatePerson403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UpdatePerson404JSONResponse(errResp), nil
		case http.StatusConflict:
			return UpdatePerson409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "person.update", "person", updated.ID.String(), audit.OutcomeSuccess, nil)
	return UpdatePerson200JSONResponse(toAPIPersonSummary(updated)), nil
}

func (s *Server) AddPersonRole(ctx context.Context, request AddPersonRoleRequestObject) (AddPersonRoleResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return AddPersonRole401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	if request.Body == nil {
		return AddPersonRole400JSONResponse{Code: "BAD_REQUEST", Message: "Request body is required"}, nil
	}

	updated, err := s.person.AddRole(ctx, session.ActiveRole, uuid.UUID(request.Id), person.AddRoleInput{
		Role:             auth.Role(request.Body.Role),
		EnrollmentNumber: request.Body.EnrollmentNumber,
		EmployeeID:       request.Body.EmployeeId,
	})
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return AddPersonRole400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return AddPersonRole403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return AddPersonRole404JSONResponse(errResp), nil
		case http.StatusConflict:
			return AddPersonRole409JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "person.roles.add", "person", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"role": string(request.Body.Role),
	})
	return AddPersonRole200JSONResponse(toAPIPersonSummary(updated)), nil
}

func (s *Server) RemovePersonRole(ctx context.Context, request RemovePersonRoleRequestObject) (RemovePersonRoleResponseObject, error) {
	session, ok := auth.SessionFromContext(ctx)
	if !ok {
		return RemovePersonRole401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}

	updated, err := s.person.RemoveRole(ctx, session.ActiveRole, uuid.UUID(request.Id), auth.Role(request.Role))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return RemovePersonRole400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return RemovePersonRole403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return RemovePersonRole404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, session, "person.roles.remove", "person", updated.ID.String(), audit.OutcomeSuccess, map[string]any{
		"role": string(request.Role),
	})
	return RemovePersonRole200JSONResponse(toAPIPersonSummary(updated)), nil
}

func (s *Server) UnlinkPersonGoogle(ctx context.Context, request UnlinkPersonGoogleRequestObject) (UnlinkPersonGoogleResponseObject, error) {
	actor, ok := auth.SessionFromContext(ctx)
	if !ok {
		return UnlinkPersonGoogle401JSONResponse{Code: auth.ErrCodeUnauthorized, Message: "Authentication required"}, nil
	}
	updated, err := s.person.UnlinkGoogle(ctx, uuid.UUID(request.Id))
	if err != nil {
		status, errResp, handled := mapDomainError(err)
		if !handled {
			return nil, err
		}
		switch status {
		case http.StatusBadRequest:
			return UnlinkPersonGoogle400JSONResponse(errResp), nil
		case http.StatusForbidden:
			return UnlinkPersonGoogle403JSONResponse(errResp), nil
		case http.StatusNotFound:
			return UnlinkPersonGoogle404JSONResponse(errResp), nil
		default:
			return nil, err
		}
	}

	s.recordActorAudit(ctx, actor, "person.google.unlink", "person", updated.ID.String(), audit.OutcomeSuccess, nil)
	return UnlinkPersonGoogle200JSONResponse(toAPIPersonSummary(updated)), nil
}

func (s *Server) checkDatabase(ctx context.Context) error {
	if s.pool == nil {
		return errors.New("database pool is nil")
	}
	checkCtx, cancel := context.WithTimeout(ctx, readinessTimeout)
	defer cancel()

	if err := s.pool.Ping(checkCtx); err != nil {
		return err
	}
	val, err := s.queries.CheckReady(checkCtx)
	if err != nil {
		return err
	}
	if val != 1 {
		return errors.New("unexpected readiness check value")
	}
	return nil
}

func mapDomainError(err error) (int, ErrorResponse, bool) {
	if appErr, ok := apperr.As(err); ok {
		return appErr.Status, ErrorResponse{
			Code:    appErr.Code,
			Message: appErr.Message,
		}, true
	}
	return 0, ErrorResponse{}, false
}

func toAPIRoles(roles []auth.Role) []Role {
	out := make([]Role, 0, len(roles))
	for _, r := range roles {
		out = append(out, Role(r))
	}
	return out
}

func toAPIPersonSummary(p person.PersonSummary) PersonSummary {
	return PersonSummary{
		Id:               openapi_types.UUID(p.ID),
		Name:             p.Name,
		Email:            openapi_types.Email(p.Email),
		Phone:            p.Phone,
		AccountStatus:    AccountStatus(p.AccountStatus),
		Roles:            toAPIRoles(p.Roles),
		GoogleLinked:     p.GoogleLinked,
		EnrollmentNumber: p.EnrollmentNumber,
		EmployeeId:       p.EmployeeID,
		CreatedAt:        p.CreatedAt,
	}
}

func toAPIAcademicGroups(groups []person.AcademicGroupSummary) []AcademicGroupSummary {
	out := make([]AcademicGroupSummary, 0, len(groups))
	for _, g := range groups {
		out = append(out, AcademicGroupSummary{
			Id:                  openapi_types.UUID(g.ID),
			AnchorId:            g.AnchorID,
			Label:               g.Label,
			LifecycleState:      g.LifecycleState,
			MembershipStartedAt: g.MembershipStartedAt,
			MembershipEndedAt:   g.MembershipEndedAt,
			MembershipIsActive:  g.MembershipIsActive,
		})
	}
	return out
}

func toAPISpecialGroups(groups []person.SpecialGroupSummary) []SpecialGroupSummary {
	out := make([]SpecialGroupSummary, 0, len(groups))
	for _, g := range groups {
		out = append(out, SpecialGroupSummary{
			Id:             openapi_types.UUID(g.ID),
			AnchorId:       g.AnchorID,
			Name:           g.Name,
			LifecycleState: g.LifecycleState,
		})
	}
	return out
}

func toAPISessionActivity(items []person.SessionActivityItem) []SessionActivityItem {
	out := make([]SessionActivityItem, 0, len(items))
	for _, item := range items {
		out = append(out, SessionActivityItem{
			Id:            openapi_types.UUID(item.ID),
			ActiveRole:    Role(item.ActiveRole),
			CreatedAt:     item.CreatedAt,
			LastSeenAt:    item.LastSeenAt,
			IdleExpiresAt: item.IdleExpiresAt,
			RevokedAt:     item.RevokedAt,
			IsCurrent:     item.IsCurrent,
		})
	}
	return out
}

func toAPIPersonDashboard(d person.PersonDashboard) PersonDashboard {
	var activity *[]SessionActivityItem
	if d.SessionActivity != nil {
		items := toAPISessionActivity(*d.SessionActivity)
		activity = &items
	}
	return PersonDashboard{
		Id:                 openapi_types.UUID(d.ID),
		Name:               d.Name,
		Email:              openapi_types.Email(d.Email),
		Phone:              d.Phone,
		AccountStatus:      AccountStatus(d.AccountStatus),
		Roles:              toAPIRoles(d.Roles),
		GoogleLinked:       d.GoogleLinked,
		EnrollmentNumber:   d.EnrollmentNumber,
		EmployeeId:         d.EmployeeID,
		CreatedAt:          d.CreatedAt,
		AcademicGroupCount: d.AcademicGroupCount,
		SpecialGroupCount:  d.SpecialGroupCount,
		AcademicGroups:     toAPIAcademicGroups(d.AcademicGroups),
		SpecialGroups:      toAPISpecialGroups(d.SpecialGroups),
		SessionActivity:    activity,
	}
}

func toCurrentPersonResponse(c person.CurrentPerson) CurrentPersonResponse {
	var activity []SessionActivityItem
	if c.SessionActivity != nil {
		activity = toAPISessionActivity(*c.SessionActivity)
	} else {
		activity = []SessionActivityItem{}
	}
	return CurrentPersonResponse{
		Id:                 openapi_types.UUID(c.ID),
		Name:               c.Name,
		Email:              openapi_types.Email(c.Email),
		Phone:              c.Phone,
		AccountStatus:      AccountStatus(c.AccountStatus),
		Roles:              toAPIRoles(c.Roles),
		ActiveRole:         Role(c.ActiveRole),
		HasPassword:        c.HasPassword,
		GoogleLinked:       c.GoogleLinked,
		EnrollmentNumber:   c.EnrollmentNumber,
		EmployeeId:         c.EmployeeID,
		CreatedAt:          c.CreatedAt,
		AcademicGroupCount: c.AcademicGroupCount,
		SpecialGroupCount:  c.SpecialGroupCount,
		AcademicGroups:     toAPIAcademicGroups(c.AcademicGroups),
		SpecialGroups:      toAPISpecialGroups(c.SpecialGroups),
		SessionActivity:    activity,
	}
}
