package store

import (
	"testing"
	"time"
)

func TestMatchSignedPackageUsesOnlyVerifiedIdentity(t *testing.T) {
	now := time.Now().UTC()
	p := Package{
		ID: "p1", BusinessID: "b1",
		Clients: []PackageClient{{
			Index: 1, Name: "Lerato Nkosi", Email: "Lerato@Example.co.za", Phone: "071 234 5678",
			CompletedAt: &now,
		}},
	}
	unverified := User{Email: "lerato@example.co.za", Phone: "+27712345678"}
	if UserSignedPackage(unverified, p) {
		t.Fatal("unverified identity must not match")
	}
	emailOnly := User{Email: "lerato@example.co.za", EmailVerified: true, Phone: "+27000000000", PhoneVerified: false}
	if !UserSignedPackage(emailOnly, p) {
		t.Fatal("verified email should match")
	}
	phoneOnly := User{Email: "other@example.co.za", EmailVerified: true, Phone: "+27712345678", PhoneVerified: true}
	if !UserSignedPackage(phoneOnly, p) {
		t.Fatal("verified phone should match")
	}
	stranger := User{Email: "other@example.co.za", EmailVerified: true, Phone: "+27820000000", PhoneVerified: true}
	if UserSignedPackage(stranger, p) {
		t.Fatal("another person must not match")
	}
}

func TestPackageHasBeenSignedTreatsPartialAsSigned(t *testing.T) {
	if PackageHasBeenSigned(Package{Status: PkgDraft}) {
		t.Fatal("draft is unsigned")
	}
	if PackageHasBeenSigned(Package{Status: PkgSent}) {
		t.Fatal("sent with no marks is unsigned")
	}
	if PackageHasBeenSigned(Package{Status: PkgHalfSigned, Marks: []AppliedMark{{FieldID: "sig"}}}) {
		t.Fatal("a mark without a finished signature must not lock the package")
	}
	if !PackageHasBeenSigned(Package{Status: PkgPendingReview}) {
		t.Fatal("pending review means a client finished")
	}
	if PackageInTrash(Package{Status: PkgPendingReview, DeletedAt: ptrTime(time.Now())}) != true {
		t.Fatal("old trash on an unfinished package stays in Trash")
	}
	if PackageInTrash(Package{Status: PkgSigned, DeletedAt: ptrTime(time.Now())}) {
		t.Fatal("signed packages are never in Trash")
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
