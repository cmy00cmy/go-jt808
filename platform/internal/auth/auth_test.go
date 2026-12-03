package auth

import (
	"testing"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
)

func TestJWTAndAPIKeyAndOrgIsolation(t *testing.T) {
	svc := NewService(nil, config.AuthConfig{
		JWTSecret:      "unit-test-secret",
		JWTExpireHours: 2,
	})

	tok, exp, err := svc.IssueToken(42, "dispatcher", 5)
	if err != nil {
		t.Fatalf("IssueToken failed: %v", err)
	}
	if time.Until(exp) <= 0 {
		t.Fatalf("expected future expiry")
	}
	uid, err := svc.ParseToken(tok)
	if err != nil || uid != 42 {
		t.Fatalf("ParseToken mismatch: uid=%d err=%v", uid, err)
	}

	raw, prefix, hash, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey failed: %v", err)
	}
	if len(prefix) != 12 || HashAPIKey(raw) != hash {
		t.Fatalf("API key hash/prefix mismatch")
	}

	p := &Principal{
		OrgID:       2,
		OrgPath:     "/1/2/",
		Permissions: map[string]bool{"device:read": true},
	}
	if !p.HasPerm("device:read") || p.HasPerm("device:write") {
		t.Fatalf("unexpected permission check result")
	}
	if !p.CanAccessOrgPath("/1/2/") || !p.CanAccessOrgPath("/1/2/9/") {
		t.Fatalf("expected subtree org access")
	}
	if p.CanAccessOrgPath("/1/3/") || p.CanAccessOrgPath("/1/20/") {
		t.Fatalf("unexpected cross-org access allowed")
	}
}
