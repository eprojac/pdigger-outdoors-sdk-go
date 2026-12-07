// Package pdiggeroutdoors is the Go SDK for the pDigger Outdoors yard unit: the box that watches a yard with its cameras,
// and says which vehicles and people came, what they did there, what they carried, and when they left.
//
// # Simple mode
//
// A [Yard] asks a unit, a [Replay] a recording; both answer the same questions (a [Source] is either):
//
//	yard, err := pdiggeroutdoors.NewYard("", nil) // http://outdoors-orin.local:8130
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer yard.Close()
//	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2h"})
//	if err != nil {
//		log.Fatal(err)
//	}
//	fmt.Println(visits.Describe())
//
// Every result has Describe (plain English) and ToMap (plain data). [Yard.Follow] and [Yard.Watch] go on as long as you
// read:
//
//	for visit, err := range yard.Follow(ctx, nil) {
//		if err != nil {
//			log.Fatal(err)
//		}
//		fmt.Println(visit.Describe())
//	}
//
// # Advanced mode
//
// An [OutdoorsClient] gives everything the unit's API has: live messages that go on after a break without a hole, the
// frames and raw packets of every camera, recordings, and in its field API one method for each of the 22 operations.
//
// # Errors
//
// Every error of the unit or of the SDK is an [*Error] with a code. Decide on the code:
//
//	if e := pdiggeroutdoors.AsError(err); e != nil && e.Code == pdiggeroutdoors.CodeNoData {
//		fmt.Println("nothing yet")
//	}
//
// # Tests
//
// Package outdoorstest has a fake unit that runs inside your test, without a network.
//
// # What a pointer means
//
// What the unit may leave out is a pointer, nil when it did. [Or] gives the value or another one, [Ptr] makes a pointer
// for an option:
//
//	fmt.Println(pdiggeroutdoors.Or(visit.Visit.Type, "not known"))
//	yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Limit: pdiggeroutdoors.Ptr(20)})
package pdiggeroutdoors
