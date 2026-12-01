package areas

import "testing"

func TestGetUnknownArea(t *testing.T) {
	if _, err := Get("nope"); err == nil {
		t.Fatal("expected an error for an unknown area")
	}
}

func TestWritableRejectsOriginal(t *testing.T) {
	if _, err := Writable(Original); err == nil {
		t.Fatal("the original area must not be writable")
	}
	if _, err := Writable(Own); err != nil {
		t.Fatalf("own area must be writable: %v", err)
	}
}

func TestValidKind(t *testing.T) {
	own, err := Get(Own)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidKind(own, KindNote); err != nil {
		t.Fatalf("note is a valid own kind: %v", err)
	}
	if err := ValidKind(own, "invented"); err == nil {
		t.Fatal("expected an error for an unlisted kind")
	}

	free, err := Get(Exercises)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidKind(free, "anything"); err != nil {
		t.Fatalf("areas without a kind list take any kind: %v", err)
	}
}

// Material arrives as a file in every area, not only in the own one.
func TestEveryAreaTakesFiles(t *testing.T) {
	for _, a := range All() {
		if !a.AllowsFiles() {
			t.Errorf("area %q takes no files", a.Key())
		}
	}
}
