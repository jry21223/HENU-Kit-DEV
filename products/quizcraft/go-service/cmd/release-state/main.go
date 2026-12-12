package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	quizcraft "henukit.dev/quizcraft"
)

func main() {
	if err := run(os.Args[1:]); errors.Is(err, flag.ErrHelp) {
		return
	} else if err != nil {
		fmt.Fprintln(os.Stderr, "QuizCraft release state could not be verified; retain maintenance and check target/schema evidence through the original release owner")
		os.Exit(1)
	}
}
func run(args []string) error {
	flags := flag.NewFlagSet("release-state", flag.ContinueOnError)
	directory := flags.String("directory", "db/migrations", "exact verified migration directory")
	snapshot := flags.String("snapshot", "", "existing exported read-only snapshot")
	checkMedia := flags.Bool("check-media", false, "check verified consumer audio inventory on stdin")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	url := os.Getenv("QUIZCRAFT_V2_DATABASE_URL")
	if err := quizcraft.RequireQuizcraftV2DatabaseURL(url); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = quizcraft.RequireQuizcraftV2Target(ctx, pool); err != nil {
		return err
	}
	var report quizcraft.ReleaseState
	if *checkMedia {
		const maxInventory = 4 << 20
		input, readErr := io.ReadAll(io.LimitReader(os.Stdin, maxInventory+1))
		var available []string
		if readErr != nil || len(input) > maxInventory || json.Unmarshal(input, &available) != nil || available == nil {
			return errors.New("invalid audio inventory")
		}
		report, err = quizcraft.ReadReleaseStateForMedia(ctx, pool, *directory, *snapshot, available)
	} else {
		report, err = quizcraft.ReadReleaseState(ctx, pool, *directory, *snapshot)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
