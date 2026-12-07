// Command counts prints how many vehicles came and left in the last two days, hour by hour.
//
//	go run ./counts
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
	counts, err := yard.Counts(ctx, &pdiggeroutdoors.CountsOptions{Last: "2d"})
	if err != nil {
		return err
	}
	fmt.Println(counts.Describe())
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2d"})
	if err != nil {
		return err
	}
	fmt.Println(visits.Summary().Describe())
	return nil
}
