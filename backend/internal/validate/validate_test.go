package validate

import "testing"

func TestPhoneE164SouthAfrica(t *testing.T) {
	got, err := PhoneE164("+27", "071 777 2233")
	if err != nil {
		t.Fatal(err)
	}
	if got != "+27717772233" {
		t.Fatalf("got %s", got)
	}
	got, err = PhoneE164("+27", "71-777-2233")
	if err != nil {
		t.Fatal(err)
	}
	if got != "+27717772233" {
		t.Fatalf("got %s", got)
	}
}

func TestFullNameRejectsJunk(t *testing.T) {
	if _, err := FullName("Erc 9922"); err == nil {
		t.Fatal("expected rejection")
	}
	if _, err := FullName("aaaa"); err == nil {
		t.Fatal("expected rejection")
	}
	if _, err := FullName("Test User"); err == nil {
		t.Fatal("expected rejection")
	}
	got, err := FullName("  Thandi   Mokoena ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "Thandi Mokoena" {
		t.Fatalf("got %q", got)
	}
	got, err = FullName("José van der Merwe")
	if err != nil {
		t.Fatal(err)
	}
	if got != "José van der Merwe" {
		t.Fatalf("got %q", got)
	}
}

func TestTitleNormalises(t *testing.T) {
	got, err := Title("  HR   Manager ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "HR Manager" {
		t.Fatalf("got %q", got)
	}
	if _, err := Title("HR 2"); err == nil {
		t.Fatal("expected rejection")
	}
	if _, err := Title("A"); err == nil {
		t.Fatal("expected rejection")
	}
}
