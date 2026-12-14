package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultSeedPassword = "elearn-seed-2026"

type seedDeps struct {
	pool        *pgxpool.Pool
	queries     *db.Queries
	personSvc   *person.Service
	academicSvc *academic.Service
	storageSvc  *storage.Service
	sessionSvc  *session.Service
	auditRec    *audit.Recorder
	httpClient  *http.Client
	password    string
}

type personSeedSpec struct {
	key              string
	name             string
	email            string
	phone            string
	roles            []auth.Role
	enrollmentNumber string
	employeeID       string
	deactivate       bool
}

type groupSeedSpec struct {
	key          string
	tiers        map[string]*string
	futureStart  bool
	closeAfter   bool
	closedAtDays int
}

type subjectSeedSpec struct {
	code      string
	name      string
	groupKeys []string
}

type placementSeedSpec struct {
	studentKey       string
	priorGroupKey    string
	currentGroupKey  string
	concludeAfter    bool
	priorDaysAgo     int
	transitionDays   int
	concludedDaysAgo int
}

type specialGroupSeedSpec struct {
	key            string
	name           string
	description    string
	memberKeys     []string
	instructorKeys []string
	closed         bool
}

type materialFileSpec struct {
	filename    string
	contentType string
	content     []byte
}

type materialSectionSpec struct {
	name  string
	files []materialFileSpec
}

type sessionSeedSpec struct {
	title           string
	groupType       string
	subjectCode     string
	groupKeys       []string
	subBatchName    string
	instructorKey   string
	targetState     string // LIVE, ENDED, LOCKED
	startedHoursAgo int
	endedHoursAgo   int
	textBlocks      []string
	sections        []materialSectionSpec
}

func main() {
	if err := run(); err != nil {
		slog.Error("seed failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	passwordFlag := flag.String("password", defaultSeedPassword, "Argon2id password (>= 12 chars) assigned to seeded accounts")
	forceFlag := flag.Bool("force", false, "Allow seeding when non-demo person records already exist")
	flag.Parse()

	seedPassword := strings.TrimSpace(*passwordFlag)
	if len(seedPassword) < 12 {
		return errors.New("--password must be at least 12 characters")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool, err := db.OpenPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if err := migrations.Up(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	if err := ensureSafeSeedTarget(ctx, pool, *forceFlag); err != nil {
		return err
	}

	minioClient, err := storage.NewMinIOClient(cfg)
	if err != nil {
		return fmt.Errorf("initialize s3 client: %w", err)
	}
	storageSvc := storage.NewService(pool, minioClient, cfg.S3Bucket)
	if err := storageSvc.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("ensure s3 bucket: %w", err)
	}

	deps := &seedDeps{
		pool:        pool,
		queries:     db.New(pool),
		personSvc:   person.NewService(pool, cfg.InstitutionLocation),
		academicSvc: academic.NewService(pool, cfg.InstitutionLocation),
		storageSvc:  storageSvc,
		sessionSvc:  session.NewService(pool, storageSvc, cfg.InstitutionLocation),
		auditRec:    audit.NewRecorder(pool),
		httpClient:  &http.Client{Timeout: 15 * time.Second},
		password:    seedPassword,
	}

	admin, err := ensureBootstrapAdmin(ctx, pool)
	if err != nil {
		return err
	}
	adminPrincipal := auth.SessionPrincipal{
		PersonID:   admin.ID,
		Name:       admin.Name,
		Email:      admin.Email,
		ActiveRole: auth.RoleAdmin,
	}

	if err := deps.ensureHierarchy(ctx); err != nil {
		return err
	}

	people, err := deps.ensurePeople(ctx, admin.ID)
	if err != nil {
		return err
	}

	groups, closeGroupIDs, err := deps.ensureAcademicGroups(ctx, adminPrincipal)
	if err != nil {
		return err
	}

	if err := deps.ensurePlacements(ctx, people, groups); err != nil {
		return err
	}

	if err := deps.closePastAcademicGroups(ctx, closeGroupIDs); err != nil {
		return err
	}

	subBatches, err := deps.ensureSubBatches(ctx, adminPrincipal, people, groups)
	if err != nil {
		return err
	}

	if err := deps.ensureGuestAllocations(ctx, people, groups); err != nil {
		return err
	}

	subjects, err := deps.ensureSubjects(ctx, adminPrincipal, groups)
	if err != nil {
		return err
	}

	specialGroups, err := deps.ensureSpecialGroups(ctx, adminPrincipal, people)
	if err != nil {
		return err
	}

	if err := deps.ensureSessions(ctx, adminPrincipal, people, groups, subBatches, specialGroups, subjects); err != nil {
		return err
	}

	if err := deps.ensureAuditLogs(ctx, adminPrincipal, len(groups), len(people), len(subjects)); err != nil {
		return err
	}

	printSummary(admin, seedPassword, len(people), len(groups), len(specialGroups), len(subjects))
	return nil
}

func lookupBootstrapAdminConfig() (name, email, password string, err error) {
	dotEnvVals, err := config.ReadOptionalDotEnv(".env")
	if err != nil {
		return "", "", "", err
	}
	lookup := func(key, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if v := strings.TrimSpace(dotEnvVals[key]); v != "" {
			return v
		}
		return fallback
	}
	return lookup("BOOTSTRAP_ADMIN_NAME", "Local Admin"),
		lookup("BOOTSTRAP_ADMIN_EMAIL", "admin@elearning.local"),
		lookup("BOOTSTRAP_ADMIN_PASSWORD", "elearn-local-admin-2026"),
		nil
}

func ensureSafeSeedTarget(ctx context.Context, pool *pgxpool.Pool, force bool) error {
	if force {
		return nil
	}
	_, adminEmail, _, err := lookupBootstrapAdminConfig()
	if err != nil {
		return err
	}

	var nonDemoCount int64
	if err := pool.QueryRow(
		ctx,
		`SELECT COUNT(*) FROM persons WHERE lower(email) <> lower($1) AND lower(email) NOT LIKE '%@demo.example.edu'`,
		adminEmail,
	).Scan(&nonDemoCount); err != nil {
		return fmt.Errorf("verify seed target database: %w", err)
	}
	if nonDemoCount > 0 {
		return fmt.Errorf("refusing to seed database containing %d non-demo person record(s); pass --force to override", nonDemoCount)
	}
	return nil
}

func ensureBootstrapAdmin(ctx context.Context, pool *pgxpool.Pool) (person.PersonSummary, error) {
	name, email, password, err := lookupBootstrapAdminConfig()
	if err != nil {
		return person.PersonSummary{}, err
	}

	svc := person.NewService(pool, time.UTC)
	existing, err := svc.ListPeople(ctx, email, "")
	if err != nil {
		return person.PersonSummary{}, fmt.Errorf("check bootstrap admin: %w", err)
	}
	for _, p := range existing {
		if strings.EqualFold(p.Email, email) {
			return p, nil
		}
	}
	return person.BootstrapAdminWithPassword(ctx, pool, name, email, password)
}

func (d *seedDeps) ensureHierarchy(ctx context.Context) error {
	cfg, err := d.academicSvc.GetHierarchy(ctx)
	if err != nil {
		return fmt.Errorf("get academic hierarchy: %w", err)
	}
	if len(cfg.Levels) > 0 {
		return nil
	}

	levels := []academic.HierarchyLevelInput{
		{Position: 1, Key: "institute", Label: "Institute", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: false, TierRole: academic.TierRoleStructural},
		{Position: 4, Key: "specialization", Label: "Specialization", IsRequired: false, TierRole: academic.TierRoleStructural},
		{Position: 5, Key: "batch", Label: "Intake Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 6, Key: "term", Label: "Term", IsRequired: false, TierRole: academic.TierRoleTerm},
		{Position: 7, Key: "division", Label: "Division", IsRequired: false, TierRole: academic.TierRoleStructural},
	}
	if _, err := d.academicSvc.PutHierarchy(ctx, levels); err != nil {
		return fmt.Errorf("configure academic hierarchy: %w", err)
	}
	return nil
}

func (d *seedDeps) ensurePeople(ctx context.Context, adminID uuid.UUID) (map[string]person.PersonSummary, error) {
	specs := []personSeedSpec{
		{
			key:   "admin_registrar",
			name:  "Dr. Kavita Deshmukh",
			email: "kavita.deshmukh@demo.example.edu",
			phone: "+91-2668-260301",
			roles: []auth.Role{auth.RoleAdmin, auth.RoleManagement},
		},
		{
			key:   "mgmt_dean",
			name:  "Prof. Rajesh Nair",
			email: "rajesh.nair@demo.example.edu",
			phone: "+91-2668-260312",
			roles: []auth.Role{auth.RoleManagement},
		},
		{
			key:   "mgmt_coord",
			name:  "Meera Kulkarni",
			email: "meera.kulkarni@demo.example.edu",
			phone: "+91-2668-260318",
			roles: []auth.Role{auth.RoleManagement},
		},
		{
			key:        "fac_arjun",
			name:       "Dr. Arjun Mehta",
			email:      "arjun.mehta@demo.example.edu",
			phone:      "+91-98250-11001",
			roles:      []auth.Role{auth.RoleFaculty},
			employeeID: "EMP-1001",
		},
		{
			key:        "fac_priya",
			name:       "Prof. Priya Sharma",
			email:      "priya.sharma@demo.example.edu",
			phone:      "+91-98250-11002",
			roles:      []auth.Role{auth.RoleFaculty},
			employeeID: "EMP-1002",
		},
		{
			key:        "fac_vikram",
			name:       "Dr. Vikram Patel",
			email:      "vikram.patel@demo.example.edu",
			phone:      "+91-98250-11003",
			roles:      []auth.Role{auth.RoleFaculty},
			employeeID: "EMP-1003",
		},
		{
			key:        "fac_ananya",
			name:       "Prof. Ananya Iyer",
			email:      "ananya.iyer@demo.example.edu",
			phone:      "+91-98250-11004",
			roles:      []auth.Role{auth.RoleFaculty},
			employeeID: "EMP-1004",
		},
		{
			key:        "fac_sanjay",
			name:       "Dr. Sanjay Joshi",
			email:      "sanjay.joshi@demo.example.edu",
			phone:      "+91-98250-11005",
			roles:      []auth.Role{auth.RoleFaculty},
			employeeID: "EMP-1005",
		},
		{
			key:        "guest_rohan",
			name:       "Rohan Kapoor",
			email:      "rohan.kapoor@demo.example.edu",
			phone:      "+91-98200-22001",
			roles:      []auth.Role{auth.RoleGuestInstructor},
			employeeID: "EMP-G201",
		},
		{
			key:        "guest_neha",
			name:       "Neha Verma",
			email:      "neha.verma@demo.example.edu",
			phone:      "+91-98200-22002",
			roles:      []auth.Role{auth.RoleGuestInstructor},
			employeeID: "EMP-G202",
		},
		{
			key:              "dual_aditya",
			name:             "Aditya Rao",
			email:            "aditya.rao@demo.example.edu",
			phone:            "+91-98250-33001",
			roles:            []auth.Role{auth.RoleStudent, auth.RoleGuestInstructor},
			enrollmentNumber: "240905101001",
			employeeID:       "EMP-G203",
		},
		{
			key:              "stu_aarav",
			name:             "Aarav Shah",
			email:            "2403031050001@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050001",
		},
		{
			key:              "stu_diya",
			name:             "Diya Desai",
			email:            "2403031050002@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050002",
		},
		{
			key:              "stu_kabir",
			name:             "Kabir Verma",
			email:            "2403031050003@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050003",
		},
		{
			key:              "stu_ishita",
			name:             "Ishita Patel",
			email:            "2403031050004@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050004",
		},
		{
			key:              "stu_reyansh",
			name:             "Reyansh Solanki",
			email:            "2403031050005@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050005",
		},
		{
			key:              "stu_tanvi",
			name:             "Tanvi Chauhan",
			email:            "2403031050101@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050101",
		},
		{
			key:              "stu_dev",
			name:             "Dev Parmar",
			email:            "2403031050102@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050102",
		},
		{
			key:              "stu_nisha",
			name:             "Nisha Gohil",
			email:            "2403031050103@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050103",
		},
		{
			key:              "stu_vivek",
			name:             "Vivek Rathod",
			email:            "2403051050011@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403051050011",
		},
		{
			key:              "stu_sneha",
			name:             "Sneha Jadeja",
			email:            "2403051050012@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403051050012",
		},
		{
			key:              "stu_pranav",
			name:             "Pranav Bhatt",
			email:            "2403051050013@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403051050013",
		},
		{
			key:              "stu_riya",
			name:             "Riya Upadhyay",
			email:            "2303031050014@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2303031050014",
		},
		{
			key:              "stu_harsh",
			name:             "Harsh Vaghela",
			email:            "2303031050015@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2303031050015",
		},
		{
			key:              "stu_mehak",
			name:             "Mehak Bansal",
			email:            "2504012010001@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2504012010001",
		},
		{
			key:              "stu_rohit",
			name:             "Rohit Menon",
			email:            "2504012010002@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2504012010002",
		},
		{
			key:              "stu_pooja",
			name:             "Pooja Trivedi",
			email:            "2505011010001@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2505011010001",
		},
		{
			key:              "stu_kunal",
			name:             "Kunal Joshi",
			email:            "2505011010002@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2505011010002",
		},
		{
			key:              "stu_siddharth",
			name:             "Siddharth Malhotra",
			email:            "2203031050042@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2203031050042",
		},
		{
			key:              "stu_manav",
			name:             "Manav Kulkarni",
			email:            "2403031050088@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2403031050088",
		},
		{
			key:              "stu_karan_deact",
			name:             "Karan Trivedi",
			email:            "2303031050099@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: "2303031050099",
			deactivate:       true,
		},
	}

	hashed, err := auth.HashPassword(d.password)
	if err != nil {
		return nil, fmt.Errorf("hash seed password: %w", err)
	}

	out := make(map[string]person.PersonSummary, len(specs))
	for _, spec := range specs {
		existingList, err := d.personSvc.ListPeople(ctx, spec.email, "")
		if err != nil {
			return nil, fmt.Errorf("lookup person %s: %w", spec.email, err)
		}
		var found *person.PersonSummary
		for i := range existingList {
			if strings.EqualFold(existingList[i].Email, spec.email) {
				found = &existingList[i]
				break
			}
		}

		if found == nil {
			var phonePtr *string
			if spec.phone != "" {
				phonePtr = &spec.phone
			}
			var enrollPtr *string
			if spec.enrollmentNumber != "" {
				enrollPtr = &spec.enrollmentNumber
			}
			var empPtr *string
			if spec.employeeID != "" {
				empPtr = &spec.employeeID
			}
			created, createErr := d.personSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
				Name:             spec.name,
				Email:            spec.email,
				Phone:            phonePtr,
				Roles:            spec.roles,
				EnrollmentNumber: enrollPtr,
				EmployeeID:       empPtr,
			})
			if createErr != nil {
				return nil, fmt.Errorf("create person %s: %w", spec.email, createErr)
			}
			if err := d.queries.UpdatePersonPasswordHash(ctx, db.UpdatePersonPasswordHashParams{
				ID:           pgUUID(created.ID),
				PasswordHash: &hashed,
			}); err != nil {
				return nil, fmt.Errorf("set password for %s: %w", spec.email, err)
			}
			if spec.deactivate {
				deact, deactErr := d.personSvc.DeactivatePerson(ctx, adminID, auth.RoleAdmin, created.ID)
				if deactErr != nil {
					return nil, fmt.Errorf("deactivate %s: %w", spec.email, deactErr)
				}
				created = deact
			}
			out[spec.key] = created
			continue
		}

		if err := d.ensurePersonPasswordIfUnset(ctx, found.ID, hashed); err != nil {
			return nil, err
		}
		out[spec.key] = *found
	}
	return out, nil
}

func (d *seedDeps) ensurePersonPasswordIfUnset(ctx context.Context, personID uuid.UUID, hashed string) error {
	details, err := d.queries.GetPersonDetailsByID(ctx, pgUUID(personID))
	if err != nil {
		return fmt.Errorf("inspect person password %s: %w", personID, err)
	}
	if !details.HasPassword {
		if err := d.queries.UpdatePersonPasswordHash(ctx, db.UpdatePersonPasswordHashParams{
			ID:           pgUUID(personID),
			PasswordHash: &hashed,
		}); err != nil {
			return fmt.Errorf("set missing password %s: %w", personID, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureAcademicGroups(ctx context.Context, admin auth.SessionPrincipal) (map[string]academic.AcademicGroup, map[string]time.Time, error) {
	now := time.Now().UTC()
	openStart := academic.NormalizeDate(now.AddDate(0, -4, 0))
	futureStart := academic.NormalizeDate(now.AddDate(0, 1, 0))

	specs := []groupSeedSpec{
		{key: "eng_aiml_s4_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S4", "A")},
		{key: "eng_aiml_s4_b", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S4", "B")},
		{key: "eng_cs_s4_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "Cyber Security", "2024-2028", "S4", "A")},
		{key: "sci_cse_s4_a", tiers: tiersMap("SCI", "B.Tech", "CSE", "", "2024-2028", "S4", "A")},
		{key: "sci_cse_s4_b", tiers: tiersMap("SCI", "B.Tech", "CSE", "", "2024-2028", "S4", "B")},
		{key: "eng_cse_s6_a", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2023-2027", "S6", "A")},
		{key: "eng_it_s2_a", tiers: tiersMap("ENG", "B.Tech", "IT", "Cloud Computing", "2025-2029", "S2", "A")},
		{key: "biz_mba_s2_a", tiers: tiersMap("BIZ", "MBA", "Finance", "Fintech", "2025-2027", "S2", "A")},
		{key: "biz_bba_s4_a", tiers: tiersMap("BIZ", "BBA", "Marketing", "", "2024-2027", "S4", "A")},
		{key: "pharm_bpharm_s2_a", tiers: tiersMap("PHARM", "B.Pharm", "", "", "2025-2029", "S2", "A")},
		{key: "eng_phd_aiml", tiers: tiersMap("ENG", "Ph.D", "CSE", "AI & ML", "2024-PhD", "", "")},
		{key: "eng_aiml_s3_a_past", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2024-2028", "S3", "A"), closeAfter: true, closedAtDays: 120},
		{key: "eng_cse_s5_a_past", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2023-2027", "S5", "A"), closeAfter: true, closedAtDays: 120},
		{key: "eng_cse_s8_a_grad", tiers: tiersMap("ENG", "B.Tech", "CSE", "", "2022-2026", "S8", "A"), closeAfter: true, closedAtDays: 60},
		{key: "eng_aiml_s1_next", tiers: tiersMap("ENG", "B.Tech", "CSE", "AI & ML", "2026-2030", "S1", "A"), futureStart: true},
		{key: "sci_cse_s1_next", tiers: tiersMap("SCI", "B.Tech", "CSE", "", "2026-2030", "S1", "A"), futureStart: true},
	}

	out := make(map[string]academic.AcademicGroup, len(specs))
	closeAt := make(map[string]time.Time)

	for _, spec := range specs {
		effFrom := openStart
		if spec.futureStart {
			effFrom = futureStart
		} else if spec.closeAfter {
			effFrom = academic.NormalizeDate(now.AddDate(0, -10, 0))
		}

		grp, err := d.academicSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
			Tiers:         spec.tiers,
			EffectiveFrom: effFrom,
		})
		if err != nil {
			if apiErr, ok := academic.AsError(err); ok && apiErr.Code == academic.ErrCodeAcademicGroupAlreadyExists {
				existing, findErr := d.findAcademicGroupByTiers(ctx, admin, spec.tiers)
				if findErr != nil {
					return nil, nil, findErr
				}
				grp = existing
			} else {
				return nil, nil, fmt.Errorf("create academic group %s: %w", spec.key, err)
			}
		}
		out[spec.key] = grp
		if spec.closeAfter && grp.LifecycleState == academic.LifecycleOpen {
			closeAt[grp.ID.String()] = academic.NormalizeDate(now.AddDate(0, 0, -spec.closedAtDays))
		}
	}

	return out, closeAt, nil
}

func (d *seedDeps) findAcademicGroupByTiers(ctx context.Context, admin auth.SessionPrincipal, tiers map[string]*string) (academic.AcademicGroup, error) {
	filterTiers := make(map[string]string, len(tiers))
	for k, v := range tiers {
		if v == nil || strings.TrimSpace(*v) == "" {
			filterTiers[k] = academic.NoneTierSentinel
		} else {
			filterTiers[k] = *v
		}
	}
	res, err := d.academicSvc.ListAcademicGroups(ctx, admin, academic.ListAcademicGroupsFilter{
		Tiers:     filterTiers,
		Lifecycle: academic.LifecycleAll,
		Limit:     10,
	})
	if err != nil {
		return academic.AcademicGroup{}, fmt.Errorf("find existing academic group: %w", err)
	}
	if len(res.Items) == 0 {
		return academic.AcademicGroup{}, fmt.Errorf("existing academic group not found for tiers %v", filterTiers)
	}
	return res.Items[0], nil
}

func (d *seedDeps) ensurePlacements(ctx context.Context, people map[string]person.PersonSummary, groups map[string]academic.AcademicGroup) error {
	now := time.Now().UTC()
	specs := []placementSeedSpec{
		{studentKey: "dual_aditya", currentGroupKey: "eng_phd_aiml", priorDaysAgo: 200},
		{studentKey: "stu_aarav", priorGroupKey: "eng_aiml_s3_a_past", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_diya", priorGroupKey: "eng_aiml_s3_a_past", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_kabir", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_ishita", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_reyansh", currentGroupKey: "eng_aiml_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_tanvi", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_dev", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_nisha", currentGroupKey: "eng_aiml_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_vivek", currentGroupKey: "sci_cse_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_sneha", currentGroupKey: "sci_cse_s4_a", priorDaysAgo: 115},
		{studentKey: "stu_pranav", currentGroupKey: "sci_cse_s4_b", priorDaysAgo: 115},
		{studentKey: "stu_riya", priorGroupKey: "eng_cse_s5_a_past", currentGroupKey: "eng_cse_s6_a", priorDaysAgo: 280, transitionDays: 115},
		{studentKey: "stu_harsh", currentGroupKey: "eng_cse_s6_a", priorDaysAgo: 115},
		{studentKey: "stu_mehak", currentGroupKey: "biz_mba_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_rohit", currentGroupKey: "biz_mba_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_pooja", currentGroupKey: "pharm_bpharm_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_kunal", currentGroupKey: "pharm_bpharm_s2_a", priorDaysAgo: 115},
		{studentKey: "stu_siddharth", currentGroupKey: "eng_cse_s8_a_grad", priorDaysAgo: 260, concludeAfter: true, concludedDaysAgo: 55},
		{studentKey: "stu_manav", currentGroupKey: "eng_aiml_s3_a_past", priorDaysAgo: 280},
	}

	for _, spec := range specs {
		stu := people[spec.studentKey]
		var existingCount int64
		if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM academic_group_memberships WHERE student_id = $1`, pgUUID(stu.ID)).Scan(&existingCount); err != nil {
			return fmt.Errorf("check placements for %s: %w", stu.Email, err)
		}
		if existingCount > 0 {
			continue
		}

		if spec.priorGroupKey != "" {
			priorGrp := groups[spec.priorGroupKey]
			targetGrp := groups[spec.currentGroupKey]
			if priorGrp.LifecycleState != academic.LifecycleOpen || targetGrp.LifecycleState != academic.LifecycleOpen {
				continue
			}
			startedAt := now.AddDate(0, 0, -spec.priorDaysAgo)
			if _, err := d.academicSvc.CreateInitialPlacement(ctx, stu.ID, priorGrp.ID, startedAt, nil); err != nil {
				return fmt.Errorf("create prior placement for %s: %w", stu.Email, err)
			}
			transitionAt := now.AddDate(0, 0, -spec.transitionDays)
			if _, err := d.academicSvc.TransitionPlacement(ctx, stu.ID, targetGrp.ID, transitionAt, nil); err != nil {
				return fmt.Errorf("transition placement for %s: %w", stu.Email, err)
			}
			continue
		}

		currGrp := groups[spec.currentGroupKey]
		if currGrp.LifecycleState != academic.LifecycleOpen {
			continue
		}
		startedAt := now.AddDate(0, 0, -spec.priorDaysAgo)
		if _, err := d.academicSvc.CreateInitialPlacement(ctx, stu.ID, currGrp.ID, startedAt, nil); err != nil {
			return fmt.Errorf("create initial placement for %s: %w", stu.Email, err)
		}
		if spec.concludeAfter {
			concludedAt := now.AddDate(0, 0, -spec.concludedDaysAgo)
			if _, err := d.academicSvc.ConcludePlacement(ctx, stu.ID, concludedAt); err != nil {
				return fmt.Errorf("conclude placement for %s: %w", stu.Email, err)
			}
		}
	}
	return nil
}

func (d *seedDeps) closePastAcademicGroups(ctx context.Context, closeAt map[string]time.Time) error {
	for idStr, effectiveTo := range closeAt {
		gid, err := uuid.Parse(idStr)
		if err != nil {
			return err
		}
		if _, err := d.academicSvc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gid}, true, &effectiveTo); err != nil {
			return fmt.Errorf("close past academic group %s: %w", idStr, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureSubBatches(
	ctx context.Context,
	admin auth.SessionPrincipal,
	people map[string]person.PersonSummary,
	groups map[string]academic.AcademicGroup,
) (map[string]map[string]academic.AcademicSubBatch, error) {
	specs := []struct {
		groupKey    string
		assignments map[string][]string
	}{
		{
			groupKey: "eng_aiml_s4_a",
			assignments: map[string][]string{
				"A1": {"stu_aarav", "stu_diya", "stu_kabir"},
				"A2": {"stu_ishita", "stu_reyansh"},
			},
		},
		{
			groupKey: "eng_aiml_s4_b",
			assignments: map[string][]string{
				"B1": {"stu_tanvi", "stu_dev"},
				"B2": {"stu_nisha"},
			},
		},
	}

	assignAt := time.Now().UTC().AddDate(0, 0, -100)
	out := make(map[string]map[string]academic.AcademicSubBatch, len(specs))
	for _, spec := range specs {
		grp := groups[spec.groupKey]
		existingList, err := d.academicSvc.ListSubBatches(ctx, admin, grp.Slug)
		if err != nil {
			return nil, fmt.Errorf("list sub-batches for %s: %w", spec.groupKey, err)
		}
		byName := make(map[string]academic.AcademicSubBatch, len(existingList))
		for _, sb := range existingList {
			byName[sb.Name] = sb
		}

		items := make([]academic.SubBatchAssignmentItem, 0)
		for sbName, stuKeys := range spec.assignments {
			sb, exists := byName[sbName]
			if !exists {
				created, cErr := d.academicSvc.CreateSubBatch(ctx, grp.Slug, sbName)
				if cErr != nil {
					return nil, fmt.Errorf("create sub-batch %s/%s: %w", spec.groupKey, sbName, cErr)
				}
				sb = created
				byName[sbName] = sb
			}
			sbID := sb.ID
			for _, sk := range stuKeys {
				items = append(items, academic.SubBatchAssignmentItem{
					StudentID:  people[sk].ID,
					SubBatchID: &sbID,
				})
			}
		}

		if len(items) > 0 {
			if _, err := d.academicSvc.AssignSubBatchMemberships(ctx, grp.Slug, items, &assignAt); err != nil {
				return nil, fmt.Errorf("assign sub-batches for %s: %w", spec.groupKey, err)
			}
		}
		out[spec.groupKey] = byName
	}
	return out, nil
}

func (d *seedDeps) ensureGuestAllocations(ctx context.Context, people map[string]person.PersonSummary, groups map[string]academic.AcademicGroup) error {
	allocations := []struct {
		groupKeys     []string
		instructorKey string
	}{
		{groupKeys: []string{"eng_aiml_s4_a", "eng_cse_s6_a"}, instructorKey: "guest_rohan"},
		{groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_phd_aiml"}, instructorKey: "guest_neha"},
		{groupKeys: []string{"sci_cse_s4_a", "sci_cse_s4_b"}, instructorKey: "dual_aditya"},
	}
	for _, alloc := range allocations {
		gIDs := make([]uuid.UUID, 0, len(alloc.groupKeys))
		for _, k := range alloc.groupKeys {
			gIDs = append(gIDs, groups[k].ID)
		}
		if _, err := d.academicSvc.BulkAssignInstructors(ctx, gIDs, []uuid.UUID{people[alloc.instructorKey].ID}); err != nil {
			return fmt.Errorf("allocate guest instructor %s: %w", alloc.instructorKey, err)
		}
	}
	return nil
}

func (d *seedDeps) ensureSubjects(ctx context.Context, admin auth.SessionPrincipal, groups map[string]academic.AcademicGroup) (map[string]academic.Subject, error) {
	specs := []subjectSeedSpec{
		{
			code:      "203105201",
			name:      "Data Structures & Algorithms",
			groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_cs_s4_a", "sci_cse_s4_a", "sci_cse_s4_b"},
		},
		{
			code:      "203105204",
			name:      "Database Management Systems",
			groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "sci_cse_s4_a", "sci_cse_s4_b"},
		},
		{
			code:      "203105209",
			name:      "Operating Systems & Linux Internals",
			groupKeys: []string{"eng_aiml_s4_a", "eng_cs_s4_a", "eng_it_s2_a"},
		},
		{
			code:      "303105302",
			name:      "Applied Machine Learning",
			groupKeys: []string{"eng_aiml_s4_a", "eng_aiml_s4_b", "eng_cse_s6_a", "eng_phd_aiml"},
		},
		{
			code:      "303105310",
			name:      "Distributed Systems & Cloud Architecture",
			groupKeys: []string{"eng_cse_s6_a", "eng_phd_aiml"},
		},
		{
			code:      "203105105",
			name:      "Computer Organization & C Programming",
			groupKeys: []string{"eng_it_s2_a", "eng_aiml_s1_next", "sci_cse_s1_next"},
		},
		{
			code:      "402101201",
			name:      "Corporate Finance & Fintech Systems",
			groupKeys: []string{"biz_mba_s2_a", "biz_bba_s4_a"},
		},
		{
			code:      "501101202",
			name:      "Pharmacology & Clinical Therapeutics I",
			groupKeys: []string{"pharm_bpharm_s2_a"},
		},
	}

	out := make(map[string]academic.Subject, len(specs))
	for _, spec := range specs {
		subj, err := d.academicSvc.CreateSubject(ctx, spec.code, spec.name)
		if err != nil {
			if apiErr, ok := academic.AsError(err); ok && apiErr.Code == academic.ErrCodeSubjectAlreadyExists {
				existing, listErr := d.academicSvc.ListSubjects(ctx, admin, academic.ListSubjectsFilter{Query: spec.code})
				if listErr != nil {
					return nil, fmt.Errorf("list subject %s: %w", spec.code, listErr)
				}
				var matched *academic.Subject
				for i := range existing {
					if strings.EqualFold(existing[i].SubjectCode, spec.code) {
						matched = &existing[i]
						break
					}
				}
				if matched == nil {
					return nil, fmt.Errorf("existing subject %s not found", spec.code)
				}
				subj = *matched
			} else {
				return nil, fmt.Errorf("create subject %s: %w", spec.code, err)
			}
		}

		gIDs := make([]uuid.UUID, 0, len(spec.groupKeys))
		for _, k := range spec.groupKeys {
			gIDs = append(gIDs, groups[k].ID)
		}
		if _, err := d.academicSvc.MapSubjectToGroups(ctx, subj.ID, gIDs); err != nil {
			return nil, fmt.Errorf("map subject %s to groups: %w", spec.code, err)
		}
		out[spec.code] = subj
	}
	return out, nil
}

func (d *seedDeps) ensureSpecialGroups(ctx context.Context, admin auth.SessionPrincipal, people map[string]person.PersonSummary) (map[string]academic.SpecialGroup, error) {
	now := time.Now().UTC()
	specs := []specialGroupSeedSpec{
		{
			key:            "sg_tp_cell",
			name:           "Training & Placement Cell (T&P) — 2027/2028",
			description:    "Cross-cohort technical interview preparation, systems design workshops, and placement readiness for ENG, SCI, and BIZ cohorts.",
			memberKeys:     []string{"stu_aarav", "stu_diya", "stu_kabir", "stu_vivek", "stu_riya", "stu_harsh", "stu_mehak"},
			instructorKeys: []string{"fac_arjun", "guest_rohan", "dual_aditya"},
		},
		{
			key:            "sg_nep_ethics",
			name:           "NEP 2020 Open Elective: AI Ethics & Governance",
			description:    "Multidisciplinary open elective exploring algorithmic fairness, privacy regulation, and institutional AI model governance.",
			memberKeys:     []string{"stu_ishita", "stu_tanvi", "stu_sneha", "stu_rohit", "stu_pooja", "dual_aditya"},
			instructorKeys: []string{"fac_priya", "guest_neha"},
		},
		{
			key:            "sg_winter_bootcamp",
			name:           "Winter Cloud & Systems Bootcamp 2025",
			description:    "Archived intensive winter cohort covering container orchestration, observability, and PostgreSQL performance tuning.",
			memberKeys:     []string{"stu_aarav", "stu_riya", "stu_siddharth"},
			instructorKeys: []string{"fac_vikram", "guest_rohan"},
			closed:         true,
		},
	}

	out := make(map[string]academic.SpecialGroup, len(specs))
	for _, spec := range specs {
		effFrom := academic.NormalizeDate(now.AddDate(0, -3, 0))
		if spec.closed {
			effFrom = academic.NormalizeDate(now.AddDate(0, -8, 0))
		}

		desc := spec.description
		// Create open first so AddSpecialGroupMembers succeeds before closing historical cohorts.
		sg, err := d.academicSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
			Name:          spec.name,
			Description:   &desc,
			EffectiveFrom: effFrom,
		})
		if err != nil {
			if apiErr, ok := academic.AsError(err); ok && apiErr.Code == academic.ErrCodeSpecialGroupAlreadyExists {
				existing, listErr := d.academicSvc.ListSpecialGroups(ctx, admin, academic.LifecycleAll, spec.name)
				if listErr != nil {
					return nil, fmt.Errorf("list special group %s: %w", spec.name, listErr)
				}
				var matched *academic.SpecialGroup
				for i := range existing {
					if strings.EqualFold(existing[i].Name, spec.name) {
						matched = &existing[i]
						break
					}
				}
				if matched == nil {
					return nil, fmt.Errorf("existing special group %s not found", spec.name)
				}
				sg = *matched
			} else {
				return nil, fmt.Errorf("create special group %s: %w", spec.key, err)
			}
		}

		if sg.LifecycleState == academic.LifecycleClosed {
			detail, detailErr := d.academicSvc.GetSpecialGroupBySlug(ctx, admin, sg.Slug)
			if detailErr != nil {
				return nil, fmt.Errorf("load special group %s: %w", spec.key, detailErr)
			}
			if len(detail.Members) == 0 {
				reopened, reopenErr := d.academicSvc.UpdateSpecialGroup(ctx, sg.Slug, academic.UpdateSpecialGroupInput{
					ClearEffectiveTo: true,
					ClearClosedAt:    true,
				})
				if reopenErr != nil {
					return nil, fmt.Errorf("reopen empty special group %s: %w", spec.key, reopenErr)
				}
				sg = reopened
			}
		}

		if sg.LifecycleState != academic.LifecycleClosed {
			memberIDs := make([]uuid.UUID, 0, len(spec.memberKeys))
			for _, mk := range spec.memberKeys {
				memberIDs = append(memberIDs, people[mk].ID)
			}
			if _, err := d.academicSvc.AddSpecialGroupMembers(ctx, sg.Slug, memberIDs); err != nil {
				return nil, fmt.Errorf("add members to %s: %w", spec.key, err)
			}

			instIDs := make([]uuid.UUID, 0, len(spec.instructorKeys))
			for _, ik := range spec.instructorKeys {
				instIDs = append(instIDs, people[ik].ID)
			}
			if _, err := d.academicSvc.AddSpecialGroupInstructors(ctx, sg.Slug, instIDs); err != nil {
				return nil, fmt.Errorf("allocate instructors to %s: %w", spec.key, err)
			}
		}

		if spec.closed && sg.LifecycleState != academic.LifecycleClosed {
			dClosed := academic.NormalizeDate(now.AddDate(0, -2, 0))
			closedSG, closeErr := d.academicSvc.UpdateSpecialGroup(ctx, sg.Slug, academic.UpdateSpecialGroupInput{
				EffectiveTo: &dClosed,
				CloseNow:    true,
			})
			if closeErr != nil {
				return nil, fmt.Errorf("close special group %s: %w", spec.key, closeErr)
			}
			sg = closedSG
		}

		out[spec.key] = sg
	}
	return out, nil
}

func (d *seedDeps) ensureSessions(
	ctx context.Context,
	admin auth.SessionPrincipal,
	people map[string]person.PersonSummary,
	groups map[string]academic.AcademicGroup,
	subBatches map[string]map[string]academic.AcademicSubBatch,
	specialGroups map[string]academic.SpecialGroup,
	subjects map[string]academic.Subject,
) error {
	specs := []sessionSeedSpec{
		{
			title:           "DSA Lab A1: Pointer & Heap Trace",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a"},
			subBatchName:    "A1",
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 7,
			endedHoursAgo:   5,
			textBlocks: []string{
				"## Lab A1 Notes\n\n- Verified pointer arithmetic and min-heap sift-down invariants on 16-element test vectors.",
			},
		},
		{
			title:           "DSA Lab A2: Priority Queue Benchmarks",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a"},
			subBatchName:    "A2",
			instructorKey:   "guest_rohan",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 7,
			endedHoursAgo:   5,
			textBlocks: []string{
				"## Lab A2 Notes\n\n- Benchmarked binary heap vs 4-ary heap extract-min throughput across 100k keys.",
			},
		},
		{
			title:           "Applied ML Lab B1: Calibration & ROC Curves",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			subBatchName:    "B1",
			instructorKey:   "fac_priya",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Lab B1 Live Checklist\n\n- Plot reliability diagrams using `calibration_curve(..., n_bins=10)`.",
			},
		},
		{
			title:           "Applied ML Lab B2: Feature Permutation Drill",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			subBatchName:    "B2",
			instructorKey:   "guest_neha",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Lab B2 Live Checklist\n\n- Compare permutation importance variance under correlated feature pairs.",
			},
		},
		{
			title:           "Trees, Heaps & Priority Queues — Combined Lecture 12",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a", "sci_cse_s4_a"},
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Lecture Agenda\n\n- Binary heap representation using zero-indexed arrays (`parent = (i - 1) / 2`)\n- Bottom-up `heapify` in `O(n)` time vs repeated insertion in `O(n log n)`\n- Priority queue applications: Dijkstra shortest paths and K-way external merge\n\n| Operation | Binary Heap | Sorted Array | Unsorted List |\n| :--- | :--- | :--- | :--- |\n| `peek-min` | `O(1)` | `O(1)` | `O(n)` |\n| `insert` | `O(log n)` | `O(n)` | `O(1)` |\n| `extract-min` | `O(log n)` | `O(1)` | `O(n)` |",
				"### In-Class Walkthrough\n\nReview `heap_lab_starter.c` in the **Lab_Exercises** section below before starting the 20-minute pair trace.",
			},
			sections: []materialSectionSpec{
				{
					name: "Lecture Slides",
					files: []materialFileSpec{
						{
							filename:    "lecture-12-heaps-priority-queues.pdf",
							contentType: "application/pdf",
							content:     buildMinimalPDF("Lecture 12: Heaps & Priority Queues", "ENG & SCI Combined CSE S4 | 203105201 Data Structures & Algorithms"),
						},
					},
				},
				{
					name: "Lab Exercises",
					files: []materialFileSpec{
						{
							filename:    "heap_lab_starter.c",
							contentType: "text/plain; charset=utf-8",
							content:     []byte("#include <stdio.h>\n\nvoid sift_down(int arr[], int n, int idx) {\n    int smallest = idx;\n    int left = 2 * idx + 1;\n    int right = 2 * idx + 2;\n    if (left < n && arr[left] < arr[smallest]) smallest = left;\n    if (right < n && arr[right] < arr[smallest]) smallest = right;\n    if (smallest != idx) {\n        int tmp = arr[idx];\n        arr[idx] = arr[smallest];\n        arr[smallest] = tmp;\n        sift_down(arr, n, smallest);\n    }\n}\n"),
						},
						{
							filename:    "practice-problems.md",
							contentType: "text/markdown; charset=utf-8",
							content:     []byte("# Heap Practice Problems\n\n1. Merge `k` sorted linked lists using a min-heap of size `k`.\n2. Find the running median of an integer stream in `O(log n)` per element.\n3. Verify why Floyd's bottom-up build runs in linear `O(n)` time.\n"),
						},
					},
				},
			},
		},
		{
			title:           "System Design Mock Interview & Linux Production Triage",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_tp_cell"},
			instructorKey:   "guest_rohan",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Production Incident Drill\n\n1. Diagnose high `iowait` and `pg_stat_activity` lock contention under burst writes.\n2. Design a bounded backpressure queue with idempotent retry keys.\n\n- [x] Pre-read: Linux `ss`, `pidstat`, and `EXPLAIN (ANALYZE, BUFFERS)` cheat sheet\n- [ ] Live whiteboard architecture review (groups of 3)",
			},
			sections: []materialSectionSpec{
				{
					name: "Case Studies",
					files: []materialFileSpec{
						{
							filename:    "triage-checklist.md",
							contentType: "text/markdown; charset=utf-8",
							content:     []byte("# Linux & PostgreSQL Triage Checklist\n\n- `uptime` and load average vs CPU core count\n- `vmstat 1` for run queue & context switches\n- `SELECT pid, state, wait_event_type, query FROM pg_stat_activity WHERE state <> 'idle';`\n"),
						},
					},
				},
			},
		},
		{
			title:           "Gradient Boosting & Feature Attribution Lab",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			instructorKey:   "fac_priya",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 5,
			endedHoursAgo:   3,
			textBlocks: []string{
				"## Lab Summary\n\nCompared `HistGradientBoostingClassifier` against logistic regression baselines on calibrated validation splits.\n\n- Watch out for target leakage when computing out-of-fold encodings.\n- Inspect permutation importance before interpreting tree split counts.",
			},
			sections: []materialSectionSpec{
				{
					name: "Datasets & Scripts",
					files: []materialFileSpec{
						{
							filename:    "baseline_metrics.csv",
							contentType: "text/csv; charset=utf-8",
							content:     []byte("model,roc_auc,pr_auc,log_loss\nlogistic_l2,0.812,0.684,0.441\nrandom_forest,0.859,0.742,0.382\ngradient_boosting,0.887,0.791,0.334\n"),
						},
						{
							filename:    "evaluate_splits.py",
							contentType: "text/x-python; charset=utf-8",
							content:     []byte("def stratified_summary(y_true, y_prob):\n    positives = sum(y_true)\n    return {\"count\": len(y_true), \"positives\": positives}\n"),
						},
					},
				},
			},
		},
		{
			title:           "UPI Settlement Rails & Payment Risk Modeling",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "402101201",
			groupKeys:       []string{"biz_mba_s2_a"},
			instructorKey:   "fac_ananya",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 10,
			endedHoursAgo:   8,
			textBlocks: []string{
				"## Session Takeaways\n\n- Real-time NPCI settlement windows, reconciliation ledgers, and disputed transaction chargeback SLAs.\n- Quantifying false-positive friction cost vs fraud loss exposure.",
			},
			sections: []materialSectionSpec{
				{
					name: "Case Handouts",
					files: []materialFileSpec{
						{
							filename:    "upi-settlement-flow.pdf",
							contentType: "application/pdf",
							content:     buildMinimalPDF("UPI Settlement & Reconciliation Architecture", "BIZ MBA Finance (Fintech) S2 | 402101201"),
						},
					},
				},
			},
		},
		{
			title:           "Raft Consensus & Replicated State Machines",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105310",
			groupKeys:       []string{"eng_cse_s6_a"},
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 98,
			endedHoursAgo:   96,
			textBlocks: []string{
				"## Consensus Invariants\n\n1. **Election Safety:** At most one leader can be elected in a given term.\n2. **Log Matching:** If two logs contain an entry with the same index and term, all preceding entries match.\n3. **Leader Completeness:** Committed entries are present in all future leaders' logs.",
				"### Assigned Reading\n\nRead Sections 5.1–5.4 of the Raft paper and trace the split-vote recovery scenario in the notes PDF.",
			},
			sections: []materialSectionSpec{
				{
					name: "Lecture Notes",
					files: []materialFileSpec{
						{
							filename:    "raft-consensus-notes.pdf",
							contentType: "application/pdf",
							content:     buildMinimalPDF("Raft Consensus & Log Replication", "ENG B.Tech CSE S6 | 303105310 Distributed Systems"),
						},
						{
							filename:    "raft-state-transitions.md",
							contentType: "text/markdown; charset=utf-8",
							content:     []byte("# Raft State Transitions\n\n- `Follower -> Candidate`: election timeout elapses without valid `AppendEntries` RPC.\n- `Candidate -> Leader`: receives votes from strict majority `(N / 2) + 1`.\n- `Any -> Follower`: observes higher `currentTerm`.\n"),
						},
					},
				},
			},
		},
		{
			title:           "Algorithmic Fairness & Model Cards Workshop",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_nep_ethics"},
			instructorKey:   "guest_neha",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 242,
			endedHoursAgo:   240,
			textBlocks: []string{
				"## Workshop Deliverables\n\nEach interdisciplinary team drafted a 1-page Model Card documenting intended use cases, subgroup error rates, and out-of-scope deployments.",
			},
			sections: []materialSectionSpec{
				{
					name: "Templates",
					files: []materialFileSpec{
						{
							filename:    "model-card-template.md",
							contentType: "text/markdown; charset=utf-8",
							content:     []byte("# Institutional Model Card Template\n\n## Model Details\n- Owner & Version:\n- Intended Use:\n- Prohibited Uses:\n\n## Subgroup Evaluation\n- Calibration across cohorts:\n"),
						},
					},
				},
			},
		},
		{
			title:           "Pharmacokinetics: First-Order Absorption & Bioavailability",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "501101202",
			groupKeys:       []string{"pharm_bpharm_s2_a"},
			instructorKey:   "fac_sanjay",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 338,
			endedHoursAgo:   336,
			textBlocks: []string{
				"## Key Equations\n\n- Area Under the Curve (`AUC_0_inf`) estimation via linear-up / log-down trapezoidal rule.\n- Oral bioavailability `F = (AUC_oral * Dose_IV) / (AUC_IV * Dose_oral)`.",
			},
			sections: []materialSectionSpec{
				{
					name: "Lab Reference",
					files: []materialFileSpec{
						{
							filename:    "pk-plasma-concentration.csv",
							contentType: "text/csv; charset=utf-8",
							content:     []byte("time_hr,conc_mg_l\n0.0,0.00\n0.5,2.40\n1.0,4.85\n2.0,6.10\n4.0,4.20\n8.0,1.95\n12.0,0.88\n"),
						},
					},
				},
			},
		},
	}

	existingSessions, err := d.sessionSvc.ListSessions(ctx, admin, session.ListSessionsFilter{Limit: 200})
	if err != nil {
		return fmt.Errorf("list existing sessions: %w", err)
	}
	existingByTitle := make(map[string]session.SessionSummary, len(existingSessions.Items))
	for _, s := range existingSessions.Items {
		existingByTitle[strings.ToLower(strings.TrimSpace(s.Title))] = s
	}

	// Seed and end historical (ENDED/LOCKED) sessions before creating LIVE sessions
	// so whole-cohort historical sessions are not blocked by GROUP_ALREADY_LIVE.
	for _, wantLive := range []bool{false, true} {
		for _, spec := range specs {
			if (spec.targetState == session.LifecycleLive) != wantLive {
				continue
			}
			if _, exists := existingByTitle[strings.ToLower(strings.TrimSpace(spec.title))]; exists {
				continue
			}

			inst := people[spec.instructorKey]
			instRole := auth.RoleFaculty
			for _, r := range inst.Roles {
				if r == auth.RoleGuestInstructor && instRole != auth.RoleFaculty {
					instRole = auth.RoleGuestInstructor
				}
				if r == auth.RoleFaculty {
					instRole = auth.RoleFaculty
					break
				}
			}
			if len(inst.Roles) > 0 && instRole == auth.RoleFaculty {
				hasFaculty := false
				for _, r := range inst.Roles {
					if r == auth.RoleFaculty {
						hasFaculty = true
						break
					}
				}
				if !hasFaculty {
					instRole = inst.Roles[0]
				}
			}

			actor := auth.SessionPrincipal{
				PersonID:   inst.ID,
				Name:       inst.Name,
				Email:      inst.Email,
				ActiveRole: instRole,
			}

			input := session.CreateSessionInput{
				Title:     spec.title,
				GroupType: spec.groupType,
			}
			if spec.groupType == session.GroupTypeAcademic {
				subj := subjects[spec.subjectCode]
				input.SubjectID = &subj.ID
				for _, gk := range spec.groupKeys {
					input.AcademicGroupIDs = append(input.AcademicGroupIDs, groups[gk].ID)
				}
				if spec.subBatchName != "" && len(spec.groupKeys) == 1 {
					sb := subBatches[spec.groupKeys[0]][spec.subBatchName]
					sbID := sb.ID
					input.SubBatchID = &sbID
				}
			} else {
				for _, gk := range spec.groupKeys {
					input.SpecialGroupIDs = append(input.SpecialGroupIDs, specialGroups[gk].ID)
				}
			}

			created, err := d.sessionSvc.CreateSession(ctx, actor, input)
			if err != nil {
				return fmt.Errorf("create session %q: %w", spec.title, err)
			}

			for _, block := range spec.textBlocks {
				if _, err := d.sessionSvc.CreateTextBlock(ctx, actor, created.Slug, block); err != nil {
					return fmt.Errorf("create text block on %q: %w", spec.title, err)
				}
			}

			for _, secSpec := range spec.sections {
				sec, err := d.sessionSvc.CreateMaterialSection(ctx, actor, created.Slug, secSpec.name)
				if err != nil {
					return fmt.Errorf("create material section %q on %q: %w", secSpec.name, spec.title, err)
				}
				for _, fSpec := range secSpec.files {
					if err := d.uploadMaterialFile(ctx, actor, created.ID, sec.ID, fSpec); err != nil {
						return fmt.Errorf("upload %q on %q: %w", fSpec.filename, spec.title, err)
					}
				}
			}

			if spec.targetState == session.LifecycleEnded || spec.targetState == session.LifecycleLocked {
				if _, err := d.sessionSvc.EndSession(ctx, actor, created.Slug); err != nil {
					return fmt.Errorf("end session %q: %w", spec.title, err)
				}
				startedAt := time.Now().UTC().Add(-time.Duration(spec.startedHoursAgo) * time.Hour)
				endedAt := time.Now().UTC().Add(-time.Duration(spec.endedHoursAgo) * time.Hour)
				if _, err := d.pool.Exec(ctx,
					`UPDATE teaching_sessions SET started_at = $2, ended_at = $3, updated_at = $3 WHERE id = $1`,
					pgUUID(created.ID),
					pgtype.Timestamptz{Time: startedAt, Valid: true},
					pgtype.Timestamptz{Time: endedAt, Valid: true},
				); err != nil {
					return fmt.Errorf("backdate session timestamps %q: %w", spec.title, err)
				}
			} else if spec.startedHoursAgo > 0 {
				startedAt := time.Now().UTC().Add(-time.Duration(spec.startedHoursAgo) * time.Hour)
				if _, err := d.pool.Exec(ctx,
					`UPDATE teaching_sessions SET started_at = $2 WHERE id = $1`,
					pgUUID(created.ID),
					pgtype.Timestamptz{Time: startedAt, Valid: true},
				); err != nil {
					return fmt.Errorf("adjust live session started_at %q: %w", spec.title, err)
				}
			}
		}
	}

	return nil
}

func (d *seedDeps) uploadMaterialFile(ctx context.Context, actor auth.SessionPrincipal, sessionID, sectionID uuid.UUID, spec materialFileSpec) error {
	sum := sha256.Sum256(spec.content)
	shaHex := hex.EncodeToString(sum[:])

	presigned, err := d.storageSvc.PresignUpload(ctx, actor, storage.PresignUploadInput{
		SessionID:         sessionID,
		MaterialSectionID: &sectionID,
		Filename:          spec.filename,
		ContentType:       spec.contentType,
		SizeBytes:         int64(len(spec.content)),
		SHA256Hex:         shaHex,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, presigned.UploadURL, bytes.NewReader(spec.content))
	if err != nil {
		return fmt.Errorf("build s3 put request: %w", err)
	}
	req.ContentLength = int64(len(spec.content))
	req.Header.Set("Content-Type", spec.contentType)

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("put object to minio: %w", err)
	}
	_, copyErr := io.Copy(io.Discard, resp.Body)
	closeErr := resp.Body.Close()
	if copyErr != nil {
		return fmt.Errorf("drain s3 put response: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close s3 put response: %w", closeErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("minio put returned unexpected status %d", resp.StatusCode)
	}

	if _, err := d.storageSvc.CompleteUpload(ctx, actor, presigned.FileID); err != nil {
		return fmt.Errorf("complete upload: %w", err)
	}
	return nil
}

func (d *seedDeps) ensureAuditLogs(ctx context.Context, admin auth.SessionPrincipal, groupCount, personCount, subjectCount int) error {
	existing, err := d.auditRec.List(ctx, audit.ListFilter{Limit: 10})
	if err != nil {
		return fmt.Errorf("check audit logs: %w", err)
	}
	if existing.Total >= 5 {
		return nil
	}

	entries := []audit.Entry{
		{
			ActorID:         &admin.PersonID,
			ActorName:       admin.Name,
			ActorEmail:      admin.Email,
			ActorActiveRole: string(admin.ActiveRole),
			Operation:       "academic_hierarchy.update",
			TargetType:      "academic_hierarchy",
			TargetID:        "institutional-7-tier",
			Outcome:         audit.OutcomeSuccess,
			Metadata:        map[string]any{"levels": 7, "source": "cmd/seed"},
		},
		{
			ActorID:         &admin.PersonID,
			ActorName:       admin.Name,
			ActorEmail:      admin.Email,
			ActorActiveRole: string(admin.ActiveRole),
			Operation:       "academic_group.batch_create",
			TargetType:      "academic_group",
			TargetID:        "seed-cohorts",
			Outcome:         audit.OutcomeSuccess,
			Metadata:        map[string]any{"groups_seeded": groupCount},
		},
		{
			ActorID:         &admin.PersonID,
			ActorName:       admin.Name,
			ActorEmail:      admin.Email,
			ActorActiveRole: string(admin.ActiveRole),
			Operation:       "person.seed_directory",
			TargetType:      "person",
			TargetID:        "institutional-roster",
			Outcome:         audit.OutcomeSuccess,
			Metadata:        map[string]any{"people_seeded": personCount},
		},
		{
			ActorID:         &admin.PersonID,
			ActorName:       admin.Name,
			ActorEmail:      admin.Email,
			ActorActiveRole: string(admin.ActiveRole),
			Operation:       "subject.bulk_map",
			TargetType:      "subject",
			TargetID:        "curriculum-mappings",
			Outcome:         audit.OutcomeSuccess,
			Metadata:        map[string]any{"subjects_seeded": subjectCount},
		},
		{
			ActorID:         &admin.PersonID,
			ActorName:       admin.Name,
			ActorEmail:      admin.Email,
			ActorActiveRole: string(admin.ActiveRole),
			Operation:       "teaching_session.seed",
			TargetType:      "teaching_session",
			TargetID:        "sample-sessions",
			Outcome:         audit.OutcomeSuccess,
			Metadata:        map[string]any{"states": []string{"LIVE", "ENDED", "LOCKED"}},
		},
	}

	for _, e := range entries {
		if _, err := d.auditRec.Record(ctx, e); err != nil {
			return fmt.Errorf("record audit log %s: %w", e.Operation, err)
		}
	}
	return nil
}

func tiersMap(institute, degree, branch, specialization, batch, term, division string) map[string]*string {
	opt := func(v string) *string {
		if strings.TrimSpace(v) == "" {
			return nil
		}
		s := v
		return &s
	}
	return map[string]*string{
		"institute":      opt(institute),
		"degree":         opt(degree),
		"branch":         opt(branch),
		"specialization": opt(specialization),
		"batch":          opt(batch),
		"term":           opt(term),
		"division":       opt(division),
	}
}

func buildMinimalPDF(title, subtitle string) []byte {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, "(", `\(`)
		s = strings.ReplaceAll(s, ")", `\)`)
		return s
	}

	stream := fmt.Sprintf("BT\n/F1 18 Tf\n72 720 Td\n(%s) Tj\n0 -28 Td\n/F1 11 Tf\n(%s) Tj\nET\n", esc(title), esc(subtitle))

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 0, 5)

	writeObj := func(obj string) {
		offsets = append(offsets, buf.Len())
		buf.WriteString(obj)
	}

	writeObj("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	writeObj("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	writeObj("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n")
	writeObj(fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(stream), stream))
	writeObj("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n")

	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(offsets)+1)
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefOffset)
	return buf.Bytes()
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func printSummary(admin person.PersonSummary, seedPassword string, personCount, groupCount, specialGroupCount, subjectCount int) {
	fmt.Printf("Seed complete:\n")
	fmt.Printf("  People:          %d (+ bootstrap admin %s)\n", personCount, admin.Email)
	fmt.Printf("  Academic groups: %d\n", groupCount)
	fmt.Printf("  Special groups:  %d\n", specialGroupCount)
	fmt.Printf("  Subjects:        %d\n", subjectCount)
	fmt.Printf("\nSample sign-in accounts (password for seeded accounts: %s):\n", seedPassword)
	fmt.Printf("  ADMIN:            %s (use configured BOOTSTRAP_ADMIN_PASSWORD)\n", admin.Email)
	fmt.Printf("  ADMIN+MANAGEMENT: kavita.deshmukh@demo.example.edu\n")
	fmt.Printf("  MANAGEMENT:       rajesh.nair@demo.example.edu\n")
	fmt.Printf("  FACULTY:          arjun.mehta@demo.example.edu\n")
	fmt.Printf("  GUEST_INSTRUCTOR: rohan.kapoor@demo.example.edu\n")
	fmt.Printf("  DUAL (STU+GUEST): aditya.rao@demo.example.edu\n")
	fmt.Printf("  STUDENT:          2403031050001@demo.example.edu\n")
}
