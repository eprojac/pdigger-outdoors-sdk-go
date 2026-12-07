// Code generated from docs/tutorials/02-advanced-mode.md. DO NOT EDIT.

package advancedmode

import (
	"context"
	"fmt"
	"log"
	"sync"
	"testing"
	"time"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
)

func TestPage(t *testing.T) { pages.Run(t, "docs/tutorials/02-advanced-mode.md", page) }

func page(step func(int)) {
	step(0)
	ctx := context.Background()
	unit := must(pdiggeroutdoors.NewClient("", nil)) // must is in "Start here"
	defer unit.Close()
	for message, err := range unit.Live(ctx, &pdiggeroutdoors.LiveOptions{Place: "weighbridge"}) {
		if err != nil {
			log.Print(err) // it ends the loop
			break
		}
		switch m := message.(type) {
		case *pdiggeroutdoors.VisitMessage:
			fmt.Println(pdiggeroutdoors.Or(m.Change, "told"), m.Visit.ID)
		case *pdiggeroutdoors.EventMessage:
			fmt.Println(m.Event.Kind, pdiggeroutdoors.Or(m.Event.Visit, ""))
		case *pdiggeroutdoors.NowMessage:
			fmt.Println(m.Now.Vehicles, "vehicles,", m.Now.People, "people")
		}
	}
	step(1)
	message := must(unit.WaitFor(ctx, "left", &pdiggeroutdoors.WaitOptions{Place: "weighbridge", Timeout: time.Minute}))
	fmt.Println(message.Describe())
	step(2)
	options := &pdiggeroutdoors.FramesOptions{Since: "2026-12-03T06:57:00Z", Every: pdiggeroutdoors.Ptr(1.0)}
	for frame, err := range unit.Streams.Frames(ctx, "cam-a", options) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(frame.G, frame.Time.Format(" 15:04:05.000"))
		for _, o := range frame.Objects {
			fmt.Print(", ", pdiggeroutdoors.Or(o.Label, "object"), " ", pdiggeroutdoors.Or(o.Mode, ""))
		}
		fmt.Println()
		if frame.G > 26350 {
			break
		}
	}
	newest := &pdiggeroutdoors.PacketsOptions{Since: "2026-12-03T06:57:03.5Z"}
	for packet, err := range unit.Streams.Packets(ctx, "cam-a", newest) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(packet["schema"], packet["g"])
		break
	}
	step(3)
	first := &pdiggeroutdoors.ListVisitsParams{Place: "weighbridge", Kind: "vehicle", Limit: pdiggeroutdoors.Ptr(2)}
	page := must(unit.API.ListVisits(ctx, first))
	for _, visit := range page.Items {
		fmt.Println(visit.ID)
	}
	fmt.Println("more pages:", page.Next != nil)

	filter := &pdiggeroutdoors.VisitFilter{
		Place:    "weighbridge",
		Complete: pdiggeroutdoors.Ptr(true),
		Limit:    pdiggeroutdoors.Ptr(2),
	}
	for visit, err := range unit.Visits(ctx, filter) { // all pages
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(visit.ID, pdiggeroutdoors.Or(visit.Type, "not known"), pdiggeroutdoors.Or(visit.DurationS, 0))
	}

	path := must(unit.Path(ctx, "weighbridge-V000017", nil))
	fmt.Print(pdiggeroutdoors.Or(path.Units, "no units"))
	for _, p := range path.Points {
		if p.X != nil && p.Y != nil {
			fmt.Printf(" (%.1f, %.1f)", *p.X, *p.Y)
		}
	}
	fmt.Println()
	step(4)
	saved := must(unit.Record(ctx, "live.ndjson", &pdiggeroutdoors.RecordOptions{
		Messages: pdiggeroutdoors.Ptr(5),
		Since:    "-1h",
	}))
	fmt.Println(saved.Describe())
	step(5)
	places := must(unit.API.ListPlaces(ctx))
	nows := make([]*pdiggeroutdoors.Now, len(places))
	var all sync.WaitGroup
	for i, place := range places {
		all.Add(1)
		go func() {
			defer all.Done()
			nows[i] = must(unit.API.GetNow(ctx, place.ID, nil))
		}()
	}
	all.Wait()
	for _, now := range nows {
		fmt.Println(now.Place, now.Vehicles)
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
