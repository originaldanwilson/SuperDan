package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"time"
)

const (
	keyAlt = 0x12
	keyTab = 0x09
)

type keyboard interface {
	keyDown(uint16) error
	keyUp(uint16) error
}

type waitFunc func(context.Context, time.Duration) error

func wait(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func altTab(ctx context.Context, kb keyboard, count int, pause waitFunc) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := kb.keyDown(keyAlt); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, kb.keyUp(keyAlt)) }()
	if err := pause(ctx, time.Duration(count)*time.Second); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := tapTab(kb); err != nil {
			return err
		}
		if err := pause(ctx, time.Second); err != nil {
			return err
		}
	}
	return nil
}

func tapTab(kb keyboard) error {
	if err := kb.keyDown(keyTab); err != nil {
		return err
	}
	// Unlike the Python version, always release Tab after each press.
	return kb.keyUp(keyTab)
}

func sleepLoop(ctx context.Context, kb keyboard, stop time.Time, out io.Writer) error {
	for ctx.Err() == nil {
		if err := altTab(ctx, kb, rand.Intn(5)+1, wait); err != nil {
			return keyboardError(err)
		}
		rest := rand.Intn(60) + 1
		fmt.Fprintf(out, "[%s] resting %ds", time.Now().Format("15:04:05"), rest)
		if !stop.IsZero() {
			remaining := int(time.Until(stop) / time.Minute)
			if remaining < 0 {
				remaining = 0
			}
			fmt.Fprintf(out, " (%d min remaining)", remaining)
		}
		fmt.Fprintln(out)
		if err := wait(ctx, time.Duration(rest)*time.Second); err != nil {
			return keyboardError(err)
		}
	}
	return nil
}

// Remove cancellation errors, but retain keyboard failures joined during cleanup.
func keyboardError(err error) error {
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		var result error
		for _, child := range multi.Unwrap() {
			result = errors.Join(result, keyboardError(child))
		}
		return result
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}
