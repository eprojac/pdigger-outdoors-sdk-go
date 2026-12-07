// Code generated from docs/tutorials/04-several-cameras.md. DO NOT EDIT.

package severalcameras

import (
	"context"
	"fmt"
	"log"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
)

func TestPage(t *testing.T) { pages.Run(t, "docs/tutorials/04-several-cameras.md", page) }

func page(step func(int)) {
	step(0)
	ctx := context.Background()
	yard := must(pdiggeroutdoors.NewYard("", nil)) // must is in "Start here"
	defer yard.Close()
	alignment := must(yard.Alignment(ctx, &pdiggeroutdoors.AlignmentOptions{Place: "weighbridge"}))
	fmt.Println(alignment.State)
	fmt.Println(alignment.Describe())
	step(1)
	for _, member := range alignment.Streams {
		apart := "not known"
		if d := member.Disagreement; d != nil && d.After != nil {
			apart = fmt.Sprint(*d.After, " m")
		}
		role, state := pdiggeroutdoors.Or(member.Role, "-"), pdiggeroutdoors.Or(member.State, "-")
		fmt.Println(member.Stream, role, state, pdiggeroutdoors.Or(member.Method, "-"), apart)
	}
	step(2)
	report := must(yard.Visit(ctx, "weighbridge-V000017"))
	for _, view := range report.Visit.Cameras {
		if view.Start != nil && view.End != nil && view.Share != nil {
			fmt.Println(view.Stream, view.Start.Format("15:04:05"), view.End.Format("15:04:05"), *view.Share)
		}
	}
	seen := &pdiggeroutdoors.VisitsOptions{Stream: "cam-c", Complete: pdiggeroutdoors.Ptr(true)}
	fmt.Println(must(yard.Visits(ctx, seen)).Describe())
	step(3)
	for _, report := range must(yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Place: "weighbridge"})) {
		if len(report.Doubts()) == 0 {
			continue
		}
		fmt.Print(report.ID(), " ", report.Complete(), ":")
		for _, doubt := range report.Doubts() {
			fmt.Print(" ", doubt.Code)
		}
		fmt.Println()
	}
	step(4)
	for _, event := range must(yard.Events(ctx, &pdiggeroutdoors.EventsOptions{Kind: "aligned"})) {
		fmt.Println(event.Describe())
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
