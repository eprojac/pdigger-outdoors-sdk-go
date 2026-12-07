package outdoorstest_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// fakeCase is a request to the fake unit and what it answers (fixtures/vectors/inputs.json, fake).
type fakeCase struct {
	Recording, Field, From, To *string
	Query, Code                string
	Status                     int
	Points, Items              *int
}

// TestTheFakeAnswersAsTheUnit: seconds with 20 decimals, the last point of a path, the ends of a page beyond the data,
// and the order in which the parameters are checked.
func TestTheFakeAnswersAsTheUnit(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "fixtures", "vectors", "inputs.json"))
	var vectors struct{ Fake []fakeCase }
	must(t, 0, json.Unmarshal(must(t, text, err), &vectors))
	equal(t, "vectors", len(vectors.Fake) > 0, true)
	for _, c := range vectors.Fake {
		fake := outdoorstest.New(nil)
		if c.Recording != nil {
			opened, err := outdoorstest.Open(filepath.Join("..", "fixtures", "recordings", *c.Recording), nil)
			fake = must(t, opened, err)
		}
		if c.Code != "" {
			field := "<nil>"
			if c.Field != nil {
				field = *c.Field
			}
			equal(t, c.Query, problem(t, fake, c.Query), fmt.Sprintln(c.Status, c.Code, field))
			continue
		}
		status, reply := get(t, fake, c.Query)
		equal(t, c.Query, status, c.Status)
		for name, want := range map[string]*int{"points": c.Points, "items": c.Items} {
			if got, _ := reply[name].([]any); want != nil {
				equal(t, c.Query+", "+name, len(got), *want)
			}
		}
		for name, want := range map[string]*string{"from": c.From, "to": c.To} {
			if want != nil {
				equal(t, c.Query+", "+name, reply[name], any(*want))
			}
		}
	}
}
