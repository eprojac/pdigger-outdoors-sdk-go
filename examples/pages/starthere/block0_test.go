// Code generated from docs/tutorials/00-start-here.md. DO NOT EDIT.

package starthere

import (
	"context"
	"fmt"
	"log"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main0() {
	ctx := context.Background()
	yard := must(pdiggeroutdoors.NewYard("", nil))
	defer yard.Close()
	fmt.Println(must(yard.About(ctx)).Describe())
	fmt.Println(must(yard.Places(ctx)).Describe())
	fmt.Println(must(yard.Streams(ctx)).Describe())
}

// must ends the program when something went wrong. It keeps the tutorials short.
func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
