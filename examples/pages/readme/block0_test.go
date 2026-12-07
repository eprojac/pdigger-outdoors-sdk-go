// Code generated from README.md. DO NOT EDIT.

package readme

import (
	"context"
	"fmt"
	"log"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main0() {
	ctx := context.Background()
	yard, err := pdiggeroutdoors.NewYard("", nil) // PDIGGER_OUTDOORS_URL, or http://outdoors-orin.local:8130
	if err != nil {
		log.Fatal(err)
	}
	defer yard.Close()

	now, err := yard.Now(ctx, &pdiggeroutdoors.NowOptions{Place: "weighbridge"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(now.Describe())

	report, err := yard.Visit(ctx, "weighbridge-V000017")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(report.Describe())
}
