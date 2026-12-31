package session_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/session"
)

const pgCodeDeadlockDetect = pgutil.ErrCodeDeadlockDetected

func TestSessionLockOrderingNoDeadlocks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupSessionFixture(t)
	sb := seedAlgebraSubBatches(t, ctx, fx)

	// Start two live sessions on disjoint sub-batches (A1 and B1).
	s1, err := fx.svc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Concurrent S1",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
		},
	})
	if err != nil {
		t.Fatalf("create s1: %v", err)
	}
	s2, err := fx.svc.CreateSession(ctx, fx.facB, session.CreateSessionInput{
		Title:     "Concurrent S2",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
		},
	})
	if err != nil {
		t.Fatalf("create s2: %v", err)
	}

	const iterations = 15
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		deadlocks  []error
		unexpected []error
	)

	recordErr := func(op string, err error) {
		if err == nil {
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgCodeDeadlockDetect {
			mu.Lock()
			deadlocks = append(deadlocks, err)
			mu.Unlock()
			return
		}
		if sErr, ok := session.AsError(err); ok {
			switch sErr.Code {
			case session.ErrCodeGroupAlreadyLive,
				session.ErrCodeConflict,
				session.ErrCodeNotFound,
				session.ErrCodeCannotRemoveLastGroup:
				return
			}
		}
		mu.Lock()
		unexpected = append(unexpected, errors.New(op+": "+err.Error()))
		mu.Unlock()
	}

	// Goroutine 1: repeatedly updates s1 with [ag1/A1, ag2/B2] and back to [ag1/A1].
	wg.Go(func() {
		for i := range iterations {
			aud := []session.AcademicAudienceInput{
				{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
				{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b2.ID},
			}
			if i%2 == 1 {
				aud = []session.AcademicAudienceInput{
					{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a1.ID},
				}
			}
			_, uErr := fx.svc.UpdateParticipants(ctx, fx.facA, s1.AnchorID, session.UpdateParticipantsInput{
				Audiences: aud,
			})
			recordErr("update_s1", uErr)
		}
	})

	// Goroutine 2: repeatedly updates s2 in opposing group order [ag2/B1, ag1/A2] and back to [ag2/B1].
	wg.Go(func() {
		for i := range iterations {
			aud := []session.AcademicAudienceInput{
				{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
				{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a2.ID},
			}
			if i%2 == 1 {
				aud = []session.AcademicAudienceInput{
					{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b1.ID},
				}
			}
			_, uErr := fx.svc.UpdateParticipants(ctx, fx.facB, s2.AnchorID, session.UpdateParticipantsInput{
				Audiences: aud,
			})
			recordErr("update_s2", uErr)
		}
	})

	// Goroutine 3: concurrently removes ag2 from s1 and ag1 from s2 alongside UpdateParticipants.
	wg.Go(func() {
		for range iterations {
			_, r1Err := fx.svc.RemoveSessionGroup(ctx, fx.facA, s1.AnchorID, fx.ag2.ID)
			recordErr("remove_s1_ag2", r1Err)
			_, r2Err := fx.svc.RemoveSessionGroup(ctx, fx.facB, s2.AnchorID, fx.ag1.ID)
			recordErr("remove_s2_ag1", r2Err)
		}
	})

	// Goroutine 4: concurrently attempts CreateSession on overlapping/disjoint cohorts [ag2/B2, ag1/A3] and ends on success.
	wg.Go(func() {
		for i := range iterations {
			aud := []session.AcademicAudienceInput{
				{AcademicGroupID: fx.ag2.ID, SubBatchID: &sb.b2.ID},
				{AcademicGroupID: fx.ag1.ID, SubBatchID: &sb.a3.ID},
			}
			if i%2 == 1 {
				aud = []session.AcademicAudienceInput{
					{AcademicGroupID: fx.ag1.ID},
				}
			}
			created, cErr := fx.svc.CreateSession(ctx, fx.admin, session.CreateSessionInput{
				Title:     "Concurrent Probe",
				GroupType: session.GroupTypeAcademic,
				SubjectID: &fx.subCS101.ID,
				Audiences: aud,
			})
			if cErr != nil {
				recordErr("create_probe", cErr)
				continue
			}
			if _, endErr := fx.svc.EndSession(ctx, fx.admin, created.AnchorID); endErr != nil {
				recordErr("end_probe", endErr)
			}
		}
	})

	wg.Wait()

	if len(deadlocks) > 0 {
		t.Fatalf("detected %d PostgreSQL deadlock(s) (40P01): %v", len(deadlocks), deadlocks)
	}
	if len(unexpected) > 0 {
		t.Fatalf("detected %d unexpected concurrent error(s): %v", len(unexpected), unexpected)
	}

	got1, err := fx.svc.GetSessionByID(ctx, fx.facA, s1.ID)
	if err != nil || len(got1.Groups) == 0 {
		t.Fatalf("expected valid s1 after concurrency test, got %+v err=%v", got1, err)
	}
	got2, err := fx.svc.GetSessionByID(ctx, fx.facB, s2.ID)
	if err != nil || len(got2.Groups) == 0 {
		t.Fatalf("expected valid s2 after concurrency test, got %+v err=%v", got2, err)
	}
}

func TestSpecialGroupLockOrderingNoDeadlocks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupSessionFixture(t)

	// Start an ended special-group session and a live special-group session so opposing UpdateParticipants + RemoveSessionGroup contend on Tier 1/2/3.
	sLive, err := fx.svc.CreateSession(ctx, fx.admin, session.CreateSessionInput{
		Title:           "Special Live",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("create special live: %v", err)
	}
	sEnded, err := fx.svc.CreateSession(ctx, fx.admin, session.CreateSessionInput{
		Title:           "Special Ended",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg2.ID},
	})
	if err != nil {
		t.Fatalf("create special ended: %v", err)
	}
	if _, err := fx.svc.EndSession(ctx, fx.admin, sEnded.AnchorID); err != nil {
		t.Fatalf("end special session: %v", err)
	}

	const iterations = 15
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		deadlocks  []error
		unexpected []error
	)

	recordErr := func(op string, err error) {
		if err == nil {
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgCodeDeadlockDetect {
			mu.Lock()
			deadlocks = append(deadlocks, err)
			mu.Unlock()
			return
		}
		if sErr, ok := session.AsError(err); ok {
			switch sErr.Code {
			case session.ErrCodeGroupAlreadyLive,
				session.ErrCodeConflict,
				session.ErrCodeNotFound,
				session.ErrCodeCannotRemoveLastGroup:
				return
			}
		}
		mu.Lock()
		unexpected = append(unexpected, errors.New(op+": "+err.Error()))
		mu.Unlock()
	}

	wg.Go(func() {
		for i := range iterations {
			ids := []uuid.UUID{fx.sg1.ID, fx.sg2.ID}
			if i%2 == 1 {
				ids = []uuid.UUID{fx.sg1.ID}
			}
			_, uErr := fx.svc.UpdateParticipants(ctx, fx.admin, sLive.AnchorID, session.UpdateParticipantsInput{
				SpecialGroupIDs: ids,
			})
			recordErr("update_special_live", uErr)
		}
	})

	wg.Go(func() {
		for i := range iterations {
			ids := []uuid.UUID{fx.sg2.ID, fx.sg1.ID}
			if i%2 == 1 {
				ids = []uuid.UUID{fx.sg2.ID}
			}
			_, uErr := fx.svc.UpdateParticipants(ctx, fx.admin, sEnded.AnchorID, session.UpdateParticipantsInput{
				SpecialGroupIDs: ids,
			})
			recordErr("update_special_ended", uErr)
		}
	})

	wg.Go(func() {
		for range iterations {
			_, rErr := fx.svc.RemoveSessionGroup(ctx, fx.admin, sLive.AnchorID, fx.sg2.ID)
			recordErr("remove_special_sg2", rErr)
			_, r2Err := fx.svc.RemoveSessionGroup(ctx, fx.admin, sEnded.AnchorID, fx.sg1.ID)
			recordErr("remove_special_sg1", r2Err)
		}
	})

	wg.Wait()

	if len(deadlocks) > 0 {
		t.Fatalf("detected %d special-group deadlock(s) (40P01): %v", len(deadlocks), deadlocks)
	}
	if len(unexpected) > 0 {
		t.Fatalf("detected %d unexpected special-group error(s): %v", len(unexpected), unexpected)
	}
}
