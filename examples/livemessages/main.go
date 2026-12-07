// Command livemessages prints everything the unit tells of as it happens, but for the pictures of every second (advanced
// mode).
//
//	go run ./livemessages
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
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	unit, err := pdiggeroutdoors.NewClient("", nil)
	if err != nil {
		return err
	}
	defer unit.Close()
	kinds := []string{"visit", "event", "alignment", "stream"}
	for message, err := range unit.Live(ctx, &pdiggeroutdoors.LiveOptions{Kinds: kinds}) {
		if err != nil {
			return err
		}
		fmt.Println(message.Describe())
	}
	return nil
}
