package store

import "testing"

// The numbers are about the whole instance, not about today.
func TestVisitorsOverall(t *testing.T) {
	db := testDB(t)
	CountVisit(db, "a")
	CountVisit(db, "a")
	CountVisit(db, "b")

	visitors, hits, err := Visitors(db)
	if err != nil {
		t.Fatal(err)
	}
	if visitors != 2 || hits != 3 {
		t.Fatalf("visitors = %d, hits = %d; want 2 and 3", visitors, hits)
	}
}
