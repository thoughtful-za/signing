package ask

import "testing"

func TestLooksLikeCapability(t *testing.T) {
	if !LooksLikeCapability("Can you add SMS sending for signing links?") {
		t.Fatal("capability request should match")
	}
	if LooksLikeCapability("What's the weather today?") {
		t.Fatal("off-topic should not match")
	}
	if LooksLikeCapability("How do I turn on 2FA?") {
		t.Fatal("ordinary how-to should not match")
	}
}
