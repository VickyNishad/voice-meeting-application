package database

import "testing"

func TestLatestVersionMatchesEmbeddedMigrations(t *testing.T) {
	v, err := LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if v != 15 {
		t.Fatalf("latest embedded migration = %d; update this test (and the migration cycle test) when adding migrations", v)
	}
}
