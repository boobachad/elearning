package session_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/session"
)

type algebraSubBatches struct {
	a1 academic.AcademicSubBatch
	a2 academic.AcademicSubBatch
	a3 academic.AcademicSubBatch
	b1 academic.AcademicSubBatch
	b2 academic.AcademicSubBatch
}

func seedAlgebraSubBatches(t *testing.T, ctx context.Context, fx sessionFixture) algebraSubBatches {
	t.Helper()
	mk := func(slug, name string) academic.AcademicSubBatch {
		sb, err := fx.acSvc.CreateSubBatch(ctx, slug, name)
		if err != nil {
			t.Fatalf("CreateSubBatch(%s, %s): %v", slug, name, err)
		}
		return sb
	}
	return algebraSubBatches{
		a1: mk(fx.ag1.Slug, "A1"),
		a2: mk(fx.ag1.Slug, "A2"),
		a3: mk(fx.ag1.Slug, "A3"),
		b1: mk(fx.ag2.Slug, "B1"),
		b2: mk(fx.ag2.Slug, "B2"),
	}
}

func TestAudienceAlgebraMatrix(t *testing.T) {
	t.Parallel()

	type probe struct {
		name           string
		audiences      func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput
		expectConflict bool
	}
	type scenario struct {
		name   string
		live   func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput
		probes []probe
	}

	whole := func(agID uuid.UUID) session.AcademicAudienceInput {
		return session.AcademicAudienceInput{AcademicGroupID: agID}
	}
	sub := func(agID, sbID uuid.UUID) session.AcademicAudienceInput {
		id := sbID
		return session.AcademicAudienceInput{AcademicGroupID: agID, SubBatchID: &id}
	}

	scenarios := []scenario{
		{
			name: "whole_class_conflicts_with_whole_and_sub_batches",
			live: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
				return []session.AcademicAudienceInput{whole(fx.ag1.ID)}
			},
			probes: []probe{
				{
					name: "whole_A_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "A1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "A2_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a2.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_B_allowed",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag2.ID)}
					},
					expectConflict: false,
				},
			},
		},
		{
			name: "parallel_labs_A1_and_A2_succeed",
			live: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
				return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID)}
			},
			probes: []probe{
				{
					name: "A2_allowed",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a2.ID)}
					},
					expectConflict: false,
				},
				{
					name: "A1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_A_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag1.ID)}
					},
					expectConflict: true,
				},
			},
		},
		{
			name: "cross_division_merge_A1_B1",
			live: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
				return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID), sub(fx.ag2.ID, sb.b1.ID)}
			},
			probes: []probe{
				{
					name: "A2_B2_allowed",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a2.ID), sub(fx.ag2.ID, sb.b2.ID)}
					},
					expectConflict: false,
				},
				{
					name: "A1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "B1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag2.ID, sb.b1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_A_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_B_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag2.ID)}
					},
					expectConflict: true,
				},
			},
		},
		{
			name: "mixed_granularity_whole_A_plus_B1",
			live: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
				return []session.AcademicAudienceInput{whole(fx.ag1.ID), sub(fx.ag2.ID, sb.b1.ID)}
			},
			probes: []probe{
				{
					name: "B2_allowed",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag2.ID, sb.b2.ID)}
					},
					expectConflict: false,
				},
				{
					name: "A1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "A2_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a2.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_A_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "B1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag2.ID, sb.b1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_B_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag2.ID)}
					},
					expectConflict: true,
				},
			},
		},
		{
			name: "three_sub_batches_A1_A2_live_vs_A3",
			live: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
				return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID), sub(fx.ag1.ID, sb.a2.ID)}
			},
			probes: []probe{
				{
					name: "A3_allowed",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a3.ID)}
					},
					expectConflict: false,
				},
				{
					name: "A1_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a1.ID)}
					},
					expectConflict: true,
				},
				{
					name: "A2_conflicts",
					audiences: func(fx sessionFixture, sb algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{sub(fx.ag1.ID, sb.a2.ID)}
					},
					expectConflict: true,
				},
				{
					name: "whole_A_conflicts",
					audiences: func(fx sessionFixture, _ algebraSubBatches) []session.AcademicAudienceInput {
						return []session.AcademicAudienceInput{whole(fx.ag1.ID)}
					},
					expectConflict: true,
				},
			},
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			fx := setupSessionFixture(t)
			sb := seedAlgebraSubBatches(t, ctx, fx)

			liveSess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
				Title:     "Primary Live",
				GroupType: session.GroupTypeAcademic,
				SubjectID: &fx.subCS101.ID,
				Audiences: sc.live(fx, sb),
			})
			if err != nil {
				t.Fatalf("start primary live session: %v", err)
			}
			defer func() {
				_, _ = fx.svc.EndSession(ctx, fx.facA, liveSess.AnchorID)
			}()

			for _, p := range sc.probes {
				t.Run(p.name, func(t *testing.T) {
					s, err := fx.svc.CreateSession(ctx, fx.facB, session.CreateSessionInput{
						Title:     "Probe " + p.name,
						GroupType: session.GroupTypeAcademic,
						SubjectID: &fx.subCS101.ID,
						Audiences: p.audiences(fx, sb),
					})
					if p.expectConflict {
						assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)
						return
					}
					if err != nil {
						t.Fatalf("expected probe %s to succeed, got %v", p.name, err)
					}
					if _, endErr := fx.svc.EndSession(ctx, fx.facB, s.AnchorID); endErr != nil {
						t.Fatalf("end probe session %s: %v", p.name, endErr)
					}
				})
			}
		})
	}
}

func TestAudienceCanonicalAbsorption(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)
	sb := seedAlgebraSubBatches(t, ctx, fx)

	// Create with [Whole A, A1, A2] -> absorbed into a single [Whole A] row.
	sess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Absorbed Create",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a2.ID},
			{AcademicGroupID: fx.ag1.ID},
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
		},
	})
	if err != nil {
		t.Fatalf("CreateSession absorbed: %v", err)
	}
	if len(sess.Groups) != 1 || sess.Groups[0].ID != fx.ag1.ID || sess.Groups[0].SubBatch != nil {
		t.Fatalf("expected single absorbed Whole A group, got %+v", sess.Groups)
	}
	var rowCount int
	if err := fx.pool.QueryRow(ctx, `SELECT count(*) FROM session_groups WHERE session_id = $1`, sess.ID).Scan(&rowCount); err != nil {
		t.Fatalf("count session_groups after create: %v", err)
	}
	if rowCount != 1 {
		t.Fatalf("expected 1 session_groups row after absorption, got %d", rowCount)
	}

	// UpdateParticipants with [Whole A, A1, B1, B1] -> absorbed & deduplicated to [Whole A, B1].
	updated, err := fx.svc.UpdateParticipants(ctx, fx.facA, sess.AnchorID, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
			{AcademicGroupID: fx.ag1.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
		},
	})
	if err != nil {
		t.Fatalf("UpdateParticipants absorbed: %v", err)
	}
	if len(updated.Groups) != 2 {
		t.Fatalf("expected 2 normalized groups [Whole A, B1], got %+v", updated.Groups)
	}
	if err := fx.pool.QueryRow(ctx, `SELECT count(*) FROM session_groups WHERE session_id = $1`, sess.ID).Scan(&rowCount); err != nil {
		t.Fatalf("count session_groups after update: %v", err)
	}
	if rowCount != 2 {
		t.Fatalf("expected 2 session_groups rows after update absorption, got %d", rowCount)
	}
}

func TestMidSessionPromotionAndCrossCohortMismatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := setupSessionFixture(t)
	sb := seedAlgebraSubBatches(t, ctx, fx)

	// Cross-cohort sub-batch mismatch (ag1 paired with B1) rejected on CreateSession.
	_, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Cross Cohort Bad",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.b1.ID},
		},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	// Start A1 and A2 in parallel.
	sA1, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Lab A1",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID}},
	})
	if err != nil {
		t.Fatalf("start A1: %v", err)
	}
	sA2, err := fx.svc.CreateSession(ctx, fx.facB, session.CreateSessionInput{
		Title:     "Lab A2",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a2.ID}},
	})
	if err != nil {
		t.Fatalf("start A2: %v", err)
	}

	// Cross-cohort sub-batch mismatch rejected on UpdateParticipants.
	_, err = fx.svc.UpdateParticipants(ctx, fx.facA, sA1.AnchorID, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.b1.ID},
		},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	// Mid-session promotion A1 -> Whole A blocked while A2 is LIVE.
	_, err = fx.svc.UpdateParticipants(ctx, fx.facA, sA1.AnchorID, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)

	// Once A2 ends, promoting A1 -> Whole A succeeds.
	if _, err := fx.svc.EndSession(ctx, fx.facB, sA2.AnchorID); err != nil {
		t.Fatalf("end A2: %v", err)
	}
	promoted, err := fx.svc.UpdateParticipants(ctx, fx.facA, sA1.AnchorID, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("promote A1 -> Whole A after A2 ended: %v", err)
	}
	if len(promoted.Groups) != 1 || promoted.Groups[0].ID != fx.ag1.ID || promoted.Groups[0].SubBatch != nil {
		t.Fatalf("expected promoted session to cover Whole A, got %+v", promoted.Groups)
	}
}

func TestMultiAudienceVisibilityAndMultiSubBatchRemoval(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupSessionFixture(t)
	sb := seedAlgebraSubBatches(t, ctx, fx)

	// Place student1 in ag1/A1, student2 in ag2/B1; allocate guest to ag2 only.
	placedAt := fx.ag1.EffectiveFrom.Add(24 * 60 * 60 * 1e9)
	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student1.PersonID, fx.ag1.ID, placedAt, &sb.a1.ID); err != nil {
		t.Fatalf("place student1 in ag1/A1: %v", err)
	}
	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.student2.PersonID, fx.ag2.ID, placedAt, &sb.b1.ID); err != nil {
		t.Fatalf("place student2 in ag2/B1: %v", err)
	}
	if _, err := fx.acSvc.BulkAssignInstructors(ctx, []uuid.UUID{fx.ag2.ID}, []uuid.UUID{fx.guest.PersonID}); err != nil {
		t.Fatalf("allocate guest to ag2: %v", err)
	}

	// Cross-division merge session: A1 + B1.
	crossSess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Cross Division A1+B1",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
		},
	})
	if err != nil {
		t.Fatalf("create crossSess: %v", err)
	}

	// Verify STUDENT (student1 in A1, student2 in B1), GUEST_INSTRUCTOR (allocated to ag2), and FACULTY see crossSess in list & calendar;
	// owner & eligible students can read GetSessionBySlug while peer instructors hit No-Peeping (403).
	for _, viewer := range []struct {
		name        string
		p           auth.SessionPrincipal
		canReadBody bool
	}{
		{"owner_facA", fx.facA, true},
		{"student1_A1", fx.student1, true},
		{"student2_B1", fx.student2, true},
		{"guest_ag2", fx.guest, false},
		{"faculty_B", fx.facB, false},
	} {
		listRes, lErr := fx.svc.ListSessions(ctx, viewer.p, session.ListSessionsFilter{})
		if lErr != nil || listRes.TotalCount != 1 || listRes.Items[0].ID != crossSess.ID {
			t.Fatalf("%s ListSessions crossSess: total=%d err=%v", viewer.name, listRes.TotalCount, lErr)
		}
		_, gErr := fx.svc.GetSessionBySlug(ctx, viewer.p, crossSess.AnchorID)
		if viewer.canReadBody {
			if gErr != nil {
				t.Fatalf("%s GetSessionBySlug crossSess: %v", viewer.name, gErr)
			}
		} else {
			assertSessionErrCode(t, gErr, http.StatusForbidden, session.ErrCodeForbidden)
		}
		calRes, cErr := fx.svc.GetCalendarSummary(ctx, viewer.p, session.CalendarSummaryFilter{
			From: crossSess.StartedAt.AddDate(0, 0, -1),
			To:   crossSess.StartedAt.AddDate(0, 0, 1),
		})
		if cErr != nil || len(calRes.Days) == 0 {
			t.Fatalf("%s GetCalendarSummary crossSess: days=%+v err=%v", viewer.name, calRes.Days, cErr)
		}
	}

	if _, err := fx.svc.EndSession(ctx, fx.facA, crossSess.AnchorID); err != nil {
		t.Fatalf("end crossSess: %v", err)
	}

	// Mixed granularity session: Whole A + B1. Both student1 (ag1/A1) and student2 (ag2/B1) + guest (ag2) see it.
	mixedSess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Mixed WholeA+B1",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
		},
	})
	if err != nil {
		t.Fatalf("create mixedSess: %v", err)
	}
	for _, viewer := range []auth.SessionPrincipal{fx.facA, fx.student1, fx.student2} {
		if _, gErr := fx.svc.GetSessionBySlug(ctx, viewer, mixedSess.AnchorID); gErr != nil {
			t.Fatalf("viewer %s GetSessionBySlug mixedSess: %v", viewer.ActiveRole, gErr)
		}
	}
	for _, peer := range []auth.SessionPrincipal{fx.guest, fx.facB} {
		listRes, lErr := fx.svc.ListSessions(ctx, peer, session.ListSessionsFilter{})
		if lErr != nil || listRes.TotalCount != 2 {
			t.Fatalf("peer %s ListSessions mixedSess: total=%d err=%v", peer.ActiveRole, listRes.TotalCount, lErr)
		}
	}
	if _, err := fx.svc.EndSession(ctx, fx.facA, mixedSess.AnchorID); err != nil {
		t.Fatalf("end mixedSess: %v", err)
	}

	// RemoveSessionGroup with multiple sub-batch rows on the same academic group (A1 + A2 on ag1):
	// 1) When ag1 is the ONLY academic group (despite 2 session_groups rows), removal must fail with 400 CANNOT_REMOVE_LAST_GROUP.
	multiSubSess, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Multi SubBatch A1+A2",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a2.ID},
		},
	})
	if err != nil {
		t.Fatalf("create multiSubSess: %v", err)
	}
	_, err = fx.svc.RemoveSessionGroup(ctx, fx.facA, multiSubSess.AnchorID, fx.ag1.ID)
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeCannotRemoveLastGroup)

	// 2) Add ag2/B1 via UpdateParticipants, then remove ag1 -> deletes BOTH A1 and A2 rows leaving only ag2/B1.
	if _, err := fx.svc.UpdateParticipants(ctx, fx.facA, multiSubSess.AnchorID, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a2.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
		},
	}); err != nil {
		t.Fatalf("add ag2/B1 to multiSubSess: %v", err)
	}
	afterRem, err := fx.svc.RemoveSessionGroup(ctx, fx.facA, multiSubSess.AnchorID, fx.ag1.ID)
	if err != nil {
		t.Fatalf("RemoveSessionGroup ag1 from multiSubSess: %v", err)
	}
	if len(afterRem.Groups) != 1 || afterRem.Groups[0].ID != fx.ag2.ID || afterRem.Groups[0].SubBatch == nil || afterRem.Groups[0].SubBatch.ID != sb.b1.ID {
		t.Fatalf("expected only ag2/B1 remaining after removing ag1, got %+v", afterRem.Groups)
	}
}

func TestSpecialGroupLiveConflictAndCrossCohortSubBatchPrecedence(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupSessionFixture(t)
	sb := seedAlgebraSubBatches(t, ctx, fx)

	// 1. Live SPECIAL session on sg1 blocks both CreateSession and UpdateParticipants with 409 GROUP_ALREADY_LIVE.
	sg2, err := fx.acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Robotics Guild",
		EffectiveFrom: time.Now().UTC().AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup sg2: %v", err)
	}
	if _, err := fx.acSvc.AddSpecialGroupInstructors(ctx, sg2.Slug, []uuid.UUID{fx.facA.PersonID}); err != nil {
		t.Fatalf("AddSpecialGroupInstructors sg2: %v", err)
	}

	liveSG1, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:           "SG1 Live",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("create liveSG1: %v", err)
	}
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:           "SG1 Duplicate Live",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)

	liveSG2, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:           "SG2 Live",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{sg2.ID},
	})
	if err != nil {
		t.Fatalf("create liveSG2: %v", err)
	}
	_, err = fx.svc.UpdateParticipants(ctx, fx.facA, liveSG2.AnchorID, session.UpdateParticipantsInput{
		SpecialGroupIDs: []uuid.UUID{sg2.ID, fx.sg1.ID},
	})
	assertSessionErrCode(t, err, http.StatusConflict, session.ErrCodeGroupAlreadyLive)

	if _, err := fx.svc.EndSession(ctx, fx.facA, liveSG1.AnchorID); err != nil {
		t.Fatalf("end liveSG1: %v", err)
	}
	if _, err := fx.svc.EndSession(ctx, fx.facA, liveSG2.AnchorID); err != nil {
		t.Fatalf("end liveSG2: %v", err)
	}

	// 2. While Whole ag1 is LIVE, [Whole ag1, (ag1, B1-from-ag2)] must return 400 SUB_BATCH_GROUP_MISMATCH (NOT 409 GROUP_ALREADY_LIVE).
	liveWholeA, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Whole A Live",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: nil},
		},
	})
	if err != nil {
		t.Fatalf("create liveWholeA: %v", err)
	}
	_, err = fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Whole A + Foreign SubBatch B1",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: nil},
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.b1.ID},
		},
	})
	assertSessionErrCode(t, err, http.StatusBadRequest, session.ErrCodeBadRequest)

	if _, err := fx.svc.EndSession(ctx, fx.facA, liveWholeA.AnchorID); err != nil {
		t.Fatalf("end liveWholeA: %v", err)
	}
}
