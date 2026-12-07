package pdiggeroutdoors

import "github.com/eprojac/pdigger-outdoors-sdk-go/internal/bridge"

// The fake unit of package outdoorstest answers with the SDK's own reading and words.
func init() {
	bridge.NewHistory = func(header any, stretch bool) any { return newHistory(header.(*RecordingHeader), stretch) }
	bridge.ReadMessage = func(kind string, data any) (any, error) { return readMessage(kind, data, nil, nil, nil) }
	bridge.ParseTime, bridge.LastMS = parseTime, lastMS
	bridge.Types, bridge.Doubts, bridge.Notes = typeWords, doubtText, noteCodes
}
