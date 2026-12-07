// Command cameras prints whether the cameras of every place agree, and how much of each visit each of them saw.
//
//	go run ./cameras
package main

import (
	"context"
	"fmt"
	"log"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	yard, err := pdiggeroutdoors.NewYard("", nil)
	if err != nil {
		return err
	}
	defer yard.Close()
	places, err := yard.Places(ctx)
	if err != nil {
		return err
	}
	for _, place := range places {
		alignment, err := yard.Alignment(ctx, &pdiggeroutdoors.AlignmentOptions{Place: place.ID})
		if err != nil {
			return err
		}
		fmt.Println(alignment.Describe())
	}
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "1h"})
	if err != nil {
		return err
	}
	for _, report := range visits {
		fmt.Print(report.ID())
		for _, camera := range report.Visit.Cameras {
			if camera.Share != nil {
				fmt.Printf(", %s %.0f%%", camera.Stream, 100**camera.Share)
			}
		}
		fmt.Println()
	}
	return nil
}
