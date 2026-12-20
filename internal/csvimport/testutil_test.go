package csvimport_test

import (
	"context"
	"testing"

	"github.com/boobachad/elearning/internal/academic"
)

func seedHierarchy(t *testing.T, svc *academic.Service) {
	t.Helper()
	_, err := svc.PutHierarchy(context.Background(), []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "specialization", Label: "Specialization", IsRequired: false},
		{Position: 3, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 4, Key: "semester", Label: "Semester", IsRequired: true},
	})
	if err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
}

func pad3(n int) string {
	s := make([]byte, 3)
	s[0] = byte('0' + (n/100)%10)
	s[1] = byte('0' + (n/10)%10)
	s[2] = byte('0' + n%10)
	return string(s)
}

func mustTestOp(t *testing.T, err error, label string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
}
