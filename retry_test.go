package waitfor

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetryDelayBounds(t *testing.T) {
	const large = 1<<53 + 1 // first positive integer that float64 cannot represent
	const maxFullJitter = math.MaxInt64/2 - 1024
	for _, tc := range []struct {
		name   string
		base   time.Duration
		factor float64
		limit  time.Duration
		low    time.Duration
		high   time.Duration
	}{
		{"sub-nanosecond spread", 1, 0.5, 10, 1, 1},
		{"fractional spread", 3, 0.5, 10, 2, 4},
		{"capped", 3, 0.5, 3, 2, 3},
		{"full jitter", 3, 1, 10, 0, 6},
		{"disabled", math.MaxInt64, 0, math.MaxInt64, math.MaxInt64, math.MaxInt64},
		{"large base with tiny jitter", large, math.SmallestNonzeroFloat64, large + 128, large, large},
		{"large fractional spread", large + 2, 0.25, large * 2, large + 2 - (1 << 51), large + 2 + (1 << 51)},
		{"large full jitter", maxFullJitter, 1, maxFullJitter, 0, maxFullJitter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := newOptions([]Option{
				WithInterval(tc.base), WithMaxInterval(tc.limit), WithRandomizationFactor(tc.factor),
			})
			require.NoError(t, err)
			require.Equal(t, uint64(tc.base-tc.low), jitterSpread(tc.base, tc.factor))
			for range 64 {
				delay := opts.retryDelay(tc.base)
				require.GreaterOrEqual(t, delay, tc.low)
				require.LessOrEqual(t, delay, tc.high)
			}
		})
	}
}
