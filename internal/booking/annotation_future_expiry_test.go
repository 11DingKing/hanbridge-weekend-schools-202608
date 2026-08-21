package booking

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExpireLeavesFutureBookingActive(t *testing.T) {
	f := newFixture(t)
	start := f.clock.Now().Add(4 * time.Hour)
	value, err := f.service.Reserve(context.Background(), f.request("classroom-future", "enrollment-future", start, start.Add(time.Hour)))
	require.NoError(t, err)
	f.clock.Advance(30 * time.Minute)
	expired, err := f.repo.Expire(context.Background(), f.clock.Now(), 10)
	require.NoError(t, err)
	require.Empty(t, expired)
	stored, err := f.repo.Get(context.Background(), value.ID)
	require.NoError(t, err)
	require.Equal(t, "active", stored.Status)
	require.Equal(t, 1, stored.Version)
}
