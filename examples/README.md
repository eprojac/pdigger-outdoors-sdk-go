# Examples

Run these commands in this folder. It is a Go module of its own that uses the SDK in the folder above. Say where your unit
is, if it is not at `http://outdoors-orin.local:8130`:

```sh
export PDIGGER_OUTDOORS_URL=http://outdoors-orin.local:8130
```

| Folder | What it does | Run it |
|---|---|---|
| [quickstart](quickstart/main.go) | what is in the yard now, and what came in the last two hours | `go run ./quickstart` |
| [follow](follow/main.go) | a report of every visit as it ends | `go run ./follow` |
| [watch](watch/main.go) | what is at a place, whenever it changes | `go run ./watch weighbridge` |
| [historytocsv](historytocsv/main.go) | the visits of a day as a table | `go run ./historytocsv 2026-11-06 visits.csv` |
| [counts](counts/main.go) | how many came and left, hour by hour | `go run ./counts` |
| [pictures](pictures/main.go) | a picture of every vehicle of the last hour | `go run ./pictures` |
| [cameras](cameras/main.go) | do the cameras agree, and what did each of them see? | `go run ./cameras` |
| [save](save/main.go) | a day in a file | `go run ./save 2026-11-06 day.ndjson.gz` |
| [replay](replay/main.go) | what a saved file tells; no unit needed | `go run ./replay ../fixtures/recordings/yard-synthetic.ndjson` |
| [errors](errors/main.go) | what to do when something goes wrong | `go run ./errors` |
| [livemessages](livemessages/main.go) | everything the unit tells of as it happens (advanced mode) | `go run ./livemessages` |
| [waitfor](waitfor/main.go) | wait until a vehicle stands on the scale (advanced mode) | `go run ./waitfor` |
| [frames](frames/main.go) | what one camera sees, picture by picture (advanced mode) | `go run ./frames cam-a` |
| [record](record/main.go) | record the live messages (advanced mode) | `go run ./record live.ndjson.gz 1m` |
| [myprogram](myprogram/myprogram_test.go) | how to test your own program without a unit | `go test ./myprogram` |

`go test ./...` runs them all against the fake unit.
