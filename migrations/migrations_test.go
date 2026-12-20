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
