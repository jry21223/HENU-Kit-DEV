package probe

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestProbeMigrationsHaveUniqueOrderedVersions(t *testing.T) {
	ups, err := filepath.Glob("../../db/migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	downs, err := filepath.Glob("../../db/migrations/*.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) == 0 {
		t.Fatal("no up migrations found")
	}

	downByVersion := make(map[string]string, len(downs))
	for _, path := range downs {
		version := strings.SplitN(filepath.Base(path), "_", 2)[0]
		if _, exists := downByVersion[version]; exists {
			t.Fatalf("duplicate down migration version %s", version)
		}
		downByVersion[version] = path
	}

	versions := make([]string, 0, len(ups))
	for _, path := range ups {
		version := strings.SplitN(filepath.Base(path), "_", 2)[0]
		if len(version) != 6 {
			t.Fatalf("migration %s does not use a six-digit version", path)
		}
		if _, exists := downByVersion[version]; !exists {
			t.Fatalf("migration %s has no matching down migration", path)
		}
		if contains(versions, version) {
			t.Fatalf("duplicate up migration version %s", version)
		}
		versions = append(versions, version)
	}

	if !sort.StringsAreSorted(versions) {
		t.Fatalf("migration versions are not ordered: %v", versions)
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
