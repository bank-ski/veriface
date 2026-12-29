package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

type sessionRepoStub struct {
	sessions map[string]*domain.EmbedSession
}

func (r *sessionRepoStub) FindByTokenHash(_ context.Context, tokenHash string) (*domain.EmbedSession, error) {
	session, ok := r.sessions[tokenHash]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copyValue := *session
	return &copyValue, nil
}

func (r *sessionRepoStub) FindByID(context.Context, uuid.UUID, uuid.UUID) (*domain.EmbedSession, error) {
	return nil, domain.ErrNotFound
}

func (r *sessionRepoStub) Create(context.Context, *domain.EmbedSession) error {
	return nil
}

func (r *sessionRepoStub) SetStatus(context.Context, uuid.UUID, string) error {
	return nil
}

func (r *sessionRepoStub) RotateTokenHash(_ context.Context, id uuid.UUID, oldHash, newHash string) (bool, error) {
	session, ok := r.sessions[oldHash]
	if !ok || session.ID != id {
		return false, nil
	}
	session.TokenHash = newHash
	delete(r.sessions, oldHash)
	r.sessions[newHash] = session
	return true, nil
}

func (r *sessionRepoStub) Update(context.Context, uuid.UUID, domain.SessionUpdate) error {
	return nil
}

func (r *sessionRepoStub) ConsumeChallenge(context.Context, uuid.UUID, string, string, time.Time) (bool, error) {
	return false, nil
}

func TestExchangeEmbedTokenRotatesTokenAndInvalidatesOldToken(t *testing.T) {
	oldToken := "initial-url-token"
	sessionID := uuid.New()
	session := &domain.EmbedSession{
		ID:           sessionID,
		TenantID:     uuid.New(),
		ProfileID:    uuid.New(),
		UserID:       "user-1",
		Mode:         "authenticate",
		TokenHash:    domain.SHA256HexString(oldToken),
		ParentOrigin: "https://pay.example.com",
		Status:       "active",
		ExpiresAt:    time.Now().UTC().Add(time.Minute),
	}
	repo := &sessionRepoStub{sessions: map[string]*domain.EmbedSession{session.TokenHash: session}}
	svc := &Service{Repos: domain.Repositories{Sessions: repo}}

	response, newToken, apiErr := svc.ExchangeEmbedToken(t.Context(), oldToken)
	if apiErr != nil {
		t.Fatalf("exchange token: %+v", apiErr)
	}
	if response.EmbedSessionID != sessionID.String() || response.Mode != session.Mode {
		t.Fatalf("session response mismatch: %+v", response)
	}
	if newToken == "" || newToken == oldToken || len(newToken) != 64 {
		t.Fatalf("unexpected rotated token length=%d", len(newToken))
	}
	if _, apiErr := svc.SessionInfo(t.Context(), oldToken); apiErr == nil || apiErr.Code != "FACE_EMBED_EXPIRED" {
		t.Fatalf("old token must be invalidated: %+v", apiErr)
	}
	if _, apiErr := svc.SessionInfo(t.Context(), newToken); apiErr != nil {
		t.Fatalf("new token should be usable: %+v", apiErr)
	}
}

func TestExchangeEmbedTokenRejectsExpiredSession(t *testing.T) {
	token := "expired-url-token"
	session := &domain.EmbedSession{
		ID:        uuid.New(),
		TokenHash: domain.SHA256HexString(token),
		Status:    "active",
		ExpiresAt: time.Now().UTC().Add(-time.Minute),
	}
	repo := &sessionRepoStub{sessions: map[string]*domain.EmbedSession{session.TokenHash: session}}
	svc := &Service{Repos: domain.Repositories{Sessions: repo}}

	if _, _, apiErr := svc.ExchangeEmbedToken(t.Context(), token); apiErr == nil || apiErr.Code != "FACE_EMBED_EXPIRED" {
		t.Fatalf("expired token must be rejected: %+v", apiErr)
	}
	if len(repo.sessions) != 1 || repo.sessions[session.TokenHash] == nil {
		t.Fatalf("expired exchange must not rotate token")
	}
}
