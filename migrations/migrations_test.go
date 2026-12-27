package migrations

import (
	"io/fs"
	"strings"
	"testing"
)

// TestFilesEmbedded checks that the embed pattern finds the migrations and
// that none of them writes outside the rounds schema.
func TestFilesEmbedded(t *testing.T) {
	names, err := fs.Glob(Files, "*.up.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("embedded migrations: %v, %v", names, err)
	}
	for _, name := range names {
		b, err := fs.ReadFile(Files, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, other := range []string{"enrollment.", "submissions."} {
			if strings.Contains(string(b), other) {
				t.Errorf("%s touches %s", name, other)
			}
		}
	}
}

// TestViewerGrants pins what the public may read: the two public views, never
// the table, whose evaluator_sub names the Evaluator.
func TestViewerGrants(t *testing.T) {
	names, err := fs.Glob(Files, "*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	var grants []string
	for _, name := range names {
		b, err := fs.ReadFile(Files, name)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(b)) {
			if strings.HasPrefix(line, "GRANT") && strings.Contains(line, "viewer") {
				grants = append(grants, strings.TrimSpace(line))
			}
		}
	}
	want := "GRANT SELECT ON rounds.public_rounds, rounds.public_roster TO viewer;"
	if strings.Join(grants, "\n") != want {
		t.Fatalf("viewer grants:\n%s", strings.Join(grants, "\n"))
	}
}
