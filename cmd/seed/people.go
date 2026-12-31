package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
)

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

func (d *seedDeps) ensurePeople(ctx context.Context, adminID uuid.UUID) (map[string]person.PersonSummary, error) {
	specs := buildPeopleSeedSpecs()

	hashed, err := auth.HashPassword(d.password)
	if err != nil {
		return nil, fmt.Errorf("hash seed password: %w", err)
	}

	existingList, err := d.personSvc.ListPeople(ctx, "", "")
	if err != nil {
		return nil, fmt.Errorf("preload existing people: %w", err)
	}
	existingByEmail := make(map[string]person.PersonSummary, len(existingList))
	for i := range existingList {
		existingByEmail[strings.ToLower(strings.TrimSpace(existingList[i].Email))] = existingList[i]
	}

	out := make(map[string]person.PersonSummary, len(specs))
	for _, spec := range specs {
		summary, err := d.ensureOnePerson(ctx, adminID, spec, hashed, existingByEmail)
		if err != nil {
			return nil, err
		}
		out[spec.key] = summary
	}
	return out, nil
}

func (d *seedDeps) ensureOnePerson(
	ctx context.Context,
	adminID uuid.UUID,
	spec personSeedSpec,
	hashed string,
	existingByEmail map[string]person.PersonSummary,
) (person.PersonSummary, error) {
	if existing, ok := existingByEmail[strings.ToLower(strings.TrimSpace(spec.email))]; ok {
		if err := d.ensurePersonPasswordIfUnset(ctx, existing.ID, hashed); err != nil {
			return person.PersonSummary{}, err
		}
		return existing, nil
	}

	created, createErr := d.personSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:             spec.name,
		Email:            spec.email,
		Phone:            optionalStringPtr(spec.phone),
		Roles:            spec.roles,
		EnrollmentNumber: optionalStringPtr(spec.enrollmentNumber),
		EmployeeID:       optionalStringPtr(spec.employeeID),
	})
	if createErr != nil {
		return person.PersonSummary{}, fmt.Errorf("create person %s: %w", spec.email, createErr)
	}
	if err := d.queries.UpdatePersonPasswordHash(ctx, db.UpdatePersonPasswordHashParams{
		ID:           pgutil.UUID(created.ID),
		PasswordHash: &hashed,
	}); err != nil {
		return person.PersonSummary{}, fmt.Errorf("set password for %s: %w", spec.email, err)
	}
	if spec.deactivate {
		deact, deactErr := d.personSvc.DeactivatePerson(ctx, adminID, auth.RoleAdmin, created.ID)
		if deactErr != nil {
			return person.PersonSummary{}, fmt.Errorf("deactivate %s: %w", spec.email, deactErr)
		}
		return deact, nil
	}
	return created, nil
}

func optionalStringPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func (d *seedDeps) ensurePersonPasswordIfUnset(ctx context.Context, personID uuid.UUID, hashed string) error {
	details, err := d.queries.GetPersonDetailsByID(ctx, pgutil.UUID(personID))
	if err != nil {
		return fmt.Errorf("inspect person password %s: %w", personID, err)
	}
	if !details.HasPassword {
		if err := d.queries.UpdatePersonPasswordHash(ctx, db.UpdatePersonPasswordHashParams{
			ID:           pgutil.UUID(personID),
			PasswordHash: &hashed,
		}); err != nil {
			return fmt.Errorf("set missing password %s: %w", personID, err)
		}
	}
	return nil
}

func buildPeopleSeedSpecs() []personSeedSpec {
	staff := buildStaffAndDualSeedSpecs()
	coreStudents := buildCoreStudentSeedSpecs()
	extraStudents := buildExtraStudentSeedSpecs()
	out := make([]personSeedSpec, 0, len(staff)+len(coreStudents)+len(extraStudents))
	out = append(out, staff...)
	out = append(out, coreStudents...)
	out = append(out, extraStudents...)
	return out
}

func buildStaffAndDualSeedSpecs() []personSeedSpec {
	return []personSeedSpec{
		// Admin + Management
		{key: "admin_registrar", name: "Dr. Kavita Deshmukh", email: "kavita.deshmukh@demo.example.edu", phone: "+91-2668-260301", roles: []auth.Role{auth.RoleAdmin, auth.RoleManagement}},
		// Management
		{key: "mgmt_dean", name: "Prof. Rajesh Nair", email: "rajesh.nair@demo.example.edu", phone: "+91-2668-260312", roles: []auth.Role{auth.RoleManagement}},
		{key: "mgmt_coord", name: "Meera Kulkarni", email: "meera.kulkarni@demo.example.edu", phone: "+91-2668-260318", roles: []auth.Role{auth.RoleManagement}},
		{key: "mgmt_exam", name: "Suresh Bhatia", email: "suresh.bhatia@demo.example.edu", phone: "+91-2668-260322", roles: []auth.Role{auth.RoleManagement}},
		{key: "mgmt_acad", name: "Nandini Sengupta", email: "nandini.sengupta@demo.example.edu", phone: "+91-2668-260329", roles: []auth.Role{auth.RoleManagement}},
		// Dual staff: Faculty + Management
		{key: "dual_fac_mgmt_meenakshi", name: "Dr. Meenakshi Rao", email: "meenakshi.rao@demo.example.edu", phone: "+91-98250-10001", roles: []auth.Role{auth.RoleFaculty, auth.RoleManagement}, employeeID: "EMP-1010"},
		{key: "dual_fac_mgmt_harish", name: "Prof. Harish Nair", email: "harish.nair@demo.example.edu", phone: "+91-98250-10002", roles: []auth.Role{auth.RoleFaculty, auth.RoleManagement}, employeeID: "EMP-1011"},
		// Faculty
		{key: "fac_arjun", name: "Dr. Arjun Mehta", email: "arjun.mehta@demo.example.edu", phone: "+91-98250-11001", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1001"},
		{key: "fac_priya", name: "Prof. Priya Sharma", email: "priya.sharma@demo.example.edu", phone: "+91-98250-11002", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1002"},
		{key: "fac_vikram", name: "Dr. Vikram Patel", email: "vikram.patel@demo.example.edu", phone: "+91-98250-11003", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1003"},
		{key: "fac_ananya", name: "Prof. Ananya Iyer", email: "ananya.iyer@demo.example.edu", phone: "+91-98250-11004", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1004"},
		{key: "fac_sanjay", name: "Dr. Sanjay Joshi", email: "sanjay.joshi@demo.example.edu", phone: "+91-98250-11005", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1005"},
		{key: "fac_divya", name: "Dr. Divya Subramanian", email: "divya.subramanian@demo.example.edu", phone: "+91-98250-11006", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1006"},
		{key: "fac_nitin", name: "Prof. Nitin Gokhale", email: "nitin.gokhale@demo.example.edu", phone: "+91-98250-11007", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1007"},
		{key: "fac_deact_ramesh", name: "Dr. Ramesh Choudhary", email: "ramesh.choudhary@demo.example.edu", phone: "+91-98250-11099", roles: []auth.Role{auth.RoleFaculty}, employeeID: "EMP-1099", deactivate: true},
		// Guest instructors
		{key: "guest_rohan", name: "Rohan Kapoor", email: "rohan.kapoor@demo.example.edu", phone: "+91-98200-22001", roles: []auth.Role{auth.RoleGuestInstructor}, employeeID: "EMP-G201"},
		{key: "guest_neha", name: "Neha Verma", email: "neha.verma@demo.example.edu", phone: "+91-98200-22002", roles: []auth.Role{auth.RoleGuestInstructor}, employeeID: "EMP-G202"},
		{key: "guest_kiran", name: "Kiran Deshpande", email: "kiran.deshpande@demo.example.edu", phone: "+91-98200-22003", roles: []auth.Role{auth.RoleGuestInstructor}, employeeID: "EMP-G204"},
		{key: "guest_farhan", name: "Farhan Qureshi", email: "farhan.qureshi@demo.example.edu", phone: "+91-98200-22004", roles: []auth.Role{auth.RoleGuestInstructor}, employeeID: "EMP-G205"},
		{key: "guest_shreya", name: "Shreya Kulkarni", email: "shreya.kulkarni@demo.example.edu", phone: "+91-98200-22005", roles: []auth.Role{auth.RoleGuestInstructor}, employeeID: "EMP-G206"},
		// Dual Student + Guest Instructor
		{key: "dual_aditya", name: "Aditya Rao", email: "aditya.rao@demo.example.edu", phone: "+91-98250-33001", roles: []auth.Role{auth.RoleStudent, auth.RoleGuestInstructor}, enrollmentNumber: "240905101001", employeeID: "EMP-G203"},
		{key: "dual_siddhi", name: "Siddhi Mehta", email: "siddhi.mehta@demo.example.edu", phone: "+91-98250-33002", roles: []auth.Role{auth.RoleStudent, auth.RoleGuestInstructor}, enrollmentNumber: "240905101002", employeeID: "EMP-G207"},
	}
}

func buildCoreStudentSeedSpecs() []personSeedSpec {
	return []personSeedSpec{
		{key: "stu_aarav", name: "Aarav Shah", email: "2403031050001@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050001"},
		{key: "stu_diya", name: "Diya Desai", email: "2403031050002@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050002"},
		{key: "stu_kabir", name: "Kabir Verma", email: "2403031050003@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050003"},
		{key: "stu_ishita", name: "Ishita Patel", email: "2403031050004@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050004"},
		{key: "stu_reyansh", name: "Reyansh Solanki", email: "2403031050005@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050005"},
		{key: "stu_tanvi", name: "Tanvi Chauhan", email: "2403031050101@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050101"},
		{key: "stu_dev", name: "Dev Parmar", email: "2403031050102@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050102"},
		{key: "stu_nisha", name: "Nisha Gohil", email: "2403031050103@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050103"},
		{key: "stu_vivek", name: "Vivek Rathod", email: "2403051050011@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403051050011"},
		{key: "stu_sneha", name: "Sneha Jadeja", email: "2403051050012@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403051050012"},
		{key: "stu_pranav", name: "Pranav Bhatt", email: "2403051050013@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403051050013"},
		{key: "stu_riya", name: "Riya Upadhyay", email: "2303031050014@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2303031050014"},
		{key: "stu_harsh", name: "Harsh Vaghela", email: "2303031050015@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2303031050015"},
		{key: "stu_mehak", name: "Mehak Bansal", email: "2504012010001@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2504012010001"},
		{key: "stu_rohit", name: "Rohit Menon", email: "2504012010002@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2504012010002"},
		{key: "stu_pooja", name: "Pooja Trivedi", email: "2505011010001@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2505011010001"},
		{key: "stu_kunal", name: "Kunal Joshi", email: "2505011010002@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2505011010002"},
		{key: "stu_siddharth", name: "Siddharth Malhotra", email: "2203031050042@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2203031050042"},
		{key: "stu_manav", name: "Manav Kulkarni", email: "2403031050088@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2403031050088"},
		{key: "stu_karan_deact", name: "Karan Trivedi", email: "2303031050099@demo.example.edu", roles: []auth.Role{auth.RoleStudent}, enrollmentNumber: "2303031050099", deactivate: true},
	}
}

func buildExtraStudentSeedSpecs() []personSeedSpec {
	roster := []struct {
		key        string
		name       string
		enrollment string
		deactivate bool
	}{
		// ENG AIML S4 A extras (incl. 1 intentionally unassigned to any sub-batch)
		{"stu_anika", "Anika Pillai", "2403031050006", false},
		{"stu_dhruv", "Dhruv Pandya", "2403031050007", false},
		{"stu_kiara", "Kiara Dave", "2403031050008", false},
		{"stu_omkar", "Omkar Jadhav", "2403031050009", false},
		{"stu_unassigned_a1", "Raghav Kulkarni", "2403031050010", false},
		// ENG AIML S4 B extras (incl. 1 intentionally unassigned to any sub-batch)
		{"stu_saanvi", "Saanvi Panchal", "2403031050104", false},
		{"stu_arjun_s", "Arjun Soni", "2403031050105", false},
		{"stu_myra", "Myra Thakkar", "2403031050106", false},
		{"stu_yash", "Yash Modi", "2403031050107", false},
		{"stu_unassigned_b1", "Meera Deshpande", "2403031050108", false},
		// ENG Cyber Security S4 A
		{"stu_tanya", "Tanya Saxena", "2403031060001", false},
		{"stu_varun", "Varun Hegde", "2403031060002", false},
		{"stu_kashvi", "Kashvi Raval", "2403031060003", false},
		{"stu_nikhil", "Nikhil Tiwari", "2403031060004", false},
		// ENG Data Science S4 A
		{"stu_aanya", "Aanya Sinha", "2403031070001", false},
		{"stu_parth", "Parth Trivedi", "2403031070002", false},
		{"stu_zoya", "Zoya Khan", "2403031070003", false},
		// SCI CSE S4 A / B extras
		{"stu_isha", "Isha Agarwal", "2403051050014", false},
		{"stu_rohan_s", "Rohan Gajjar", "2403051050015", false},
		{"stu_aditi", "Aditi Bhavsar", "2403051050016", false},
		{"stu_vedant", "Vedant Rawal", "2403051050017", false},
		{"stu_prisha", "Prisha Barot", "2403051050018", false},
		// ENG CSE S6 A / B
		{"stu_krish", "Krish Prajapati", "2303031050016", false},
		{"stu_simran", "Simran Kaur", "2303031050017", false},
		{"stu_manish", "Manish Chauhan", "2303031050018", false},
		{"stu_neel", "Neel Gajera", "2303031050019", false},
		// ENG IT S2 A / B
		{"stu_bhavya", "Bhavya Parekh", "2503031080001", false},
		{"stu_jay", "Jay Makwana", "2503031080002", false},
		{"stu_riddhi", "Riddhi Joshi", "2503031080003", false},
		{"stu_aryan", "Aryan Patel", "2503031080004", false},
		{"stu_khushi", "Khushi Bhatt", "2503031080005", false},
		// ENG ECE S4 A
		{"stu_samar", "Samar Vora", "2403031090001", false},
		{"stu_palak", "Palak Rana", "2403031090002", false},
		// ENG M.Tech AI S2
		{"stu_gaurav", "Gaurav Mishra", "2503042010001", false},
		{"stu_pallavi", "Pallavi Deshmukh", "2503042010002", false},
		// BIZ MBA & BBA
		{"stu_chirag", "Chirag Agrawal", "2504012010003", false},
		{"stu_shweta", "Shweta Nair", "2504012010004", false},
		{"stu_rahul", "Rahul Sharma", "2404021010001", false},
		{"stu_payal", "Payal Gohel", "2404021010002", false},
		// PHARM B.Pharm S2 / S4
		{"stu_smit", "Smit Sutariya", "2505011010003", false},
		{"stu_hetvi", "Hetvi Gandhi", "2505011010004", false},
		{"stu_darshan", "Darshan Modi", "2405011010001", false},
		// Graduating / alumni (concluded placements)
		{"stu_aakash_alum", "Aakash Mehta", "2203031050043", false},
		{"stu_sonali_alum", "Sonali Verma", "2203031050044", false},
		// Deactivated student
		{"stu_mihir_deact", "Mihir Pandya", "2303031050098", true},
		// Intentionally unplaced new-intake students (for initial placement & import UI testing)
		{"stu_unplaced_1", "Kavya Iyer", "2603031050001", false},
		{"stu_unplaced_2", "Vihaan Shukla", "2603031050002", false},
		{"stu_unplaced_3", "Ira Kulkarni", "2603031050003", false},
	}

	out := make([]personSeedSpec, 0, len(roster))
	for _, r := range roster {
		out = append(out, personSeedSpec{
			key:              r.key,
			name:             r.name,
			email:            r.enrollment + "@demo.example.edu",
			roles:            []auth.Role{auth.RoleStudent},
			enrollmentNumber: r.enrollment,
			deactivate:       r.deactivate,
		})
	}
	return out
}
