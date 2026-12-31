package academic

import (
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/apperr"
)

// Domain error codes returned by academic cohort, placement, special group, and subject operations.
const (
	ErrCodeBadRequest                     = "BAD_REQUEST"
	ErrCodeForbidden                      = "FORBIDDEN"
	ErrCodeNotFound                       = "NOT_FOUND"
	ErrCodeHierarchyNotConfigured         = "HIERARCHY_NOT_CONFIGURED"
	ErrCodeHierarchyTierInUse             = "HIERARCHY_TIER_IN_USE"
	ErrCodeHierarchyTierHasNulls          = "HIERARCHY_TIER_HAS_NULLS"
	ErrCodeIntakeTierRequired             = "INTAKE_TIER_REQUIRED"
	ErrCodeMultipleTermTiers              = "MULTIPLE_TERM_TIERS"
	ErrCodeRequiredTierMissing            = "REQUIRED_TIER_MISSING"
	ErrCodeInvalidTierKey                 = "INVALID_TIER_KEY"
	ErrCodeBatchLimitExceeded             = "BATCH_LIMIT_EXCEEDED"
	ErrCodeTargetMappingMissing           = "TARGET_MAPPING_MISSING"
	ErrCodeAutoCreateConfirmationRequired = "AUTO_CREATE_CONFIRMATION_REQUIRED"
	ErrCodeAcademicGroupAlreadyExists     = "ACADEMIC_GROUP_ALREADY_EXISTS"
	ErrCodeSpecialGroupAlreadyExists      = "SPECIAL_GROUP_ALREADY_EXISTS"
	ErrCodeSubBatchAlreadyExists          = "SUB_BATCH_ALREADY_EXISTS"
	ErrCodeSubjectAlreadyExists           = "SUBJECT_ALREADY_EXISTS"
	ErrCodeSubjectNameMismatch            = "SUBJECT_NAME_MISMATCH"
	ErrCodeGroupNotOpen                   = "GROUP_NOT_OPEN"
	ErrCodeNoActivePlacement              = "NO_ACTIVE_PLACEMENT"
	ErrCodeAlreadyInTargetGroup           = "ALREADY_IN_TARGET_GROUP"
	ErrCodeActivePlacementExists          = "ACTIVE_PLACEMENT_EXISTS"
	ErrCodePlacementOverlap               = "PLACEMENT_OVERLAP"
	ErrCodeInvalidPlacementInterval       = "INVALID_PLACEMENT_INTERVAL"
	ErrCodeInvalidDateRange               = "INVALID_DATE_RANGE"
	ErrCodeInvalidRole                    = "INVALID_ROLE"
	ErrCodePersonDeactivated              = "PERSON_DEACTIVATED"
	ErrCodeRevisionConflict               = "REVISION_CONFLICT"
)

// Lifecycle states for AcademicGroup and SpecialGroup.
const (
	LifecycleAll        = "ALL"
	LifecycleNotStarted = "NOT_STARTED"
	LifecycleOpen       = "OPEN"
	LifecycleClosed     = "CLOSED"
)

// Tier roles classify academic hierarchy levels for cross-year isolation and rollover.
const (
	TierRoleStructural = "STRUCTURAL"
	TierRoleIntake     = "INTAKE"
	TierRoleTerm       = "TERM"
)

// NoneTierSentinel represents an explicit filter for omitted optional tiers.
const NoneTierSentinel = "__none__"

// RosterValidationError wraps an *apperr.Error with per-row validation errors
// returned when applying a special-group roster overhaul fails validation.
type RosterValidationError struct {
	Err       *apperr.Error
	RowErrors []SpecialGroupRosterRowError
}

func (e *RosterValidationError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *RosterValidationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func badRequestError(code, message string) *apperr.Error {
	return apperr.BadRequest(code, message)
}

func forbiddenError(message string) *apperr.Error {
	return apperr.Forbidden(ErrCodeForbidden, message)
}

func notFoundError(message string) *apperr.Error {
	return apperr.NotFound(ErrCodeNotFound, message)
}

func conflictError(code, message string) *apperr.Error {
	return apperr.Conflict(code, message)
}

// HierarchyLevel describes a configured tier in academic_hierarchy_levels.
type HierarchyLevel struct {
	ID         uuid.UUID
	Position   int
	Key        string
	Label      string
	IsRequired bool
	TierRole   string
	InUseCount int
	CreatedAt  time.Time
}

// HierarchyLevelInput describes an ordered tier definition submitted to PUT /academic-hierarchy.
type HierarchyLevelInput struct {
	Position   int
	Key        string
	Label      string
	IsRequired bool
	TierRole   string
}

// HierarchyConfig contains the university's ordered tiers and whether structural edits are locked.
type HierarchyConfig struct {
	Locked bool
	Levels []HierarchyLevel
}

// AcademicGroup represents a cohort across configured academic hierarchy tiers.
type AcademicGroup struct {
	ID                     uuid.UUID
	AnchorID               string
	Slug                   string
	Label                  string
	CanonicalKey           string
	Tiers                  map[string]*string
	EffectiveFrom          time.Time
	EffectiveTo            *time.Time
	ClosedAt               *time.Time
	ActiveStudentCount     int
	UnassignedStudentCount int
	LifecycleState         string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// UpdateAcademicGroupInput holds optional patch fields for updating an AcademicGroup.
type UpdateAcademicGroupInput struct {
	EffectiveFrom    *time.Time
	EffectiveTo      *time.Time
	ClearEffectiveTo bool
	ClearClosedAt    bool
	CloseNow         bool
}

// WorkspaceSummary holds role-scoped workspace counts and business_today in INSTITUTION_TIMEZONE.
type WorkspaceSummary struct {
	HierarchyConfigured bool
	BusinessToday       time.Time
	AcademicGroupCount  int
	SpecialGroupCount   int
	SessionCount        int
	SubjectCount        *int
	PersonCount         *int
}

// AllocatedInstructor represents an actively allocated instructor on a group.
type AllocatedInstructor struct {
	ID          uuid.UUID
	Name        string
	Email       string
	EmployeeID  *string
	AllocatedAt time.Time
}

// GroupSubjectSummary represents a Subject mapped to an AcademicGroup.
type GroupSubjectSummary struct {
	ID          uuid.UUID
	SubjectCode string
	Name        string
	MappedAt    time.Time
}

// AcademicGroupDetail includes full group details, allocated instructors, and mapped subjects.
type AcademicGroupDetail struct {
	AcademicGroup
	Instructors []AllocatedInstructor
	Subjects    []GroupSubjectSummary
}

// CreateAcademicGroupInput holds inputs for creating a new AcademicGroup.
type CreateAcademicGroupInput struct {
	Tiers         map[string]*string
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
}

// BatchCreateAcademicGroupsInput holds inputs for idempotently creating a Cartesian matrix of AcademicGroups.
type BatchCreateAcademicGroupsInput struct {
	FixedTiers    map[string]*string
	VaryingTiers  map[string][]string
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
}

// BatchCreateAcademicGroupsResult reports created and existing AcademicGroups from batch creation.
type BatchCreateAcademicGroupsResult struct {
	Created           []AcademicGroup
	Existing          []AcademicGroup
	TotalCombinations int
}

// ListAcademicGroupsFilter holds faceted prefix query parameters for listing AcademicGroups.
type ListAcademicGroupsFilter struct {
	Tiers             map[string]string
	Lifecycle         string
	SubjectID         *uuid.UUID
	HasActiveStudents *bool
	Query             string
	Limit             int
	Offset            int
}

// ListAcademicGroupsResult holds paginated AcademicGroups and the total matching count.
type ListAcademicGroupsResult struct {
	Items      []AcademicGroup
	TotalCount int
}

// ListSpecialGroupsFilter holds optional filters and pagination for listing visible SpecialGroups.
type ListSpecialGroupsFilter struct {
	Lifecycle string
	Query     string
	Limit     *int
	Offset    int
}

// ListSpecialGroupsResult holds matching SpecialGroups and the total matching count.
type ListSpecialGroupsResult struct {
	Items      []SpecialGroup
	TotalCount int
}

// ListSubjectsResult holds matching Subjects and the total matching count.
type ListSubjectsResult struct {
	Items      []Subject
	TotalCount int
}

// ResolveAcademicGroupsResult holds resolved visible AcademicGroups and missing/hidden IDs.
type ResolveAcademicGroupsResult struct {
	Items      []AcademicGroup
	MissingIDs []uuid.UUID
}

// TierLevelOptions holds live filtered values and counts for a single hierarchy tier combobox.
type TierLevelOptions struct {
	Key         string
	Label       string
	Position    int
	IsRequired  bool
	HasNone     bool
	NoneCount   int
	Values      []string
	ValueCounts map[string]int
}

// BulkCloseResult reports updated and skipped AcademicGroups from a bulk-close operation.
type BulkCloseResult struct {
	UpdatedCount int
	SkippedIDs   []uuid.UUID
}

// SubBatchRef identifies an intra-cohort sub-batch on roster and placement responses.
// AcademicSubBatchListResult holds an academic group's sub-batches and unassigned active student count.
type AcademicSubBatchListResult struct {
	Items                  []AcademicSubBatch
	UnassignedStudentCount int
}

type SubBatchRef struct {
	ID   uuid.UUID
	Name string
}

// AcademicSubBatch represents a division-wide intra-cohort sub-batch (e.g., A1, A2).
type AcademicSubBatch struct {
	ID                 uuid.UUID
	AcademicGroupID    uuid.UUID
	AnchorID           string
	Name               string
	ActiveStudentCount int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// SubBatchAssignmentItem assigns a student to a target sub-batch (nil clears any active sub-batch).
type SubBatchAssignmentItem struct {
	StudentID  uuid.UUID
	SubBatchID *uuid.UUID
}

// AssignSubBatchMembershipsResult summarizes updated and skipped sub-batch membership assignments.
type AssignSubBatchMembershipsResult struct {
	UpdatedCount int
	SkippedCount int
}

// CorrectionPlacementOptions controls sub-batch handling during in-place placement correction.
type CorrectionPlacementOptions struct {
	SubBatchID    *uuid.UUID
	ClearSubBatch bool
}

// RosterMember represents a current or historical student placement in an AcademicGroup roster.
type RosterMember struct {
	MembershipID     uuid.UUID
	StudentID        uuid.UUID
	Name             string
	Email            string
	EnrollmentNumber string
	StartedAt        time.Time
	EndedAt          *time.Time
	IsActive         bool
	OriginIntake     *string
	SubBatch         *SubBatchRef
}

// AcademicGroupRoster bundles an AcademicGroup and its student membership roster.
type AcademicGroupRoster struct {
	Group   AcademicGroup
	Members []RosterMember
}

// StudentPlacement represents an academic_group_memberships row.
type StudentPlacement struct {
	ID              uuid.UUID
	AcademicGroupID uuid.UUID
	StudentID       uuid.UUID
	StartedAt       time.Time
	EndedAt         *time.Time
	CreatedAt       time.Time
	SubBatch        *SubBatchRef
}

// SpecialGroup represents a non-academic cohort.
type SpecialGroup struct {
	ID             uuid.UUID
	AnchorID       string
	Slug           string
	Name           string
	Description    *string
	EffectiveFrom  time.Time
	EffectiveTo    *time.Time
	ClosedAt       *time.Time
	LifecycleState string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// SpecialGroupMember represents a Person currently in a SpecialGroup.
type SpecialGroupMember struct {
	PersonID         uuid.UUID
	Name             string
	Email            string
	EnrollmentNumber *string
	EmployeeID       *string
	JoinedAt         time.Time
}

// SpecialGroupDetail includes full SpecialGroup details, members, and allocated instructors.
type SpecialGroupDetail struct {
	SpecialGroup
	Members     []SpecialGroupMember
	Instructors []AllocatedInstructor
}

// CreateSpecialGroupInput holds inputs for creating a SpecialGroup.
type CreateSpecialGroupInput struct {
	Name          string
	Description   *string
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
}

// UpdateSpecialGroupInput holds optional patch fields for updating a SpecialGroup.
type UpdateSpecialGroupInput struct {
	Name             *string
	Description      *string
	ClearDescription bool
	EffectiveFrom    *time.Time
	EffectiveTo      *time.Time
	ClearEffectiveTo bool
	ClearClosedAt    bool
	CloseNow         bool
}

// Subject represents a globally unique Subject and its mapped AcademicGroup count/IDs.
type Subject struct {
	ID               uuid.UUID
	SubjectCode      string
	Name             string
	MappedGroupCount int
	AcademicGroupIDs []uuid.UUID
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// MapSubjectGroupsResult reports newly mapped and total mapped groups for a Subject.
type MapSubjectGroupsResult struct {
	SubjectID       uuid.UUID
	MappedCount     int
	TotalGroupCount int
}

// BulkMapSubjectsResult reports newly mapped pairs and total pairs for bulk subject mapping.
type BulkMapSubjectsResult struct {
	NewlyMappedCount int
	TotalPairs       int
}

// BulkPromoteTargetStatus classifies a target cohort in a bulk-promote preview.
const (
	BulkPromoteTargetExisting   = "EXISTING"
	BulkPromoteTargetWillCreate = "WILL_CREATE"
	BulkPromoteTargetInvalid    = "INVALID"
)

// TierValueMapRule maps values of one tier key from source value to target value.
type TierValueMapRule struct {
	TierKey string
	Mapping map[string]string
}

// BulkPromoteInput holds inputs for PreviewBulkPromote and BulkPromoteCohorts.
type BulkPromoteInput struct {
	SourceGroupIDs          []uuid.UUID
	TierOverrides           map[string]*string
	TierValueMap            *TierValueMapRule
	EffectiveAt             time.Time
	TargetEffectiveFrom     *time.Time
	TargetEffectiveTo       *time.Time
	ExcludedStudentIDs      []uuid.UUID
	CloseSourceGroups       bool
	SourceCloseDate         *time.Time
	ConfirmAutoCreateGroups bool
}

// AutoCreateGroupPreview represents a missing target AcademicGroup to be created on confirmation.
type AutoCreateGroupPreview struct {
	CanonicalKey  string
	Label         string
	Tiers         map[string]*string
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
}

// BulkPromoteCohortPreview summarizes one source cohort in a bulk-promote preview.
type BulkPromoteCohortPreview struct {
	SourceGroup        AcademicGroup
	TargetCanonicalKey string
	TargetLabel        string
	TargetStatus       string
	ActiveStudentCount int
	EligibleCount      int
	ExcludedCount      int
	ErrorCode          *string
}

// BulkIneligibleStudent represents an ineligible student in bulk promote/conclude previews.
type BulkIneligibleStudent struct {
	StudentID        uuid.UUID
	Name             string
	EnrollmentNumber string
	SourceGroupID    uuid.UUID
	ErrorCode        string
	ErrorMessage     string
}

// BulkOperationPreviewTotals aggregates counts across cohorts in a bulk preview.
type BulkOperationPreviewTotals struct {
	Cohorts    int
	Eligible   int
	Excluded   int
	Ineligible int
}

// BulkPromotePreview holds the full preview response for bulk cohort promotion.
type BulkPromotePreview struct {
	Cohorts            []BulkPromoteCohortPreview
	AutoCreateGroups   []AutoCreateGroupPreview
	IneligibleStudents []BulkIneligibleStudent
	Totals             BulkOperationPreviewTotals
}

// BulkPlacementFailure records a per-student failure during bulk promote/conclude execution.
type BulkPlacementFailure struct {
	StudentID        uuid.UUID
	EnrollmentNumber string
	ErrorCode        string
	ErrorMessage     string
}

// BulkPromoteResult summarizes the execution of BulkPromoteCohorts.
type BulkPromoteResult struct {
	PromotedCount     int
	ExcludedCount     int
	FailedCount       int
	ClosedSourceCount int
	CreatedGroups     []AcademicGroup
	TargetGroups      []AcademicGroup
	Failures          []BulkPlacementFailure
}

// BulkConcludeInput holds inputs for PreviewBulkConclude and BulkConcludeCohorts.
type BulkConcludeInput struct {
	SourceGroupIDs     []uuid.UUID
	EffectiveAt        time.Time
	ExcludedStudentIDs []uuid.UUID
	CloseSourceGroups  bool
	SourceCloseDate    *time.Time
}

// SpecialGroupRosterMemberOp represents a single add or remove operation on a SpecialGroup.
type SpecialGroupRosterMemberOp struct {
	SpecialGroupID uuid.UUID
	PersonID       uuid.UUID
}

// SpecialGroupRosterMoveOp represents moving a person from one SpecialGroup to another.
type SpecialGroupRosterMoveOp struct {
	PersonID           uuid.UUID
	FromSpecialGroupID uuid.UUID
	ToSpecialGroupID   uuid.UUID
}

// SpecialGroupTargetRosterInput represents a declarative target roster snapshot for a SpecialGroup.
type SpecialGroupTargetRosterInput struct {
	SpecialGroupID uuid.UUID
	Identifiers    []string
}

// SpecialGroupRosterOverhaulInput holds inputs for PreviewSpecialGroupRosterOverhaul and ApplySpecialGroupRosterOverhaul.
type SpecialGroupRosterOverhaulInput struct {
	Adds             []SpecialGroupRosterMemberOp
	Removes          []SpecialGroupRosterMemberOp
	Moves            []SpecialGroupRosterMoveOp
	TargetRosters    []SpecialGroupTargetRosterInput
	ExpectedRevision string
}

// SpecialGroupRosterGroupDiff summarizes the membership diff for one SpecialGroup.
type SpecialGroupRosterGroupDiff struct {
	SpecialGroupID uuid.UUID
	Name           string
	AnchorID       string
	Added          int
	Removed        int
	MovedIn        int
	MovedOut       int
	Unchanged      int
	FinalCount     int
}

// SpecialGroupRosterRowError describes a single accumulated validation failure in a roster overhaul batch.
type SpecialGroupRosterRowError struct {
	SpecialGroupID *uuid.UUID
	Identifier     *string
	RowIndex       *int
	ErrorCode      string
	ErrorMessage   string
}

// SpecialGroupRosterOverhaulPreview contains the deterministic revision, per-group diff, and accumulated row errors.
type SpecialGroupRosterOverhaulPreview struct {
	Revision  string
	Groups    []SpecialGroupRosterGroupDiff
	RowErrors []SpecialGroupRosterRowError
}

// SpecialGroupRosterOverhaulApplyResult summarizes an applied SpecialGroup roster overhaul.
type SpecialGroupRosterOverhaulApplyResult struct {
	Revision       string
	AppliedAdds    int
	AppliedRemoves int
	AppliedMoves   int
}

// BulkConcludeCohortPreview summarizes one source cohort in a bulk-conclude preview.
type BulkConcludeCohortPreview struct {
	SourceGroup        AcademicGroup
	ActiveStudentCount int
	EligibleCount      int
	ExcludedCount      int
	ErrorCode          *string
}

// BulkConcludePreview holds the full preview response for bulk cohort conclusion.
type BulkConcludePreview struct {
	Cohorts            []BulkConcludeCohortPreview
	IneligibleStudents []BulkIneligibleStudent
	Totals             BulkOperationPreviewTotals
}

// BulkConcludeResult summarizes the execution of BulkConcludeCohorts.
type BulkConcludeResult struct {
	ConcludedCount    int
	ExcludedCount     int
	FailedCount       int
	ClosedSourceCount int
	Failures          []BulkPlacementFailure
}
