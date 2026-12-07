package session_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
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

func strPtr(s string) *string { return &s }

func setupSessionFixture(t *testing.T) sessionFixture {
	t.Helper()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := session.NewService(pool, nil, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	acSvc := academic.NewService(pool, time.UTC)

	mkPerson := func(name, email string, role auth.Role, affil string) auth.SessionPrincipal {
		in := person.CreatePersonInput{Name: name, Email: email, Roles: []auth.Role{role}}
		switch role {
		case auth.RoleStudent:
			in.EnrollmentNumber = &affil
		case auth.RoleFaculty, auth.RoleGuestInstructor:
			in.EmployeeID = &affil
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
		Tiers:         map[string]*string{"college": strPtr("SOE"), "batch": strPtr("2026"), "division": strPtr("A")},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": strPtr("SOE"), "batch": strPtr("2026"), "division": strPtr("B")},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}
	closedTo := today.AddDate(0, 0, -2)
	agClosed, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": strPtr("SOE"), "batch": strPtr("2025"), "division": strPtr("Z")},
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
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID}, SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeGroupTypeMismatch)

	// Gate 3: OPEN group required.
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Closed Group", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		AcademicGroupIDs: []uuid.UUID{fx.agClosed.ID},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeGroupNotOpen)

	// Gate 4a: ACADEMIC requires subject_id.
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "No Subject", GroupType: session.GroupTypeAcademic,
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeSubjectRequired)

	// Gate 4b: subject_id must be mapped to EVERY participating academic group (subUnmap is on ag1 only, not ag2).
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Partial Mapping", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subUnmap.ID,
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID, fx.ag2.ID},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeSubjectNotMapped)

	// Gate 6a: GUEST_INSTRUCTOR requires explicit active allocation for EVERY group.
	if _, err := fx.acSvc.BulkAssignInstructors(ctx, []uuid.UUID{fx.ag1.ID}, []uuid.UUID{fx.guest.PersonID}); err != nil {
		t.Fatalf("assign guest to ag1: %v", err)
	}
	_, err = fx.svc.CreateSession(ctx, fx.guest, session.CreateSessionInput{
		Title: "Guest Unallocated AG2", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID, fx.ag2.ID},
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
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID, fx.ag2.ID},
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
		AcademicGroupIDs: []uuid.UUID{fx.ag2.ID},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)
}

func TestLifecycle24hLockParticipantsTextBlocksAndSections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)

	sess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Algorithms 101", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID, fx.ag2.ID},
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

	_, err = fx.svc.UpdateParticipants(ctx, fx.admin, sess.Slug, session.UpdateParticipantsInput{AcademicGroupIDs: []uuid.UUID{fx.ag1.ID, fx.ag2.ID}})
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
		AcademicGroupIDs: []uuid.UUID{fx.ag2.ID},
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
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID},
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
	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student1.PersonID, fx.ag1.ID, tMinus5); err != nil {
		t.Fatalf("initial placement ag1: %v", err)
	}
	if _, err := fx.acSvc.TransitionPlacement(ctx, fx.student1.PersonID, fx.ag2.ID, tMinus2); err != nil {
		t.Fatalf("transition placement ag2: %v", err)
	}

	// Create session S_after in ag1 at now() (> T-2d ended_at!).
	sAfter, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title: "Post-Transfer Lecture", GroupType: session.GroupTypeAcademic, SubjectID: &fx.subCS101.ID,
		AcademicGroupIDs: []uuid.UUID{fx.ag1.ID},
	})
	if err != nil {
		t.Fatalf("create sAfter: %v", err)
	}

	// Student1 sees sBefore (retroactive + historical tenure retained) but NOT sAfter (created after ended_at).
	stuList, err := fx.svc.ListSessions(ctx, fx.student1, session.ListSessionsFilter{})
	if err != nil {
		t.Fatalf("ListSessions student1: %v", err)
	}
	if len(stuList) != 1 || stuList[0].ID != sBefore.ID {
		t.Fatalf("expected only sBefore for student1, got %+v", stuList)
	}
	if _, err := fx.svc.GetSessionBySlug(ctx, fx.student1, sBefore.Slug); err != nil {
		t.Fatalf("GetSessionBySlug sBefore for student1: %v", err)
	}
	_, err = fx.svc.GetSessionBySlug(ctx, fx.student1, sAfter.Slug)
	assertSessionErrCode(t, err, http.StatusForbidden, session.ErrCodeForbidden)

	// No Peeping: peer Faculty B sees sAfter in ListSessions metadata, but gets 403 on GetSessionBySlug!
	facBList, err := fx.svc.ListSessions(ctx, fx.facB, session.ListSessionsFilter{})
	if err != nil || len(facBList) != 2 {
		t.Fatalf("expected 2 metadata sessions for peer facB, got len=%d err=%v", len(facBList), err)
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
