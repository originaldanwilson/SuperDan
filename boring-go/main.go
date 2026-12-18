package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"
)

func parseArgs(args []string, now time.Time, out io.Writer) (time.Time, error) {
	fs := flag.NewFlagSet("boring", flag.ContinueOnError)
	fs.SetOutput(out)
	until := fs.String("until", "", "stop at HH:MM today (24-hour local time)")
	minutes := fs.Int64("for", 0, "stop after MINUTES minutes")
	fs.Usage = func() {
		fmt.Fprintln(out, "Periodically switch windows using Alt+Tab. Ctrl+C stops the program.")
		fmt.Fprintln(out, "\nUsage: boring.exe [--until HH:MM | --for MINUTES]")
		fs.PrintDefaults()
		fmt.Fprintln(out, "\nExamples:\n  boring.exe\n  boring.exe --until 17:30\n  boring.exe --for 60")
	}
	if err := fs.Parse(args); err != nil {
		return time.Time{}, err
	}
	if fs.NArg() != 0 {
		return time.Time{}, fmt.Errorf("unexpected argument: %s", fs.Arg(0))
	}
	seen := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	if seen["until"] && seen["for"] {
		return time.Time{}, errors.New("--until and --for cannot be used together")
	}
	if seen["until"] {
		t, err := time.Parse("15:04", *until)
		if err != nil {
			return time.Time{}, fmt.Errorf("%q is not a valid time; use HH:MM (e.g. 17:30)", *until)
		}
		stop := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !stop.After(now) {
			return time.Time{}, fmt.Errorf("%s is already in the past", *until)
		}
		return stop, nil
	}
	if seen["for"] {
		const maxMinutes = int64((1<<63 - 1) / time.Minute)
		if *minutes <= 0 || *minutes > maxMinutes {
			return time.Time{}, errors.New("--for requires a positive number of minutes within the supported duration range")
		}
		return now.Add(time.Duration(*minutes) * time.Minute), nil
	}
	return time.Time{}, nil
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	stop, err := parseArgs(args, time.Now(), stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	kb, err := newKeyboard()
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if !stop.IsZero() {
		var deadlineCancel context.CancelFunc
		ctx, deadlineCancel = context.WithDeadline(ctx, stop)
		defer deadlineCancel()
		fmt.Fprintf(stdout, "Running until %s (Ctrl+C to stop early)\n", stop.Format("15:04"))
	} else {
		fmt.Fprintln(stdout, "Running until Ctrl+C")
	}
	if err := sleepLoop(ctx, kb, stop, stdout); err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		fmt.Fprintf(stdout, "\nReached stop time %s — mission completed.\n", stop.Format("15:04"))
	} else {
		fmt.Fprintln(stdout, "\nMission completed.")
	}
	return 0
}

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}
