// Code generated from docs/tutorials/03-live-and-history.md. DO NOT EDIT.

package liveandhistory

import (
	"context"
	"fmt"
	"log"
	"strings"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
)

func TestPage(t *testing.T) { pages.Run(t, "docs/tutorials/03-live-and-history.md", page) }

func page(step func(int)) {
	step(0)
	ctx := context.Background()
	yard := must(pdiggeroutdoors.NewYard("", nil)) // must is in "Start here"
	defer yard.Close()
	for report, err := range yard.Follow(ctx, &pdiggeroutdoors.FollowOptions{Place: "weighbridge", Since: "-30m"}) {
		if err != nil {
			log.Print(err) // it ends the loop
			break
		}
		line, _, _ := strings.Cut(report.Describe(), "\n")
		fmt.Println(line)
	}
	step(1)
	then := must(yard.At(ctx, "2026-12-03T05:33:20Z", &pdiggeroutdoors.NowOptions{Place: "weighbridge"}))
	fmt.Println(then.Describe())
	step(2)
	old := yard.Stream("yard-a")
	fmt.Println(must(old.Streams(ctx)).Describe())
	day := &pdiggeroutdoors.VisitsOptions{Day: "2026-10-27", Limit: pdiggeroutdoors.Ptr(1)}
	fmt.Println(must(old.Visits(ctx, day)).Describe())
	step(3)
	saved := must(yard.Save(ctx, "weighbridge.ndjson.gz", &pdiggeroutdoors.SaveOptions{Place: "weighbridge"}))
	fmt.Println(saved.Describe())
	step(4)
	replay := must(pdiggeroutdoors.OpenReplay(ctx, "weighbridge.ndjson.gz", nil))
	fmt.Println(must(replay.Now(ctx, nil)).Describe())
	fmt.Println(must(replay.Counts(ctx, &pdiggeroutdoors.CountsOptions{Bucket: "day"})).Describe())
}

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
