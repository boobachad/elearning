package session_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
)

type sessionFixture struct {
	pool     *pgxpool.Pool
	svc      *session.Service
	acSvc    *academic.Service
	admin    auth.SessionPrincipal
	mgmt     auth.SessionPrincipal
	facA     auth.SessionPrincipal
	facB     auth.SessionPrincipal
	guest    auth.SessionPrincipal
	student1 auth.SessionPrincipal
	student2 auth.SessionPrincipal
	ag1      academic.AcademicGroup
	ag2      academic.AcademicGroup
	agClosed academic.AcademicGroup
	sg1      academic.SpecialGroup
	sg2      academic.SpecialGroup
	subCS101 academic.Subject
	subUnmap academic.Subject
}

//go:fix inline

func setupSessionFixture(t *testing.T) sessionFixture {
	t.Helper()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc, svcErr1 := session.NewService(pool, nil, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}
	pSvc, svcErr2 := person.NewService(pool, time.UTC)
	if svcErr2 != nil {
		panic(svcErr2)
	}
	acSvc := academic.NewService(pool, time.UTC)

	mkPerson := func(name, email string, role auth.Role, affil string) auth.SessionPrincipal {
		in := person.CreatePersonInput{Name: name, Email: email, Roles: []auth.Role{role}}
		switch role {
		case auth.RoleStudent:
			in.EnrollmentNumber = &affil
		case auth.RoleFaculty, auth.RoleGuestInstructor:
			in.EmployeeID = &affil
		case auth.RoleAdmin, auth.RoleManagement:
		}
		p, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, in)
		if err != nil {
			t.Fatalf("create %s: %v", email, err)
		}
		return auth.SessionPrincipal{PersonID: p.ID, ActiveRole: role, Name: p.Name, Email: p.Email}
	}

	admin := mkPerson("Admin", "admin@sess.test", auth.RoleAdmin, "")
	mgmt := mkPerson("Mgmt", "mgmt@sess.test", auth.RoleManagement, "")
	facA := mkPerson("Faculty A", "faca@sess.test", auth.RoleFaculty, "FAC-A")
	facB := mkPerson("Faculty B", "facb@sess.test", auth.RoleFaculty, "FAC-B")
	guest := mkPerson("Guest", "guest@sess.test", auth.RoleGuestInstructor, "GST-1")
	stu1 := mkPerson("Student 1", "stu1@sess.test", auth.RoleStudent, "ENR-1")
	stu2 := mkPerson("Student 2", "stu2@sess.test", auth.RoleStudent, "ENR-2")

	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 3, Key: "division", Label: "Division", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	today := time.Now().UTC()
	ag1, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": new("SOE"), "batch": new("2026"), "division": new("A")},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": new("SOE"), "batch": new("2026"), "division": new("B")},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}
	closedTo := today.AddDate(0, 0, -2)
	agClosed, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": new("SOE"), "batch": new("2025"), "division": new("Z")},
		EffectiveFrom: today.AddDate(0, -6, 0),
		EffectiveTo:   &closedTo,
	})
	if err != nil {
		t.Fatalf("create agClosed: %v", err)
	}

	subCS101, err := acSvc.CreateSubject(ctx, "CS101", "Data Structures")
	if err != nil {
		t.Fatalf("create CS101: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, subCS101.ID, []uuid.UUID{ag1.ID, ag2.ID}); err != nil {
		t.Fatalf("map CS101: %v", err)
	}
	subUnmap, err := acSvc.CreateSubject(ctx, "CS999", "Unmapped Course")
	if err != nil {
		t.Fatalf("create CS999: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, subUnmap.ID, []uuid.UUID{ag1.ID}); err != nil {
		t.Fatalf("map CS999 to ag1 only: %v", err)
	}

	sg1, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "AI Lab", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg1: %v", err)
	}
	sg2, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "Robotics", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg2: %v", err)
	}

	if _, err := acSvc.AddSpecialGroupInstructors(ctx, sg1.Slug, []uuid.UUID{facA.PersonID, guest.PersonID}); err != nil {
		t.Fatalf("allocate sg1 instructors: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupMembers(ctx, sg1.Slug, []uuid.UUID{stu2.PersonID}); err != nil {
		t.Fatalf("add sg1 member: %v", err)
	}

	return sessionFixture{
		pool:     pool,
		svc:      svc,
		acSvc:    acSvc,
		admin:    admin,
		mgmt:     mgmt,
		facA:     facA,
		facB:     facB,
		guest:    guest,
		student1: stu1,
		student2: stu2,
		ag1:      ag1,
		ag2:      ag2,
		agClosed: agClosed,
		sg1:      sg1,
		sg2:      sg2,
		subCS101: subCS101,
		subUnmap: subUnmap,
	}
}

func assertSessionErrCode(t *testing.T, err error, expectedStatus int, expectedCode string) {
	t.Helper()
	sErr, ok := session.AsError(err)
	if !ok {
		t.Fatalf("expected *session.Error(%d %s), got %v", expectedStatus, expectedCode, err)
	}
	if sErr.Status != expectedStatus || sErr.Code != expectedCode {
		t.Fatalf("expected (%d %s), got (%d %s): %s", expectedStatus, expectedCode, sErr.Status, sErr.Code, sErr.Message)
	}
}

func TestSixPreStartGatesAndCombinedSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	// Gate 1: >= 1 group required.
	_, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Empty", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	// Gate 2: Single-type isolation (ACADEMIC xor SPECIAL).
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Mixed", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}}, SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeGroupTypeMismatch)

	// Gate 3: OPEN group required.
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Closed Group", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.agClosed.ID}},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeGroupNotOpen)

	// Gate 4a: ACADEMIC requires subject_id.
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "No Subject", GroupType: session.GroupTypeAcademic,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeSubjectRequired)

	// Gate 4b: subject_id must be mapped to EVERY participating academic group (subUnmap is on ag1 only, not ag2).
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Partial Mapping", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subUnmap.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}, {AcademicGroupID: fx.ag2.ID}},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeSubjectNotMapped)
	if !strings.Contains(err.Error(), fx.ag2.Label) || strings.Contains(err.Error(), fx.ag1.Label) {
		t.Fatalf("expected SUBJECT_NOT_MAPPED error to name only unmapped group %q, got: %s", fx.ag2.Label, err.Error())
	}

	// Gate 6a: GUEST_INSTRUCTOR requires explicit active allocation for EVERY group.
	if _, err := fx.acSvc.BulkAssignInstructors(ctx, []uuid.UUID{fx.ag1.ID}, []uuid.UUID{fx.guest.PersonID}); err != nil {
		t.Fatalf("assign guest to ag1: %v", err)
	}
	_, err = fx.svc.CreateSession(ctx, fx.guest, session.CreateSessionInput{
		Title: "Guest Unallocated AG2", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}, {AcademicGroupID: fx.ag2.ID}},
	})
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)

	// Gate 6b: FACULTY requires explicit allocation on SPECIAL groups.
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Faculty Unallocated SG2", GroupType: session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID, fx.sg2.ID},
	})
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)

	// Valid combined ACADEMIC session across ag1 + ag2 by facA.
	created, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Trees & Graphs", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}, {AcademicGroupID: fx.ag2.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession combined academic: %v", err)
	}
	if created.LifecycleState != session.LifecycleLive || len(created.Groups) != 2 {
		t.Fatalf("unexpected created session: %+v", created)
	}

	// Gate 5: <= 1 LIVE session per group -> 409 GROUP_ALREADY_LIVE on overlapping ag2.
	_, err = fx.svc.CreateSession(ctx, fx.facB, session.CreateSessionInput{
		Title: "Overlap Live", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag2.ID}},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)
}

func TestLifecycle24hLockParticipantsTextBlocksAndSections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	sess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Algorithms 101", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}, {AcademicGroupID: fx.ag2.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Cannot delete LIVE session before ending.
	err = fx.svc.DeleteSession(ctx, fx.facA, sess.Slug)
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeSessionStillLive)

	// Text blocks: create, reject >32768, update, reorder, delete.
	_, err = fx.svc.CreateTextBlock(ctx, fx.facA, sess.Slug, strings.Repeat("x", session.MaxTextBlockLength+1))
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	b1, err := fx.svc.CreateTextBlock(ctx, fx.facA, sess.Slug, "## Part 1")
	if err != nil {
		t.Fatalf("CreateTextBlock 1: %v", err)
	}
	b2, err := fx.svc.CreateTextBlock(ctx, fx.facA, sess.Slug, "## Part 2")
	if err != nil {
		t.Fatalf("CreateTextBlock 2: %v", err)
	}
	b3, err := fx.svc.CreateTextBlock(ctx, fx.facA, sess.Slug, "## Part 3")
	if err != nil {
		t.Fatalf("CreateTextBlock 3: %v", err)
	}

	reordered, err := fx.svc.ReorderTextBlocks(ctx, fx.facA, sess.Slug, []uuid.UUID{b3.ID, b1.ID, b2.ID})
	if err != nil {
		t.Fatalf("ReorderTextBlocks: %v", err)
	}
	if reordered[0].ID != b3.ID || reordered[0].Position != 1 || reordered[2].ID != b2.ID || reordered[2].Position != 3 {
		t.Fatalf("unexpected reorder result: %+v", reordered)
	}

	if err := fx.svc.DeleteTextBlock(ctx, fx.facA, sess.Slug, b1.ID); err != nil {
		t.Fatalf("DeleteTextBlock: %v", err)
	}

	// Material sections: NFC + whitespace -> _, 409 duplicate, rename.
	sec1, err := fx.svc.CreateMaterialSection(ctx, fx.facA, sess.Slug, "  Week 01  Slides ")
	if err != nil {
		t.Fatalf("CreateMaterialSection: %v", err)
	}
	if sec1.Name != "Week_01_Slides" {
		t.Fatalf("expected normalized section name Week_01_Slides, got %q", sec1.Name)
	}
	_, err = fx.svc.CreateMaterialSection(ctx, fx.facA, sess.Slug, "week_01_slides")
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeMaterialSectionExists)

	if _, err := fx.svc.RenameMaterialSection(ctx, fx.facA, sess.Slug, sec1.ID, "Week 01 Decks"); err != nil {
		t.Fatalf("RenameMaterialSection: %v", err)
	}

	// Participants: remove one group cleanly, reject removing the final group.
	afterRemove, err := fx.svc.RemoveSessionGroup(ctx, fx.facA, sess.Slug, fx.ag2.ID)
	if err != nil || len(afterRemove.Groups) != 1 {
		t.Fatalf("RemoveSessionGroup failed: len=%d err=%v", len(afterRemove.Groups), err)
	}
	_, err = fx.svc.RemoveSessionGroup(ctx, fx.facA, sess.Slug, fx.ag1.ID)
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeCannotRemoveLastGroup)

	_, err = fx.svc.UpdateParticipants(ctx, fx.facA, sess.Slug, session.UpdateParticipantsInput{})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeCannotRemoveLastGroup)

	// End session by ADMIN (session.admin.end) -> ENDED (24h window).
	ended, err := fx.svc.EndSession(ctx, fx.admin, sess.Slug)
	if err != nil {
		t.Fatalf("EndSession by admin: %v", err)
	}
	if ended.LifecycleState != session.LifecycleEnded || ended.EditableUntil == nil {
		t.Fatalf("expected ENDED with editable_until, got %+v", ended)
	}

	// Still editable within 24h window.
	if _, err := fx.svc.UpdateSession(ctx, fx.facA, sess.Slug, session.UpdateSessionInput{Title: "Algorithms 101 Updated"}); err != nil {
		t.Fatalf("UpdateSession inside 24h window failed: %v", err)
	}

	// Fast-forward ended_at past 24h -> LOCKED for ALL roles including ADMIN!
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = now() - interval '26 hours', ended_at = now() - interval '25 hours' WHERE id = $1`, sess.ID); err != nil {
		t.Fatalf("backdate ended_at: %v", err)
	}

	_, err = fx.svc.UpdateSession(ctx, fx.admin, sess.Slug, session.UpdateSessionInput{Title: "Admin Override"})
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	_, err = fx.svc.UpdateParticipants(ctx, fx.admin, sess.Slug, session.UpdateParticipantsInput{Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}, {AcademicGroupID: fx.ag2.ID}}})
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	_, err = fx.svc.CreateTextBlock(ctx, fx.admin, sess.Slug, "After lock")
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	_, err = fx.svc.UpdateTextBlock(ctx, fx.admin, sess.Slug, b3.ID, "Edited after lock")
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	_, err = fx.svc.ReorderTextBlocks(ctx, fx.admin, sess.Slug, []uuid.UUID{b2.ID, b3.ID})
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	err = fx.svc.DeleteTextBlock(ctx, fx.admin, sess.Slug, b3.ID)
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	_, err = fx.svc.CreateMaterialSection(ctx, fx.admin, sess.Slug, "Locked Sec")
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	_, err = fx.svc.RenameMaterialSection(ctx, fx.admin, sess.Slug, sec1.ID, "Locked Rename")
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	err = fx.svc.DeleteMaterialSection(ctx, fx.admin, sess.Slug, sec1.ID)
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	err = fx.svc.DeleteSession(ctx, fx.admin, sess.Slug)
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeSessionLocked)

	// Ended (<24h) session can be deleted cleanly.
	sess2, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Deletable Session", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag2.ID}},
	})
	if err != nil {
		t.Fatalf("create deletable session: %v", err)
	}
	if _, err := fx.svc.EndSession(ctx, fx.facA, sess2.Slug); err != nil {
		t.Fatalf("end deletable session: %v", err)
	}
	if err := fx.svc.DeleteSession(ctx, fx.facA, sess2.Slug); err != nil {
		t.Fatalf("DeleteSession ended (<24h): %v", err)
	}
	_, err = fx.svc.GetSessionBySlug(ctx, fx.admin, sess2.Slug)
	assertSessionErrCode(t, err, http.StatusNotFound, session.ErrCodeNotFound)
}

func TestNoPeepingAndHistoricalTenureVisibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	// Create session S_before in ag1 BEFORE student1 joins ag1 (tests retroactive visibility).
	sBefore, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Pre-Enrollment Lecture", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("create sBefore: %v", err)
	}
	if _, err := fx.svc.CreateTextBlock(ctx, fx.facA, sBefore.Slug, "Secret notes"); err != nil {
		t.Fatalf("create text block: %v", err)
	}
	if _, err := fx.svc.EndSession(ctx, fx.facA, sBefore.Slug); err != nil {
		t.Fatalf("end sBefore: %v", err)
	}

	// Backdate sBefore.created_at to T-10d.
	tMinus10 := time.Now().UTC().AddDate(0, 0, -10)
	tMinus5 := time.Now().UTC().AddDate(0, 0, -5)
	tMinus2 := time.Now().UTC().AddDate(0, 0, -2)
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET created_at = $1, started_at = $1, ended_at = $1 WHERE id = $2`, tMinus10, sBefore.ID); err != nil {
		t.Fatalf("backdate sBefore: %v", err)
	}

	// Student1 joins ag1 at T-5d, then transitions to ag2 at T-2d.
	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student1.PersonID, fx.ag1.ID, tMinus5, nil); err != nil {
		t.Fatalf("initial placement ag1: %v", err)
	}
	if _, err := fx.acSvc.TransitionPlacement(ctx, fx.student1.PersonID, fx.ag2.ID, tMinus2, nil); err != nil {
		t.Fatalf("transition placement ag2: %v", err)
	}

	// Create session S_after in ag1 at now() (> T-2d ended_at!).
	sAfter, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Post-Transfer Lecture", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("create sAfter: %v", err)
	}

	// Student1 retains historical access to all sessions in prior AG ag1 (both sBefore and sAfter while ag1 remains open).
	stuList, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{})
	if err != nil {
		t.Fatalf("ListSessions student1: %v", err)
	}
	if len(stuList.Items) != 2 || stuList.TotalCount != 2 {
		t.Fatalf("expected both sBefore and sAfter for student1, got %+v", stuList)
	}
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.student1, sBefore.Slug); err != nil {
		t.Fatalf("GetSessionBySlug sBefore for student1: %v", err)
	}
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.student1, sAfter.Slug); err != nil {
		t.Fatalf("GetSessionBySlug sAfter for student1: %v", err)
	}

	// No Peeping: peer Faculty B sees sAfter in ListSessions metadata, but gets 403 on GetSessionBySlug!
	facBList, err := fx.svc.ListSessions(ctx, fx.facB, session.ListSessionsFilter{})
	if err != nil || len(facBList.Items) != 2 || facBList.TotalCount != 2 {
		t.Fatalf("expected 2 metadata sessions for peer facB, got len=%d total=%d err=%v", len(facBList.Items), facBList.TotalCount, err)
	}
	_, err = fx.svc.GetSessionBySlug(ctx, fx.facB, sAfter.Slug)
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)

	// ADMIN and MANAGEMENT can inspect all sessions.
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.admin, sAfter.Slug); err != nil {
		t.Fatalf("admin read sAfter: %v", err)
	}
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.mgmt, sAfter.Slug); err != nil {
		t.Fatalf("mgmt read sAfter: %v", err)
	}

	// Special group removal revokes student2 access immediately; guest allocation revocation blocks edits.
	specSess, err := fx.svc.CreateSession(ctx, fx.guest, session.CreateSessionInput{
		Title: "Guest AI Session", GroupType: session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("guest create special session: %v", err)
	}
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.student2, specSess.Slug); err != nil {
		t.Fatalf("student2 read special session: %v", err)
	}
	if err := fx.acSvc.RemoveSpecialGroupMember(ctx, fx.sg1.Slug, fx.student2.PersonID); err != nil {
		t.Fatalf("remove student2 from sg1: %v", err)
	}
	_, err = fx.svc.GetSessionBySlug(ctx, fx.student2, specSess.Slug)
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)

	// Revoke guest instructor allocation on sg1 -> blocks editing specSess.
	if err := fx.acSvc.RevokeSpecialGroupInstructor(ctx, fx.sg1.Slug, fx.guest.PersonID); err != nil {
		t.Fatalf("revoke guest allocation: %v", err)
	}
	_, err = fx.svc.UpdateSession(ctx, fx.guest, specSess.Slug, session.UpdateSessionInput{Title: "Should Fail"})
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)
}

func TestListSessionsBoundedPaginationDateWindowAndSubBatchTenure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	// Invalid pagination and date bounds return 400 BAD_REQUEST.
	now := time.Now().UTC().Truncate(time.Second)
	later := now.Add(time.Hour)
	_, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{From: &later, To: &now})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	_, err = fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{Limit: -1})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	_, err = fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{Limit: 201})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	_, err = fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{Offset: -1})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	// Place student1 in ag1 at T-10d and create two sub-batches A1 and A2.
	tMinus10 := now.AddDate(0, 0, -10)
	tMinus5 := now.AddDate(0, 0, -5)
	tMinus4 := now.AddDate(0, 0, -4)
	tMinus3 := now.AddDate(0, 0, -3)
	tMinus2 := now.AddDate(0, 0, -2)
	tMinus1 := now.AddDate(0, 0, -1)

	placement, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student1.PersonID, fx.ag1.ID, tMinus10, nil)
	if err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}

	var sbA1, sbA2 uuid.UUID
	if err := fx.pool.QueryRow(ctx,
		`INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'sba10001', 'A1') RETURNING id`,
		fx.ag1.ID,
	).Scan(&sbA1); err != nil {
		t.Fatalf("insert sub-batch A1: %v", err)
	}
	if err := fx.pool.QueryRow(ctx,
		`INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'sba20002', 'A2') RETURNING id`,
		fx.ag1.ID,
	).Scan(&sbA2); err != nil {
		t.Fatalf("insert sub-batch A2: %v", err)
	}

	// Student1 is in A1 [T-5d, T-2d), then switches to A2 [T-2d, NULL).
	if _, err := fx.pool.Exec(ctx,
		`INSERT INTO academic_sub_batch_memberships (academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at)
		 VALUES ($1, $2, $3, $4, $5, $6), ($1, $7, $3, $4, $6, NULL)`,
		fx.ag1.ID, sbA1, placement.ID, fx.student1.PersonID, tMinus5, tMinus2, sbA2,
	); err != nil {
		t.Fatalf("insert sub-batch memberships: %v", err)
	}

	mkEndedSession := func(title string, started, ended time.Time, subBatchID *uuid.UUID) session.SessionDetail {
		created, cErr := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
			Title:     title,
			GroupType: session.GroupTypeAcademic,
			SubjectID: &fx.subCS101.ID,
			Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
		})
		if cErr != nil {
			t.Fatalf("create %s: %v", title, cErr)
		}
		if _, eErr := fx.svc.EndSession(ctx, fx.facA, created.Slug); eErr != nil {
			t.Fatalf("end %s: %v", title, eErr)
		}
		if _, uErr := fx.pool.Exec(ctx,
			`UPDATE teaching_sessions SET started_at = $1, created_at = $1, ended_at = $2 WHERE id = $3`,
			started, ended, created.ID,
		); uErr != nil {
			t.Fatalf("update %s timestamps: %v", title, uErr)
		}
		if subBatchID != nil {
			if _, sgErr := fx.pool.Exec(ctx,
				`UPDATE session_groups SET sub_batch_id = $1 WHERE session_id = $2`,
				*subBatchID, created.ID,
			); sgErr != nil {
				t.Fatalf("update %s session_groups sub_batch_id: %v", title, sgErr)
			}
		}
		return created
	}

	// s1: whole cohort (sub_batch_id NULL) at T-4d (LOCKED).
	s1 := mkEndedSession("Whole Cohort S1", tMinus4, tMinus4.Add(time.Hour), nil)
	// s2: A1 at T-3d (LOCKED) -> visible to student1.
	s2 := mkEndedSession("Lab A1 S2", tMinus3, tMinus3.Add(time.Hour), &sbA1)
	// s3: A2 at T-3d (LOCKED) -> BEFORE student1 joined A2 at T-2d -> HIDDEN from student1!
	s3 := mkEndedSession("Lab A2 Early S3", tMinus3.Add(2*time.Hour), tMinus3.Add(3*time.Hour), &sbA2)
	// s4: A2 at T-1d (ENDED: ended 23h ago -> within 24h) -> visible to student1.
	s4 := mkEndedSession("Lab A2 Current S4", tMinus1, now.Add(-23*time.Hour), &sbA2)
	// s5: whole cohort LIVE at now.
	s5, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Live Now S5",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("create s5: %v", err)
	}
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $1, created_at = $1 WHERE id = $2`, now, s5.ID); err != nil {
		t.Fatalf("update s5 started_at: %v", err)
	}

	// Pagination for faculty: total 5, limit=2 offset=0 -> [s5, s4]; offset=2 -> [s3, s2]; offset=4 -> [s1].
	p1, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{Limit: 2, Offset: 0})
	if err != nil || p1.TotalCount != 5 || len(p1.Items) != 2 || p1.Items[0].ID != s5.ID || p1.Items[1].ID != s4.ID {
		t.Fatalf("unexpected page 1: %+v err=%v", p1, err)
	}
	p2, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{Limit: 2, Offset: 2})
	if err != nil || p2.TotalCount != 5 || len(p2.Items) != 2 || p2.Items[0].ID != s3.ID || p2.Items[1].ID != s2.ID {
		t.Fatalf("unexpected page 2: %+v err=%v", p2, err)
	}
	p3, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{Limit: 2, Offset: 4})
	if err != nil || p3.TotalCount != 5 || len(p3.Items) != 1 || p3.Items[0].ID != s1.ID {
		t.Fatalf("unexpected page 3: %+v err=%v", p3, err)
	}

	// Half-open [from, to) on started_at: [tMinus3, tMinus1) includes s3, s2 and excludes s4 (started_at == tMinus1) and s1 (tMinus4).
	winRes, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{From: &tMinus3, To: &tMinus1})
	if err != nil || winRes.TotalCount != 2 || len(winRes.Items) != 2 || winRes.Items[0].ID != s3.ID || winRes.Items[1].ID != s2.ID {
		t.Fatalf("unexpected [from, to) result: %+v err=%v", winRes, err)
	}

	// Student1 visibility: sees s5, s4, s2, s1 (4 total), EXCLUDES s3 (A2 before T-2d)!
	stuRes, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{})
	if err != nil || stuRes.TotalCount != 4 || len(stuRes.Items) != 4 {
		t.Fatalf("expected 4 sessions for student1, got %+v err=%v", stuRes, err)
	}
	for _, item := range stuRes.Items {
		if item.ID == s3.ID {
			t.Fatalf("student1 leaked pre-switch sub-batch session s3")
		}
	}

	// Filter by sub_batch_id = sbA2: facA sees s4 & s3 (2), student1 sees only s4 (1).
	facSub, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{SubBatchID: &sbA2})
	if err != nil || facSub.TotalCount != 2 || len(facSub.Items) != 2 {
		t.Fatalf("expected 2 sbA2 sessions for facA, got %+v err=%v", facSub, err)
	}
	stuSub, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{SubBatchID: &sbA2})
	if err != nil || stuSub.TotalCount != 1 || len(stuSub.Items) != 1 || stuSub.Items[0].ID != s4.ID {
		t.Fatalf("expected 1 sbA2 session (s4) for student1, got %+v err=%v", stuSub, err)
	}

	// Sargable 24h lifecycle filter check: LIVE=[s5], ENDED=[s4], LOCKED=[s3,s2,s1].
	endedRes, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{LifecycleState: session.LifecycleEnded})
	if err != nil || endedRes.TotalCount != 1 || len(endedRes.Items) != 1 || endedRes.Items[0].ID != s4.ID {
		t.Fatalf("expected 1 ENDED session (s4), got %+v err=%v", endedRes, err)
	}
	lockedRes, err := fx.svc.ListSessions(ctx, fx.facA, session.ListSessionsFilter{LifecycleState: session.LifecycleLocked})
	if err != nil || lockedRes.TotalCount != 3 || len(lockedRes.Items) != 3 {
		t.Fatalf("expected 3 LOCKED sessions, got %+v err=%v", lockedRes, err)
	}
}

func TestGetCalendarSummaryValidationTimezoneAndVisibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)

	// Invalid inputs -> 400 BAD_REQUEST.
	_, err := fx.svc.GetCalendarSummary(ctx, fx.facA, session.CalendarSummaryFilter{From: to, To: from})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	_, err = fx.svc.GetCalendarSummary(ctx, fx.facA, session.CalendarSummaryFilter{From: from, To: from.Add(62*24*time.Hour + time.Second)})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	_, err = fx.svc.GetCalendarSummary(ctx, fx.facA, session.CalendarSummaryFilter{From: from, To: to, TZ: "Local"})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	_, err = fx.svc.GetCalendarSummary(ctx, fx.facA, session.CalendarSummaryFilter{From: from, To: to, TZ: "Invalid/Zone"})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	// Boundary: exact 62 days succeeds.
	ok62, err := fx.svc.GetCalendarSummary(ctx, fx.facA, session.CalendarSummaryFilter{From: from, To: from.Add(62 * 24 * time.Hour)})
	if err != nil || len(ok62.Days) != 0 {
		t.Fatalf("expected empty 62d summary, got %+v err=%v", ok62, err)
	}

	// Create 2 sessions:
	// 1) ag1 LIVE at 2026-05-01T20:00:00Z (UTC date 2026-05-01, Asia/Kolkata date 2026-05-02).
	// 2) sg1 ENDED at 2026-05-01T10:00:00Z (both UTC & Asia/Kolkata date 2026-05-01).
	sAcad, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Evening Lecture", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("create sAcad: %v", err)
	}
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $1, created_at = $1 WHERE id = $2`,
		time.Date(2026, 5, 1, 20, 0, 0, 0, time.UTC), sAcad.ID); err != nil {
		t.Fatalf("set sAcad started_at: %v", err)
	}

	sSpec, err := fx.svc.CreateSession(ctx, fx.guest, session.CreateSessionInput{
		Title: "Special Morning", GroupType: session.GroupTypeSpecial, SubjectID: &fx.subCS101.ID,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("create sSpec: %v", err)
	}
	if _, err := fx.svc.EndSession(ctx, fx.guest, sSpec.Slug); err != nil {
		t.Fatalf("end sSpec: %v", err)
	}
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $1, created_at = $1, ended_at = $2 WHERE id = $3`,
		time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC),
		sSpec.ID); err != nil {
		t.Fatalf("set sSpec timestamps: %v", err)
	}

	// Admin in UTC: 2026-05-01 has total_count=2, live_count=1.
	utcRes, err := fx.svc.GetCalendarSummary(ctx, fx.admin, session.CalendarSummaryFilter{From: from, To: to, TZ: "UTC"})
	if err != nil || len(utcRes.Days) != 1 || utcRes.Days[0].Date.Format("2006-01-02") != "2026-05-01" || utcRes.Days[0].TotalCount != 2 || utcRes.Days[0].LiveCount != 1 {
		t.Fatalf("unexpected UTC calendar summary: %+v err=%v", utcRes, err)
	}

	// Admin in Asia/Kolkata: 2026-05-01 has (total=1, live=0), 2026-05-02 has (total=1, live=1).
	istRes, err := fx.svc.GetCalendarSummary(ctx, fx.admin, session.CalendarSummaryFilter{From: from, To: to, TZ: "Asia/Kolkata"})
	if err != nil || len(istRes.Days) != 2 ||
		istRes.Days[0].Date.Format("2006-01-02") != "2026-05-01" || istRes.Days[0].TotalCount != 1 || istRes.Days[0].LiveCount != 0 ||
		istRes.Days[1].Date.Format("2006-01-02") != "2026-05-02" || istRes.Days[1].TotalCount != 1 || istRes.Days[1].LiveCount != 1 {
		t.Fatalf("unexpected IST calendar summary: %+v err=%v", istRes, err)
	}

	// Student2 is only in sg1 (not ag1): sees only 2026-05-01 total=1, live=0 even in Asia/Kolkata.
	stu2Res, err := fx.svc.GetCalendarSummary(ctx, fx.student2, session.CalendarSummaryFilter{From: from, To: to, TZ: "Asia/Kolkata"})
	if err != nil || len(stu2Res.Days) != 1 || stu2Res.Days[0].Date.Format("2006-01-02") != "2026-05-01" || stu2Res.Days[0].TotalCount != 1 || stu2Res.Days[0].LiveCount != 0 {
		t.Fatalf("unexpected student2 calendar summary: %+v err=%v", stu2Res, err)
	}

	// Peer facB (not allocated to sg1): sees only ag1 (2026-05-02 in Asia/Kolkata).
	facBRes, err := fx.svc.GetCalendarSummary(ctx, fx.facB, session.CalendarSummaryFilter{From: from, To: to, TZ: "Asia/Kolkata"})
	if err != nil || len(facBRes.Days) != 1 || facBRes.Days[0].Date.Format("2006-01-02") != "2026-05-02" || facBRes.Days[0].TotalCount != 1 || facBRes.Days[0].LiveCount != 1 {
		t.Fatalf("unexpected facB calendar summary: %+v err=%v", facBRes, err)
	}
}

func TestSubBatchSessionLockParallelLiveAndStrictTenure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	sbA1, err := fx.acSvc.CreateSubBatch(ctx, fx.ag1.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch A1: %v", err)
	}
	sbA2, err := fx.acSvc.CreateSubBatch(ctx, fx.ag1.Slug, "A2")
	if err != nil {
		t.Fatalf("CreateSubBatch A2: %v", err)
	}
	sbB1, err := fx.acSvc.CreateSubBatch(ctx, fx.ag2.Slug, "B1")
	if err != nil {
		t.Fatalf("CreateSubBatch B1: %v", err)
	}

	// Invalid audience gates: mixing SPECIAL with audiences, mismatched sub-batch group, unknown sub-batch.
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Bad Special With Audience", GroupType: session.GroupTypeSpecial,
		Audiences:       []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbA1.ID}},
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeGroupTypeMismatch)

	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Bad Mismatch SubBatch", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbB1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	missingSB := uuid.New()
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Missing SubBatch", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &missingSB}},
	})
	assertSessionErrCode(t, err, http.StatusNotFound, session.ErrCodeNotFound)

	// Parallel LIVE sub-batch sessions: A1 + A2 both succeed!
	liveA1, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Lab A1 Live", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbA1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession A1 live: %v", err)
	}
	if len(liveA1.Groups) != 1 || liveA1.Groups[0].SubBatch == nil || liveA1.Groups[0].SubBatch.ID != sbA1.ID || liveA1.Groups[0].SubBatch.Name != "A1" {
		t.Fatalf("expected SubBatch A1 on SessionDetail Groups[0], got %+v", liveA1.Groups)
	}
	liveA2, err := fx.svc.CreateSession(ctx, fx.facB, session.CreateSessionInput{
		Title: "Lab A2 Live", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbA2.ID}},
	})
	if err != nil {
		t.Fatalf("expected parallel A2 LIVE session to succeed alongside A1, got %v", err)
	}

	// Same sub-batch LIVE conflicts; whole-group LIVE conflicts while A1/A2 are LIVE.
	_, err = fx.svc.CreateSession(ctx, fx.facB, session.CreateSessionInput{
		Title: "Duplicate A1 Live", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbA1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)

	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Whole Group Conflict", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)

	// Mid-session promotion A1 -> Whole A is blocked while sibling A2 is LIVE (409 GROUP_ALREADY_LIVE).
	_, err = fx.svc.UpdateParticipants(ctx, fx.facA, liveA1.Slug, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)

	_, err = fx.svc.RemoveSessionGroup(ctx, fx.facA, liveA1.Slug, fx.ag1.ID)
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeCannotRemoveLastGroup)

	if _, err := fx.svc.EndSession(ctx, fx.facA, liveA1.Slug); err != nil {
		t.Fatalf("end liveA1: %v", err)
	}
	if _, err := fx.svc.EndSession(ctx, fx.facB, liveA2.Slug); err != nil {
		t.Fatalf("end liveA2: %v", err)
	}

	// Whole-group LIVE blocks sub-batch LIVE.
	wholeLive, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Whole Live", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession wholeLive: %v", err)
	}
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Blocked SubBatch", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbA1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)
	if _, err := fx.svc.EndSession(ctx, fx.facA, wholeLive.Slug); err != nil {
		t.Fatalf("end wholeLive: %v", err)
	}

	// Student1 placed in ag1 at T-10d with A1 at T-10d, switched to A2 at T-2d.
	now := time.Now().UTC().Truncate(time.Second)
	tMinus10 := now.AddDate(0, 0, -10)
	tMinus5 := now.AddDate(0, 0, -5)
	tMinus2 := now.AddDate(0, 0, -2)

	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student1.PersonID, fx.ag1.ID, tMinus10, &sbA1.ID); err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}
	if _, err := fx.acSvc.AssignSubBatchMemberships(ctx, fx.ag1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: fx.student1.PersonID, SubBatchID: &sbA2.ID},
	}, &tMinus2); err != nil {
		t.Fatalf("AssignSubBatchMemberships: %v", err)
	}
	// Backdate liveA1 and liveA2 to T-5d (during A1 tenure, BEFORE A2 switch at T-2d!).
	if _, err := fx.pool.Exec(ctx,
		`UPDATE teaching_sessions SET started_at = $1, created_at = $1, ended_at = $2 WHERE id = ANY($3::uuid[])`,
		tMinus5, tMinus5.Add(time.Hour), []uuid.UUID{liveA1.ID, liveA2.ID},
	); err != nil {
		t.Fatalf("backdate liveA1/liveA2: %v", err)
	}

	// Student1 sees liveA1 & wholeLive (2 sessions) and is EXCLUDED from pre-switch liveA2 across List, Get, Calendar, and WorkspaceSummary!
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.student1, liveA2.Slug); err == nil {
		t.Fatalf("expected 403 on pre-switch A2 session detail")
	} else {
		assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)
	}
	if gotA1, gErr := fx.svc.GetSessionBySlug(ctx, fx.student1, liveA1.Slug); gErr != nil || len(gotA1.Groups) != 1 || gotA1.Groups[0].SubBatch == nil || gotA1.Groups[0].SubBatch.ID != sbA1.ID {
		t.Fatalf("expected student1 to see liveA1 with SubBatch A1, got %+v err=%v", gotA1, gErr)
	}
	wsSum, err := fx.acSvc.GetWorkspaceSummary(ctx, fx.student1)
	if err != nil {
		t.Fatalf("GetWorkspaceSummary: %v", err)
	}
	if wsSum.SessionCount != 2 {
		t.Fatalf("expected student1 workspace summary session_count=2 (excluding pre-switch A2), got %d", wsSum.SessionCount)
	}
}

func TestListSessionsSearchMatchesGroupNameAndOptionalContent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	// Place student1 only in ag1 and special group sg1 (NOT ag2 or sg2).
	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student1.PersonID, fx.ag1.ID, time.Now().UTC().AddDate(0, 0, -1), nil); err != nil {
		t.Fatalf("place student1 in ag1: %v", err)
	}
	if _, err := fx.acSvc.AddSpecialGroupMembers(ctx, fx.sg1.Slug, []uuid.UUID{fx.student1.PersonID}); err != nil {
		t.Fatalf("add student1 to sg1: %v", err)
	}
	if _, err := fx.acSvc.MapSubjectToGroups(ctx, fx.subCS101.ID, []uuid.UUID{fx.ag1.ID, fx.ag2.ID}); err != nil {
		t.Fatalf("map subject: %v", err)
	}

	sAcad1, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Morning Briefing", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID, Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("create sAcad1: %v", err)
	}
	sAcad2, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Other Cohort Lecture", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID, Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag2.ID}},
	})
	if err != nil {
		t.Fatalf("create sAcad2: %v", err)
	}
	sSpec1, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Club Session", GroupType: session.GroupTypeSpecial, SubjectID: &fx.subCS101.ID, SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("create sSpec1: %v", err)
	}
	if _, err := fx.svc.CreateTextBlock(ctx, fx.facA, sAcad1.Slug, "Deep Dive Quantum NotesXYZ"); err != nil {
		t.Fatalf("CreateTextBlock: %v", err)
	}

	// Searching by academic_groups.search_text matches sAcad1 for ADMIN and student1.
	qAG1 := "SOE 2026 A"
	adminAG1, err := fx.svc.ListSessions(ctx, fx.admin, session.ListSessionsFilter{Query: qAG1})
	if err != nil || adminAG1.TotalCount != 1 || adminAG1.Items[0].ID != sAcad1.ID {
		t.Fatalf("expected ADMIN search %q to match sAcad1, got %+v err=%v", qAG1, adminAG1, err)
	}
	stuAG1, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{Query: qAG1})
	if err != nil || stuAG1.TotalCount != 1 || stuAG1.Items[0].ID != sAcad1.ID {
		t.Fatalf("expected STUDENT search %q to match own cohort sAcad1, got %+v err=%v", qAG1, stuAG1, err)
	}

	// Searching by un-enrolled cohort ag2 returns sAcad2 for ADMIN, 0 for student1 (scoping preserved!).
	adminAG2, err := fx.svc.ListSessions(ctx, fx.admin, session.ListSessionsFilter{Query: "SOE 2026 B"})
	if err != nil || adminAG2.TotalCount != 1 || adminAG2.Items[0].ID != sAcad2.ID {
		t.Fatalf("expected ADMIN search %q to match sAcad2, got %+v err=%v", "SOE 2026 B", adminAG2, err)
	}
	stuAG2, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{Query: "SOE 2026 B"})
	if err != nil || stuAG2.TotalCount != 0 {
		t.Fatalf("expected STUDENT search for un-enrolled cohort %q to return 0, got %+v err=%v", "SOE 2026 B", stuAG2, err)
	}

	// Searching by special_groups.name matches sSpec1.
	stuSG1, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{Query: fx.sg1.Name})
	if err != nil || stuSG1.TotalCount != 1 || stuSG1.Items[0].ID != sSpec1.ID {
		t.Fatalf("expected STUDENT search by special group name %q to match sSpec1, got %+v err=%v", fx.sg1.Name, stuSG1, err)
	}

	// Optional include_content=true matches text block content; false omits it.
	noContent, err := fx.svc.ListSessions(ctx, fx.admin, session.ListSessionsFilter{Query: "Quantum NotesXYZ", IncludeContent: false})
	if err != nil || noContent.TotalCount != 0 {
		t.Fatalf("expected IncludeContent=false not to match text block body, got %+v err=%v", noContent, err)
	}
	withContent, err := fx.svc.ListSessions(ctx, fx.admin, session.ListSessionsFilter{Query: "Quantum NotesXYZ", IncludeContent: true})
	if err != nil || withContent.TotalCount != 1 || withContent.Items[0].ID != sAcad1.ID {
		t.Fatalf("expected IncludeContent=true to match text block body, got %+v err=%v", withContent, err)
	}
}

func TestAbsorbedMismatchedSubBatchRejectedWith400(t *testing.T) {
	t.Parallel()
	fx := setupSessionFixture(t)
	ctx := t.Context()

	sbB1, err := fx.acSvc.CreateSubBatch(ctx, fx.ag2.Slug, "B1")
	if err != nil {
		t.Fatalf("CreateSubBatch B1: %v", err)
	}
	sbID := sbB1.ID
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Bad Absorbed SubBatch",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: nil},
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbID},
		},
	})
	if err == nil {
		t.Fatal("expected 400 when mismatched sub-batch is paired with Whole A")
	}
	if apiErr, ok := session.AsError(err); !ok || apiErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 bad request on CreateSession, got %v", err)
	}

	validSess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Valid Session",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: nil}},
	})
	if err != nil {
		t.Fatalf("CreateSession valid: %v", err)
	}
	_, err = fx.svc.UpdateParticipants(ctx, fx.facA, validSess.Slug, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: nil},
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sbID},
		},
	})
	if err == nil {
		t.Fatal("expected 400 when mismatched sub-batch is paired with Whole A on UpdateParticipants")
	}
	if apiErr, ok := session.AsError(err); !ok || apiErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 bad request on UpdateParticipants, got %v", err)
	}
}
