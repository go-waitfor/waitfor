package waitfor

import (
	"context"
	"errors"
	"math"
	"math/bits"
	"math/rand/v2"
	"time"
)

func checkResource(ctx context.Context, location string, factories map[string]ResourceFactory, opts options) (result Result) {
	started := time.Now()
	result.Resource = location
	defer func() { result.Duration = time.Since(started) }()

	if result.Err = cancellationError(ctx, nil); result.Err != nil {
		return result
	}

	resource, err := resolveResource(location, func(scheme string) ResourceFactory { return factories[scheme] })
	result.Err = err

	if err := cancellationError(ctx, result.Err); err != nil {
		result.Err = err

		return result
	}

	if result.Err != nil {
		return result
	}

	base := opts.interval

	for {
		if err := cancellationError(ctx, result.Err); err != nil {
			result.Err = err

			return result
		}

		result.Attempts++
		err := resource.Test(ctx)
		if err != nil {
			result.Err = err
		}

		if err := cancellationError(ctx, result.Err); err != nil {
			result.Err = err

			return result
		}

		if err == nil {
			result.Err = nil

			return result
		}

		if opts.attempts > 0 && uint64(result.Attempts) >= opts.attempts {
			return result
		}

		if _, permanent := errors.AsType[*permanentError](err); permanent {
			return result
		}

		next := opts.retryDelay(base)

		if opts.observer != nil && retryFits(ctx, next) {
			opts.observer(Attempt{Resource: location, Number: result.Attempts, Err: err, Next: next})
		}

		waitForRetry(ctx, next)
		base = opts.nextInterval(base)
	}
}

func (o options) nextInterval(base time.Duration) time.Duration {
	if o.multiplier == 1 || base == o.maxInterval {
		return base
	}

	scaled := float64(base) * o.multiplier
	if scaled >= float64(o.maxInterval) {
		return o.maxInterval
	}

	// A fractional nanosecond of growth would otherwise round down forever.
	return max(base+1, time.Duration(scaled))
}

func (o options) retryDelay(base time.Duration) time.Duration {
	spread := jitterSpread(base, o.randomizationFactor)
	if spread == 0 {
		return base
	}

	// Sample both endpoints before capping. Even the full range of a
	// positive int64 duration fits in uint64, including the extra endpoint.
	delay := uint64(base) - spread + rand.Uint64N(2*spread+1)
	return time.Duration(min(delay, uint64(o.maxInterval)))
}

// jitterSpread returns floor(base * factor) without rounding large durations
// to float64. The validated factor is in [0, 1].
func jitterSpread(base time.Duration, factor float64) uint64 {
	if factor == 1 {
		return uint64(base)
	}

	// factor = fraction * 2^exponent, with exponent <= 0. Scaling the
	// fraction by 2^64 makes the high word the whole part of base * fraction.
	fraction, exponent := math.Frexp(factor)
	whole, _ := bits.Mul64(uint64(base), uint64(fraction*(1<<64)))
	return whole >> -exponent
}

func retryFits(ctx context.Context, delay time.Duration) bool {
	deadline, ok := ctx.Deadline()

	return !ok || time.Until(deadline) > delay
}

func waitForRetry(ctx context.Context, delay time.Duration) {
	if !retryFits(ctx, delay) {
		// Expire at the actual deadline, without announcing an impossible retry.
		<-ctx.Done()

		return
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func cancellationError(ctx context.Context, last error) error {
	err := ctx.Err()
	if err == nil {
		if retryFits(ctx, 0) {
			return nil
		}

		// The deadline has passed, but its timer may still be pending. Wait
		// for cancellation to retain the caller's deadline cause.
		<-ctx.Done()
		err = ctx.Err()
	}

	cause := context.Cause(ctx)
	// Keep the outer error when the probe and the cause wrap one another.
	if errors.Is(last, cause) {
		cause = nil
	} else if errors.Is(cause, last) {
		last = nil
	}

	if !errors.Is(last, err) && !errors.Is(cause, err) {
		return errors.Join(last, err, cause)
	}
	if last == nil {
		return cause
	}
	if cause == nil {
		return last
	}

	return errors.Join(last, cause)
}
