package app

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

type profileRepoStub struct {
	domain.ProfileRepository
	row         *domain.IdentityProfile
	findErr     error
	ensureCalls int
}

func (r *profileRepoStub) Find(context.Context, uuid.UUID, string) (*domain.IdentityProfile, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	return r.row, nil
}

func (r *profileRepoStub) Ensure(context.Context, uuid.UUID, string, *uuid.UUID) (*domain.IdentityProfile, error) {
	r.ensureCalls++
	return nil, domain.NewError("IDENTITY_UNAVAILABLE")
}

type sessionCreateStub struct {
	domain.SessionRepository
	created *domain.EmbedSession
}

func (s *sessionCreateStub) Create(_ context.Context, session *domain.EmbedSession) error {
	s.created = session
	return nil
}

func testProfileService(profiles *profileRepoStub, sessions *sessionCreateStub) *Service {
	return &Service{
		Config: Config{FrontendURL: "https://pay.example.com"},
		Repos:  domain.Repositories{Profiles: profiles, Sessions: sessions},
	}
}

func TestCreateSessionRequiresBoundDocument(t *testing.T) {
	tenantID := uuid.New()
	emptyProfile := &domain.IdentityProfile{ID: uuid.New(), DeveloperID: tenantID, ExternalUserID: "u1"}
	sessions := &sessionCreateStub{}
	svc := testProfileService(&profileRepoStub{}, sessions)
	for _, tc := range []struct {
		name    string
		profile *domain.IdentityProfile
		findErr error
	}{
		{"empty profile", emptyProfile, nil},
		{"missing profile", nil, domain.ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profiles := &profileRepoStub{row: tc.profile, findErr: tc.findErr}
			svc.Repos = domain.Repositories{Profiles: profiles, Sessions: sessions}
			_, _, apiErr := svc.CreateSession(t.Context(), tenantID, "u1", "authenticate", "https://pay.example.com", "", false)
			if apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_REQUIRED" || apiErr.Status != 409 {
				t.Fatalf("apiErr = %v", apiErr)
			}
			if sessions.created != nil || profiles.ensureCalls != 0 {
				t.Fatalf("不应创建会话或补建档案: session=%v ensure=%d", sessions.created, profiles.ensureCalls)
			}
		})
	}
}

func TestCreateSessionVerifyRequiresAuthenticatedProfile(t *testing.T) {
	tenantID := uuid.New()
	profiles := &profileRepoStub{findErr: domain.ErrNotFound}
	sessions := &sessionCreateStub{}
	svc := testProfileService(profiles, sessions)
	_, _, apiErr := svc.CreateSession(t.Context(), tenantID, "u1", "verify", "https://pay.example.com", "", false)
	if apiErr == nil || apiErr.Code != "IDENTITY_NOT_AUTHENTICATED" || apiErr.Status != 409 {
		t.Fatalf("apiErr = %v", apiErr)
	}
	if sessions.created != nil || profiles.ensureCalls != 0 {
		t.Fatal("无档案不应为 verify 创建会话")
	}
}

func TestCreateSessionAuthenticateWithBoundDocument(t *testing.T) {
	tenantID := uuid.New()
	digest := "digest-1"
	profiles := &profileRepoStub{row: &domain.IdentityProfile{
		ID: uuid.New(), DeveloperID: tenantID, ExternalUserID: "u1", DocumentDigest: &digest,
	}}
	sessions := &sessionCreateStub{}
	svc := testProfileService(profiles, sessions)
	result, token, apiErr := svc.CreateSession(t.Context(), tenantID, "u1", "authenticate", "https://pay.example.com", "", false)
	if apiErr != nil {
		t.Fatalf("apiErr = %v", apiErr)
	}
	if result == nil || len(token) != 64 || result.Mode != "authenticate" || result.UserID != "u1" {
		t.Fatalf("result = %+v token=%q", result, token)
	}
	if sessions.created == nil || sessions.created.Mode != "authenticate" {
		t.Fatalf("session = %+v", sessions.created)
	}
}
