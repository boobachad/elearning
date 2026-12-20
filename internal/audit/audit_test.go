package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/db/pgtest"
)

func TestRecorderRecordListFiltersAndAppendOnlyTrigger(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()

	actorID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO persons (id, name, email, account_status)
		VALUES ($1, 'Audit Admin', 'audit-admin@inst.edu', 'ACTIVE')
	`, actorID); err != nil {
		t.Fatalf("seed actor person: %v", err)
	}

	rec := audit.NewRecorder(pool)

	item1, err := rec.Record(ctx, audit.Entry{
		ActorID:         &actorID,
		ActorName:       "Audit Admin",
		ActorEmail:      "audit-admin@inst.edu",
		ActorActiveRole: "ADMIN",
		Operation:       "auth.login",
		TargetType:      "person_session",
		TargetID:        uuid.NewString(),
		Outcome:         audit.OutcomeSuccess,
		Metadata: map[string]any{
			"password":     "super-secret-password",
			"token":        "raw-session-token",
			"credential":   "google-id-jwt",
			"new_password": "new-secret-pass",
			"callback_url": "https://inst.edu/cb?token=secret-qs&code=123",
			"details":      map[string]any{"authorization": "Bearer xyz", "safe": "ok"},
			"force":        false,
		},
		RequestID: "req-audit-1",
	})
	if err != nil {
		t.Fatalf("record item1: %v", err)
	}

	if item1.Metadata["password"] != audit.RedactedValue ||
		item1.Metadata["token"] != audit.RedactedValue ||
		item1.Metadata["credential"] != audit.RedactedValue ||
		item1.Metadata["new_password"] != audit.RedactedValue {
		t.Fatalf("expected sensitive metadata keys to be redacted, got %#v", item1.Metadata)
	}
	if item1.Metadata["callback_url"] != "https://inst.edu/cb?[REDACTED]" {
		t.Fatalf("expected callback_url query string redacted, got %#v", item1.Metadata["callback_url"])
	}
	nested, ok := item1.Metadata["details"].(map[string]any)
	if !ok || nested["authorization"] != audit.RedactedValue || nested["safe"] != "ok" {
		t.Fatalf("expected nested authorization redacted and safe preserved, got %#v", item1.Metadata["details"])
	}

	item2, err := rec.Record(ctx, audit.Entry{
		ActorName:       "",
		ActorEmail:      "unknown@inst.edu",
		ActorActiveRole: "ANONYMOUS",
		Operation:       "auth.login",
		TargetType:      "person_session",
		TargetID:        "anonymous",
		Outcome:         audit.OutcomeFailure,
		Metadata:        map[string]any{"error_code": "INVALID_CREDENTIALS"},
		RequestID:       "req-audit-2",
	})
	if err != nil {
		t.Fatalf("record item2: %v", err)
	}

	item3, err := rec.Record(ctx, audit.Entry{
		ActorID:         &actorID,
		ActorName:       "Audit Admin",
		ActorEmail:      "audit-admin@inst.edu",
		ActorActiveRole: "ADMIN",
		Operation:       "session.create",
		TargetType:      "teaching_session",
		TargetID:        "sess-anchor-1",
		Outcome:         audit.OutcomeSuccess,
		RequestID:       "req-audit-3",
	})
	if err != nil {
		t.Fatalf("record item3: %v", err)
	}

	// Verify DB-enforced append-only trigger blocks UPDATE and DELETE.
	_, updErr := pool.Exec(ctx, `UPDATE audit_logs SET outcome = 'FAILURE' WHERE id = $1`, item1.ID)
	var pgErr *pgconn.PgError
	if updErr == nil || !errors.As(updErr, &pgErr) || !strings.Contains(pgErr.Message, "append-only") {
		t.Fatalf("expected append-only trigger error on UPDATE, got %v", updErr)
	}
	_, delErr := pool.Exec(ctx, `DELETE FROM audit_logs WHERE id = $1`, item1.ID)
	pgErr = nil
	if delErr == nil || !errors.As(delErr, &pgErr) || !strings.Contains(pgErr.Message, "append-only") {
		t.Fatalf("expected append-only trigger error on DELETE, got %v", delErr)
	}

	// Verify List filters: outcome, operation prefix, q, from/to, limit/offset.
	allRes, err := rec.List(ctx, audit.ListFilter{Limit: 10, Offset: 0})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if allRes.Total != 3 || len(allRes.Items) != 3 {
		t.Fatalf("expected 3 audit items, got total=%d len=%d", allRes.Total, len(allRes.Items))
	}
	if allRes.Items[0].ID != item3.ID || allRes.Items[2].ID != item1.ID {
		t.Fatalf("expected reverse chronological ordering, got %+v", allRes.Items)
	}

	failRes, err := rec.List(ctx, audit.ListFilter{Outcome: audit.OutcomeFailure})
	if err != nil {
		t.Fatalf("list failures: %v", err)
	}
	if failRes.Total != 1 || failRes.Items[0].ID != item2.ID {
		t.Fatalf("expected only failure item2, got %+v", failRes)
	}

	opRes, err := rec.List(ctx, audit.ListFilter{Operation: "session."})
	if err != nil {
		t.Fatalf("list operation prefix: %v", err)
	}
	if opRes.Total != 1 || opRes.Items[0].ID != item3.ID {
		t.Fatalf("expected only session.create, got %+v", opRes)
	}

	qRes, err := rec.List(ctx, audit.ListFilter{Query: "sess-anchor-1"})
	if err != nil {
		t.Fatalf("list query search: %v", err)
	}
	if qRes.Total != 1 || qRes.Items[0].ID != item3.ID {
		t.Fatalf("expected target_id search to match item3, got %+v", qRes)
	}

	from := item1.CreatedAt.Add(-time.Second)
	to := item3.CreatedAt.Add(time.Second)
	pagedRes, err := rec.List(ctx, audit.ListFilter{From: &from, To: &to, Limit: 2, Offset: 1})
	if err != nil {
		t.Fatalf("list paged range: %v", err)
	}
	if pagedRes.Total != 3 || len(pagedRes.Items) != 2 || pagedRes.Items[0].ID != item2.ID {
		t.Fatalf("unexpected paged result: %+v", pagedRes)
	}
}

func TestRedactingSlogHandlerMasksSecretsAndQueryStrings(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	base := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	logger := slog.New(audit.NewRedactingHandler(base)).With(
		"token", "with-token-secret",
		"s3_secret_key", "s3-secret-val",
	)

	logger.Info(
		"auth callback https://inst.edu/auth/cb?token=msg-secret&state=xyz",
		"password", "plain-pw",
		"new_password", "new-pw",
		"current_password", "cur-pw",
		"credential", "id-jwt-token",
		"secret", "app-secret",
		"database_url", "postgres://user:pass@localhost/db",
		"cookie", "elearning_session=abc",
		"authorization", "Bearer top-secret",
		"x-csrf-token", "csrf-123",
		"presigned_url", "https://s3.local:8333/bucket/file.pdf?X-Amz-Algorithm=AWS4&X-Amz-Signature=deadbeef",
		"path", "/api/v1/sessions?token=query-secret",
		"nested", slog.GroupValue(
			slog.String("secret", "nested-secret"),
			slog.String("safe", "visible"),
		),
	)

	var logged map[string]any
	if err := json.Unmarshal(buf.Bytes(), &logged); err != nil {
		t.Fatalf("decode slog JSON: %v (%s)", err, buf.String())
	}

	rawOutput := buf.String()
	for _, forbidden := range []string{
		"with-token-secret",
		"s3-secret-val",
		"plain-pw",
		"new-pw",
		"cur-pw",
		"id-jwt-token",
		"app-secret",
		"postgres://user:pass@localhost/db",
		"elearning_session=abc",
		"Bearer top-secret",
		"csrf-123",
		"X-Amz-Signature=deadbeef",
		"token=query-secret",
		"token=msg-secret",
		"nested-secret",
	} {
		if strings.Contains(rawOutput, forbidden) {
			t.Fatalf("expected %q to be redacted from log output: %s", forbidden, rawOutput)
		}
	}

	if logged["msg"] != "auth callback https://inst.edu/auth/cb?[REDACTED]" {
		t.Fatalf("unexpected redacted msg: %v", logged["msg"])
	}
	if logged["presigned_url"] != "https://s3.local:8333/bucket/file.pdf?[REDACTED]" {
		t.Fatalf("unexpected redacted presigned_url: %v", logged["presigned_url"])
	}
	if logged["path"] != "/api/v1/sessions?[REDACTED]" {
		t.Fatalf("unexpected redacted path: %v", logged["path"])
	}
	nested, ok := logged["nested"].(map[string]any)
	if !ok || nested["secret"] != audit.RedactedValue || nested["safe"] != "visible" {
		t.Fatalf("unexpected redacted nested group: %#v", logged["nested"])
	}
}

func TestRecorderHalfOpenDateBoundaryAndGeneratedSearchText(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()
	rec := audit.NewRecorder(pool)

	ts := time.Date(2026, 3, 10, 23, 59, 59, 500_000_000, time.UTC)
	var itemID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO audit_logs (actor_name, actor_email, actor_active_role, operation, target_type, target_id, outcome, metadata, request_id, created_at)
		VALUES ('Boundary Auditor', 'boundary@example.edu', 'ADMIN', 'session.create', 'teaching_session', 'sess-midnight', 'SUCCESS', $1, 'req-boundary', $2)
		RETURNING id
	`, []byte(`{"cohort_label":"BoundaryCohortXYZ"}`), ts).Scan(&itemID); err != nil {
		t.Fatalf("insert boundary audit_log: %v", err)
	}

	from := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	nextDay := time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)

	// Half-open [2026-03-10T00:00:00Z, 2026-03-11T00:00:00Z) includes 23:59:59.500Z.
	inRange, err := rec.List(ctx, audit.ListFilter{From: &from, To: &nextDay})
	if err != nil || inRange.Total != 1 || inRange.Items[0].ID != itemID {
		t.Fatalf("expected row at 23:59:59.500Z inside half-open day range, got %+v err=%v", inRange, err)
	}

	// Exclusive upper bound [from, ts) excludes row with created_at == ts.
	exclTo, err := rec.List(ctx, audit.ListFilter{From: &from, To: &ts})
	if err != nil || exclTo.Total != 0 {
		t.Fatalf("expected exclusive to_ts to exclude exact boundary, got %+v err=%v", exclTo, err)
	}

	// Actor email and target ID match generated STORED search_text GIN index cleanly.
	searchRes, err := rec.List(ctx, audit.ListFilter{Query: "boundary@example.edu"})
	if err != nil || searchRes.Total != 1 || searchRes.Items[0].ID != itemID {
		t.Fatalf("expected generated search_text to match actor_email, got %+v err=%v", searchRes, err)
	}
}

func TestAuditLogsBlocksTruncate(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `
		INSERT INTO audit_logs (actor_name, actor_email, actor_active_role, operation, target_type, target_id, outcome)
		VALUES ('Truncate Auditor', 'truncate@example.edu', 'ADMIN', 'audit.test', 'system', '1', 'SUCCESS')
	`); err != nil {
		t.Fatalf("insert audit_log: %v", err)
	}

	if _, err := pool.Exec(ctx, `TRUNCATE audit_logs`); err == nil {
		t.Fatal("expected TRUNCATE audit_logs to be rejected by BEFORE TRUNCATE trigger")
	}
}

func TestRedactingHandlerRedactsMapsAndStructs(t *testing.T) {
	t.Parallel()

	type nestedCreds struct {
		Password string
		SafeName string
		Callback string
	}

	var buf bytes.Buffer
	logger := slog.New(audit.NewRedactingHandler(slog.NewJSONHandler(&buf, nil)))
	logger.Info("auth_debug",
		slog.Any("payload", map[string]any{
			"password": "top-secret-password",
			"nested": map[string]string{
				"csrf_token": "csrf-secret-val",
				"label":      "ok",
			},
			"dsn": "postgres://user:dbpass@localhost:5432/app?token=qleak",
		}),
		slog.Any("creds", nestedCreds{
			Password: "struct-secret-pass",
			SafeName: "alice",
			Callback: "https://example.com/cb?token=cb-secret",
		}),
	)

	logged := buf.String()
	for _, secret := range []string{"top-secret-password", "csrf-secret-val", "dbpass", "qleak", "struct-secret-pass", "cb-secret"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("expected secret %q to be redacted in log output: %s", secret, logged)
		}
	}
	if !strings.Contains(logged, "alice") || !strings.Contains(logged, `"label":"ok"`) {
		t.Fatalf("expected non-sensitive fields preserved in log output: %s", logged)
	}
}
