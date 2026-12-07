// Command errors shows what to do when something goes wrong.
//
//	go run ./errors
package main

import (
	"context"
	"errors"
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
	now, err := yard.Now(ctx, nil)
	var e *pdiggeroutdoors.Error
	if errors.As(err, &e) {
		switch e.Code {
		case pdiggeroutdoors.CodeWhichPlace:
			places, err := yard.Places(ctx)
			if err != nil {
				return err
			}
			for _, place := range places {
				fmt.Println("there is the place", place.ID)
			}
			return nil
		case pdiggeroutdoors.CodeTransport, pdiggeroutdoors.CodeNotReady:
			fmt.Println("the unit does not answer; try again later")
			return nil
		}
	}
	if err != nil {
		return err
	}
	fmt.Println(now.Describe())
	return nil
}
