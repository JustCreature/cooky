// Command exam measures how well the assistant does what people want, with the real Gemini and a made-up kitchen. "make exam" runs it.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/JustCreature/cooky/internal/exam"
)

func main() {
	// The app reports every call, and what it needs is in the results.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	o := exam.Options{Key: os.Getenv("GEMINI_API_KEY"), Google: cmp.Or(os.Getenv("GEMINI_URL"), "https://generativelanguage.googleapis.com"), Folder: "exam-results", Out: os.Stdout}
	flag.StringVar(&o.Model, "model", "", "the only model that the app may ask, instead of 3.5 Flash-Lite")
	flag.StringVar(&o.Cases, "cases", "", "only cases with this in their name")
	flag.IntVar(&o.Repeat, "repeat", 1, "how often each case runs, because models answer differently every time")
	flag.IntVar(&o.Limits.Requests, "requests", 400, "how many requests this run may use. A free key has 500 a day for 3.5 Flash-Lite, and the kitchen needs some, too")
	flag.IntVar(&o.Limits.Minute, "per-minute", 10, "requests in a minute")
	flag.IntVar(&o.Limits.Tokens, "tokens-per-minute", 200_000, "tokens of questions in a minute")
	flag.StringVar(&o.Resume, "resume", "", "results of an exam that has stopped, to go on with it")
	flag.StringVar(&o.Compare, "compare", "", "results of another exam, to see what is better and worse now")
	flag.StringVar(&o.Version, "version", "unknown", "of the app, for the results")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := exam.Run(ctx, o)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
