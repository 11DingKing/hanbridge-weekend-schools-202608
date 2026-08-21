package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLogoutPreservesOtherActiveSession(t *testing.T) {
	fixture := newAuthFixture(t)
	ctx := context.Background()
	first, _, err := fixture.service.Login(ctx, "school_coordinator", "coordinator-demo-password")
	require.NoError(t, err)
	second, _, err := fixture.service.Login(ctx, "school_coordinator", "coordinator-demo-password")
	require.NoError(t, err)
	require.NoError(t, fixture.service.Logout(ctx, first))
	_, err = fixture.service.Authenticate(ctx, first)
	require.Error(t, err)
	actor, err := fixture.service.Authenticate(ctx, second)
	require.NoError(t, err)
	require.Equal(t, "school_coordinator", actor.Username)
}
