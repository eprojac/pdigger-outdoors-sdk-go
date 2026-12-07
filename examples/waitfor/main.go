// Command waitfor waits until a vehicle stands on the scale (advanced mode).
//
//	go run ./waitfor
//
// Zones are the zones its middle is in. Whether all of it is on the scale is told by its visit (Whole).
package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func onTheScale(message pdiggeroutdoors.Message) bool {
	now, ok := message.(*pdiggeroutdoors.NowMessage)
	return ok && slices.ContainsFunc(now.Now.Objects, func(o pdiggeroutdoors.YardObject) bool {
		return pdiggeroutdoors.Or(o.Kind, "") == "vehicle" && pdiggeroutdoors.Or(o.State, "") == "standing" &&
			slices.Contains(o.Zones, "scale")
	})
}

func run(ctx context.Context) error {
	unit, err := pdiggeroutdoors.NewClient("", nil)
	if err != nil {
		return err
	}
	defer unit.Close()
	message, err := unit.WaitForFunc(ctx, onTheScale, &pdiggeroutdoors.WaitOptions{
		Kinds: []string{"now"}, Timeout: time.Hour})
	if err != nil {
		return err
	}
	fmt.Println(message.(*pdiggeroutdoors.NowMessage).Now.Describe())
	return nil
}
