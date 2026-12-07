// Code generated from docs/tutorials/01-simple-mode.md. DO NOT EDIT.

package simplemode

import (
	"context"
	"fmt"
	"log"
	"strings"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
)

func TestPage(t *testing.T) { pages.Run(t, "docs/tutorials/01-simple-mode.md", page) }

func page(step func(int)) {
	step(0)
	ctx := context.Background()
	yard := must(pdiggeroutdoors.NewYard("", nil)) // must is in "Start here"
	defer yard.Close()

	now := must(yard.Now(ctx, &pdiggeroutdoors.NowOptions{Place: "weighbridge"}))
	fmt.Println(now.Vehicles, now.People)
	then := must(yard.At(ctx, "2026-12-03T05:33:20Z", &pdiggeroutdoors.NowOptions{Place: "weighbridge"}))
	fmt.Println(then.Describe())
	step(1)
	for now, err := range yard.Watch(ctx, &pdiggeroutdoors.NowOptions{Place: "weighbridge"}) {
		if err != nil {
			log.Fatal(err)
		}
		if now.People > 0 {
			fmt.Println(now.Describe())
			break
		}
	}
	step(2)
	latest := must(yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{
		Place: "weighbridge",
		Last:  "75m",
		Kind:  "all",
		Limit: pdiggeroutdoors.Ptr(3),
	}))
	for _, report := range latest {
		fmt.Println(report.Describe())
	}
	step(3)
	report := must(yard.Visit(ctx, "weighbridge-V000017"))
	fmt.Println(report.Noun(), "|", report.Start(), "|", pdiggeroutdoors.Or(report.DurationS(), 0))
	came, left := pdiggeroutdoors.Or(report.LoadCame(), "not known"), pdiggeroutdoors.Or(report.LoadLeft(), "not known")
	change, sure := pdiggeroutdoors.Or(report.LoadChange(), "not known"), pdiggeroutdoors.Or(report.LoadSure(), 0)
	fmt.Println(came, "->", left, "|", change, "|", sure)
	fmt.Println(report.Cameras(), report.Complete(), report.Why())
	step(4)
	for _, id := range []string{"weighbridge-V000022", "weighbridge-V000019"} {
		report := must(yard.Visit(ctx, id))
		lines := strings.Split(report.Describe(), "\n")
		fmt.Println(report.Complete(), lines[len(lines)-1])
	}
	step(5)
	all := must(yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Place: "weighbridge"}))
	fmt.Println(all.Summary().Describe())
	step(6)
	counts := must(yard.Counts(ctx, &pdiggeroutdoors.CountsOptions{
		Place: "weighbridge",
		Since: "2026-12-03T05:00:00Z",
		Until: "2026-12-03T07:00:00Z",
	}))
	fmt.Println(counts.Describe())
	events := must(yard.Events(ctx, &pdiggeroutdoors.EventsOptions{
		Visit: "weighbridge-V000017",
		Limit: pdiggeroutdoors.Ptr(4),
	}))
	fmt.Println(events.Describe())
	step(7)
	scale := yard.Place("weighbridge")
	roof := yard.Stream("cam-c")
	there, seen := must(scale.Visits(ctx, nil)), must(roof.Visits(ctx, nil))
	fmt.Println(len(there), "visits at the place,", len(seen), "of them seen by cam-c")
	step(8)
	picture := must(yard.Picture(ctx, &pdiggeroutdoors.PictureOptions{Stream: "cam-a"}))
	if err := picture.Save("now.jpg"); err != nil {
		log.Fatal(err)
	}
	picture = must(yard.Picture(ctx, &pdiggeroutdoors.PictureOptions{Visit: "weighbridge-V000017", When: "arrived"}))
	if err := picture.Save("truck.jpg"); err != nil {
		log.Fatal(err)
	}
	saved := must(yard.Save(ctx, "thursday.ndjson.gz", &pdiggeroutdoors.SaveOptions{Day: "2026-12-03"}))
	fmt.Println(saved.Describe())
}

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
