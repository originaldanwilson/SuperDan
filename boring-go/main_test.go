package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.FixedZone("local", -6*3600))
	tests := []struct {
		name string
		args []string
		want time.Time
		bad  bool
	}{
		{name: "unlimited"},
		{name: "duration", args: []string{"--for", "60"}, want: now.Add(time.Hour)},
		{name: "until", args: []string{"--until", "17:30"}, want: time.Date(2026, 12, 18, 17, 30, 0, 0, now.Location())},
		{name: "zero", args: []string{"--for", "0"}, bad: true},
		{name: "negative", args: []string{"--for", "-1"}, bad: true},
		{name: "overflow", args: []string{"--for", "9223372036854775807"}, bad: true},
		{name: "not integer", args: []string{"--for", "1.5"}, bad: true},
		{name: "past", args: []string{"--until", "11:00"}, bad: true},
		{name: "present", args: []string{"--until", "12:00"}, bad: true},
		{name: "invalid hour", args: []string{"--until", "25:00"}, bad: true},
		{name: "invalid minute", args: []string{"--until", "17:60"}, bad: true},
		{name: "invalid format", args: []string{"--until", "tomorrow"}, bad: true},
		{name: "empty time", args: []string{"--until="}, bad: true},
		{name: "exclusive", args: []string{"--until", "17:30", "--for", "60"}, bad: true},
		{name: "unknown", args: []string{"--unknown"}, bad: true},
		{name: "positional", args: []string{"extra"}, bad: true},
		{name: "missing value", args: []string{"--for"}, bad: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseArgs(tt.args, now, io.Discard)
			if (err != nil) != tt.bad {
				t.Fatalf("error = %v, want bad=%v", err, tt.bad)
			}
			if !tt.bad && !got.Equal(tt.want) {
				t.Fatalf("stop = %v, want %v", got, tt.want)
			}
		})
	}
	_, err := parseArgs([]string{"--help"}, now, io.Discard)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help error = %v", err)
	}
}

type fakeKeyboard struct {
	events []string
	fail   string
}

func (k *fakeKeyboard) record(action string, key uint16) error {
	event := fmt.Sprintf("%s:%d", action, key)
	k.events = append(k.events, event)
	if event == k.fail {
		return errors.New("keyboard failed")
	}
	return nil
}
func (k *fakeKeyboard) keyDown(key uint16) error { return k.record("down", key) }
func (k *fakeKeyboard) keyUp(key uint16) error   { return k.record("up", key) }

func TestAltTabSequence(t *testing.T) {
	for count := 1; count <= 5; count++ {
		kb := &fakeKeyboard{}
		var pauses []time.Duration
		err := altTab(context.Background(), kb, count, func(_ context.Context, d time.Duration) error {
			pauses = append(pauses, d)
			return nil
		})
		want := []string{"down:18"}
		wantPauses := []time.Duration{time.Duration(count) * time.Second}
		for i := 0; i < count; i++ {
			want = append(want, "down:9", "up:9")
			wantPauses = append(wantPauses, time.Second)
		}
		want = append(want, "up:18")
		if err != nil || !reflect.DeepEqual(kb.events, want) || !reflect.DeepEqual(pauses, wantPauses) {
			t.Fatalf("count %d: events=%v pauses=%v error=%v", count, kb.events, pauses, err)
		}
	}
}

func TestAltTabCancellationReleasesKeys(t *testing.T) {
	for _, cancelAt := range []int{1, 2} {
		ctx, cancel := context.WithCancel(context.Background())
		kb := &fakeKeyboard{}
		calls := 0
		err := altTab(ctx, kb, 3, func(ctx context.Context, _ time.Duration) error {
			calls++
			if calls == cancelAt {
				cancel()
			}
			return ctx.Err()
		})
		cancel()
		want := []string{"down:18", "up:18"}
		if cancelAt == 2 {
			want = []string{"down:18", "down:9", "up:9", "up:18"}
		}
		if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(kb.events, want) {
			t.Fatalf("events=%v error=%v", kb.events, err)
		}
	}
}

func TestAltTabKeyboardFailures(t *testing.T) {
	for _, fail := range []string{"down:18", "down:9", "up:9", "up:18"} {
		kb := &fakeKeyboard{fail: fail}
		err := altTab(context.Background(), kb, 1, func(context.Context, time.Duration) error { return nil })
		if err == nil {
			t.Fatalf("%s: expected failure", fail)
		}
		if fail != "down:18" && kb.events[len(kb.events)-1] != "up:18" {
			t.Fatalf("%s: Alt not released: %v", fail, kb.events)
		}
	}
}

func TestCancellationPreservesCleanupFailure(t *testing.T) {
	kb := &fakeKeyboard{fail: "up:18"}
	err := altTab(context.Background(), kb, 1, func(context.Context, time.Duration) error {
		return context.Canceled
	})
	if keyboardError(err) == nil {
		t.Fatal("lost key-release failure during cancellation")
	}
	if keyboardError(errors.Join(context.Canceled, context.DeadlineExceeded)) != nil {
		t.Fatal("normal cancellation should not be reported as failure")
	}
}

func TestWaitCancellationAndDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait = %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline wait = %v", err)
	}
}

func TestCancelledLoopSendsNoKeys(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	kb := &fakeKeyboard{}
	if err := sleepLoop(ctx, kb, time.Time{}, io.Discard); err != nil || len(kb.events) != 0 {
		t.Fatalf("events=%v error=%v", kb.events, err)
	}
}

func TestCLIHelpAndInvalidArguments(t *testing.T) {
	for _, tt := range []struct {
		args []string
		code int
	}{
		{[]string{"--help"}, 0},
		{[]string{"--for", "0"}, 1},
	} {
		var stdout, stderr bytes.Buffer
		if got := runCLI(tt.args, &stdout, &stderr); got != tt.code {
			t.Fatalf("%v: exit=%d want=%d", tt.args, got, tt.code)
		}
	}
}
