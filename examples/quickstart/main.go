// Command quickstart prints what is in the yard now, and what came in the last two hours.
//
//	go run ./quickstart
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
		now, err := yard.Now(ctx, &pdiggeroutdoors.NowOptions{Place: place.ID})
		if err != nil {
			return err
		}
		fmt.Println(now.Describe())
	}
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2h"})
	if err != nil {
		return err
	}
	fmt.Println(visits.Describe())
	return nil
}
