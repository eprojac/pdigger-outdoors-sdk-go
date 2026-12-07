// Command follow prints a report of every visit as it ends; those of the last hour first.
//
//	go run ./follow [place]
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt) // Ctrl-C ends it
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	yard, err := pdiggeroutdoors.NewYard("", nil)
	if err != nil {
		return err
	}
	defer yard.Close()
	if len(args) > 0 {
		yard = yard.Place(args[0])
	}
	for report, err := range yard.Follow(ctx, &pdiggeroutdoors.FollowOptions{Kind: "all", Since: "-1h"}) {
		if err != nil {
			return err
		}
		fmt.Println(report.Describe())
	}
	return nil
}
