// Code generated from README.md. DO NOT EDIT.

package readme

import (
	"context"
	"fmt"
	"log"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

func TestPage(t *testing.T) { pages.Run(t, "README.md", page) }

func page(step func(int)) {
	ctx := context.Background()
	step(0)
	main0()
	step(1)
	replay, err := pdiggeroutdoors.OpenReplay(ctx, "yard.ndjson", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(replay.Describe())

	visits, err := replay.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Place: "weighbridge", Type: "semi_trailer"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(visits.Summary().Describe())
	step(2)
	unit, err := pdiggeroutdoors.NewClient("", nil)
	if err != nil {
		log.Fatal(err)
	}
	defer unit.Close()
	options := &pdiggeroutdoors.LiveOptions{Place: "weighbridge", Kinds: []string{"visit", "event"}, Since: "-20m"}
	for message, err := range unit.Live(ctx, options) {
		if err != nil {
			log.Print(err) // it ends the loop
			break
		}
		fmt.Println(message.Describe())
	}
	step(3)
}

func TestCars(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"type": "car"}))
	yard, err := pdiggeroutdoors.NewYard("http://fake", fake.Options())
	if err != nil {
		t.Fatal(err)
	}
	visits, err := yard.Visits(context.Background(), nil)
	if err != nil || *visits[0].Type() != "car" {
		t.Error(visits, err)
	}
}
