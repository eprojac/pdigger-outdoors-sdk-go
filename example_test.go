package pdiggeroutdoors_test

import (
	"context"
	"errors"
	"fmt"
	"log"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// theYard is a unit that knows one semi-trailer.
func theYard() *pdiggeroutdoors.Options {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	return fake.Options()
}

func Example() {
	ctx := context.Background()
	yard, err := pdiggeroutdoors.NewYard("", theYard()) // without a fake unit: NewYard("", nil)
	if err != nil {
		log.Fatal(err)
	}
	defer yard.Close()
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2h"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(visits.Describe())
	// Output:
	// semi-trailer weighbridge-V000001, 2026-12-03 05:31:20Z to 05:34:02Z (2 min 42 s), complete
	//   seen by 1 camera: cam-a
}

func ExampleYard_Follow() {
	yard, err := pdiggeroutdoors.NewYard("", theYard())
	if err != nil {
		log.Fatal(err)
	}
	defer yard.Close()
	for report, err := range yard.Follow(context.Background(), &pdiggeroutdoors.FollowOptions{Since: "-2h"}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(report.ID(), report.Complete())
		break // it would go on as long as you read
	}
	// Output: weighbridge-V000001 true
}

func ExampleOpenReplay() {
	ctx := context.Background()
	replay, err := pdiggeroutdoors.OpenReplay(ctx, "fixtures/recordings/yard-synthetic.ndjson", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(replay.Describe())
	now, err := replay.Now(ctx, &pdiggeroutdoors.NowOptions{Place: "loading-yard"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(now.Describe())
	// Output:
	// recording of yard-unit (Yard unit): 3 places, 6 streams, 72 messages, 19 visits, 2026-10-27 08:15:00Z to 2026-12-03 07:00:00Z
	// loading-yard, 2026-10-27 16:35:03Z, from history: 1 vehicle
	//   skid-steer loading-yard-V000004, 10 % full, seen by yard-a
}

func ExampleOutdoorsClient_Live() {
	unit, err := pdiggeroutdoors.NewClient("", theYard())
	if err != nil {
		log.Fatal(err)
	}
	defer unit.Close()
	for message, err := range unit.Live(context.Background(), &pdiggeroutdoors.LiveOptions{Since: "-2h"}) {
		if err != nil {
			log.Fatal(err)
		}
		if m, ok := message.(*pdiggeroutdoors.VisitMessage); ok {
			fmt.Println(*m.Change, m.Visit.ID)
			break
		}
	}
	// Output: closed weighbridge-V000001
}

func ExampleError() {
	yard, err := pdiggeroutdoors.NewYard("", theYard())
	if err != nil {
		log.Fatal(err)
	}
	defer yard.Close()
	_, err = yard.Visit(context.Background(), "weighbridge-V000999")
	var e *pdiggeroutdoors.Error
	if errors.As(err, &e) && e.Code == pdiggeroutdoors.CodeNotFound {
		fmt.Println(e)
	}
	// Output: HTTP 404 not_found: no visit 'weighbridge-V000999' (field visit)
}

func ExampleOr() {
	v := &pdiggeroutdoors.Visit{Type: pdiggeroutdoors.Ptr("car")}
	fmt.Println(pdiggeroutdoors.Or(v.Type, "not known"), pdiggeroutdoors.Or(v.MergedInto, "not merged"))
	// Output: car not merged
}
