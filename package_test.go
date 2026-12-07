package pdiggeroutdoors

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The package as a whole: its files, its names, and the contract they follow.

func fileText(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// spec is the contract, from a heading (or other text) to the next one; "" is its end.
func spec(t testing.TB, from, to string) string {
	t.Helper()
	text := fileText(t, "spec/SDK-DESIGN.md")
	start := strings.Index(text, from)
	if start < 0 {
		t.Fatalf("the contract has no %q", from)
	}
	text = text[start:]
	if to == "" {
		return text
	}
	end := strings.Index(text, to)
	if end < 0 {
		t.Fatalf("the contract has no %q after %q", to, from)
	}
	return text[:end]
}

func has(t testing.TB, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Errorf("not there: %s", part)
	}
}

func sameSet(t testing.TB, what string, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

func TestTheVersion(t *testing.T) {
	is(t, "user agent", UserAgent, "pdigger-outdoors-sdk-go/"+Version)
	has(t, spec(t, "## 1.", "## 2."), "`"+UserAgent+"`")
	has(t, fileText(t, "CHANGELOG.md"), "## "+Version+" ")
}

func TestTheAddress(t *testing.T) {
	is(t, "address", DefaultURL, "http://outdoors-orin.local:8130")
	is(t, "variable", EnvURL, "PDIGGER_OUTDOORS_URL")
	has(t, spec(t, "### 3.2 ", "### 3.3 "), "`"+DefaultURL+"`")
	has(t, spec(t, "### 3.2 ", "### 3.3 "), "`"+EnvURL+"`")
}

func TestTheLicence(t *testing.T) {
	for _, name := range []string{"LICENSE", "NOTICE"} {
		has(t, fileText(t, name), "Apache License")
	}
}

func TestTheStandardLibraryIsEnough(t *testing.T) {
	is(t, "go.mod", fileText(t, "go.mod"), "module github.com/eprojac/pdigger-outdoors-sdk-go\n\ngo 1.23\n")
	for _, name := range []string{"examples", "tools"} {
		want := "module github.com/eprojac/pdigger-outdoors-sdk-go/" + name + "\n\ngo 1.23\n\n" +
			"require github.com/eprojac/pdigger-outdoors-sdk-go v" + Version + "\n\n" +
			"replace github.com/eprojac/pdigger-outdoors-sdk-go => ../\n"
		is(t, name+"/go.mod", fileText(t, name+"/go.mod"), want)
	}
}

// goName is a name of the contract as Go writes it.
func goName(name string) string {
	var out string
	for _, word := range strings.Split(name, "_") {
		if word == "id" || word == "api" {
			out += strings.ToUpper(word)
		} else {
			out += strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return out
}

// argument is an argument of a call; its method in Go takes it by its place, or as a field of its options.
var argument = regexp.MustCompile(`^(\w+)(=True)?$`)

// checkCall checks a method's arguments: after ctx come those without a name, then the options.
func checkCall(t *testing.T, owner reflect.Type, call string, arguments []string) {
	t.Helper()
	method, ok := owner.MethodByName(goName(call))
	if !ok {
		t.Errorf("%v has no %s", owner, goName(call))
		return
	}
	var fields []string
	byPlace := 0
	for i := 1; i < method.Type.NumIn(); i++ { // 0 is the receiver
		in := method.Type.In(i)
		if in.Kind() == reflect.Pointer {
			for f := range in.Elem().NumField() {
				fields = append(fields, in.Elem().Field(f).Name)
			}
		} else if in.String() != "context.Context" {
			byPlace++
		}
	}
	var wanted []string
	for _, a := range arguments {
		m := argument.FindStringSubmatch(a)
		if m == nil {
			t.Fatalf("%s: not an argument: %q", call, a)
		}
		name := goName(m[1])
		if m[2] != "" { // a flag that is true when nothing is said
			name = "No" + name
		}
		wanted = append(wanted, name)
	}
	if byPlace > len(wanted) {
		t.Errorf("%s: %d arguments by place, the contract has %v", call, byPlace, wanted)
		return
	}
	sameSet(t, call, fields, wanted[byPlace:])
}

// callsOf are the calls in the first column of a table of the contract, such as "now(place, kind)", with their arguments.
func callsOf(t testing.TB, table string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, row := range regexp.MustCompile("(?m)^\\| ([^|]+) \\|").FindAllStringSubmatch(table, -1) {
		for _, call := range regexp.MustCompile("`([\\w.]+)\\(([^`]*)\\)`").FindAllStringSubmatch(row[1], -1) {
			arguments := []string{}
			if call[2] != "" {
				arguments = strings.Split(call[2], ", ")
			}
			out[call[1]] = append(out[call[1]], arguments...)
		}
	}
	return out
}

func methodsOf(owner reflect.Type) []string {
	var out []string
	for i := range owner.NumMethod() {
		out = append(out, owner.Method(i).Name)
	}
	return out
}

func TestSimpleModeIsTheSameForAUnitAndARecording(t *testing.T) {
	calls := callsOf(t, spec(t, "### 2.1 ", "### 2.2 "))
	is(t, "calls", len(calls), 17)
	yard, replay := reflect.TypeFor[*Yard](), reflect.TypeFor[*Replay]()
	var both []string
	for call, arguments := range calls {
		switch call {
		case "about", "save":
			checkCall(t, yard, call, arguments)
		case "summary":
			checkCall(t, replay, call, arguments)
		case "place", "stream":
			checkCall(t, yard, call, arguments)
			checkCall(t, replay, call, arguments)
		default:
			both = append(both, goName(call))
			checkCall(t, yard, call, arguments)
			checkCall(t, replay, call, arguments)
		}
	}
	sameSet(t, "Source", methodsOf(reflect.TypeFor[Source]()), both)
	sameSet(t, "Yard", methodsOf(yard), append([]string{"About", "Save", "Place", "Stream", "URL", "Close"}, both...))
	sameSet(t, "Replay", methodsOf(replay), append([]string{"Summary", "Place", "Stream", "Describe", "ToMap", "MarshalJSON",
		"Header", "Messages", "Skipped", "String", "GoString"}, both...))
}

func TestAdvancedMode(t *testing.T) {
	calls := callsOf(t, spec(t, "## 3. The client", "### 3.1 "))
	is(t, "calls", len(calls), 16)
	client, streams := reflect.TypeFor[*OutdoorsClient](), reflect.TypeFor[*Streams]()
	inClient, inStreams := []string{"URL", "Close", "WaitForFunc"}, []string{} // Go has one name for each kind of "what"
	all := func(operation string) []string {                                   // with since and until, and without the pages
		return strings.Split(strings.NewReplacer("from", "since", "to", "until", ", cursor", "").Replace(
			strings.Join(parametersOf(t)[operation], ", ")), ", ")
	}
	for call, arguments := range calls {
		switch call {
		case "visits":
			arguments = all("listVisits")
		case "events":
			arguments = all("listEvents")
		case "record":
			arguments[slices.Index(arguments, "seconds")] = "duration" // a time.Duration
		}
		if name, ok := strings.CutPrefix(call, "streams."); ok {
			inStreams = append(inStreams, goName(name))
			checkCall(t, streams, name, arguments)
		} else {
			inClient = append(inClient, goName(call))
			checkCall(t, client, call, arguments)
		}
	}
	sameSet(t, "client", methodsOf(client), inClient)
	sameSet(t, "streams", methodsOf(streams), inStreams)
}

// parametersOf are the operations of the API, each with its parameters: those in its path first.
func parametersOf(t testing.TB) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	rows := regexp.MustCompile("(?m)^\\| (\\w+) \\| `(/[^`]*)`[^|]*\\|([^|]*)\\|").FindAllStringSubmatch(
		spec(t, "### 3.3 ", "### 3.4 "), -1)
	for _, row := range rows {
		names := []string{}
		for _, text := range row[2:] {
			for _, m := range regexp.MustCompile("[{`]([\\w-]+)[}`]").FindAllStringSubmatch(text, -1) {
				names = append(names, strings.ToLower(strings.ReplaceAll(m[1], "-", "_")))
			}
		}
		out[row[1]] = names
	}
	return out
}

func TestEveryOperationIsThere(t *testing.T) {
	operations := parametersOf(t)
	is(t, "operations", len(operations), 22)
	api := reflect.TypeFor[*API]()
	var methods []string
	for operation, parameters := range operations {
		name := strings.Replace(operation, "OpenApi", "OpenAPI", 1)
		methods = append(methods, strings.ToUpper(name[:1])+name[1:])
		checkCall(t, api, name, parameters)
	}
	sameSet(t, "methods", methodsOf(api), methods)
	replies := loadInner[struct{ Replies []struct{ Operation string } }](t, "api/INDEX.json").Replies
	for operation := range operations {
		there := slices.ContainsFunc(replies, func(r struct{ Operation string }) bool { return r.Operation == operation })
		is(t, operation, there, true)
	}
}

func TestOptionsOfTheClients(t *testing.T) {
	var names []string
	for i := range reflect.TypeFor[Options]().NumField() {
		names = append(names, reflect.TypeFor[Options]().Field(i).Name)
	}
	sameSet(t, "options", names, []string{"Token", "Timeout", "StreamTimeout", "Retries", "Headers", "Transport", "Sleep",
		"Seed", "Logger"})
}

func TestTheContractNamesEveryErrorCode(t *testing.T) {
	mine := regexp.MustCompile(`Code\w+ +ErrorCode = "(\w+)"`).FindAllStringSubmatch(fileText(t, "errors.go"), -1)
	var codes, listed []string
	for _, m := range mine {
		codes = append(codes, m[1])
	}
	rows := regexp.MustCompile("(?m)^\\| (`[^|]*) \\| (?:API|SDK)").FindAllStringSubmatch(spec(t, "### 3.4 ", "## 4."), -1)
	for _, row := range rows {
		for _, m := range regexp.MustCompile("`(\\w+)`").FindAllStringSubmatch(row[1], -1) {
			listed = append(listed, m[1])
		}
	}
	is(t, "codes", len(listed), 13)
	sameSet(t, "codes", codes, listed)
}

func TestTheContractNamesEveryWord(t *testing.T) {
	words := spec(t, "### 6.1 ", "### 6.2 ")
	for _, w := range typeWords {
		has(t, words, "`"+w[0]+"` | "+w[1]+" | "+w[2]+" |")
	}
	is(t, "types", len(regexp.MustCompile("\\| `\\w+` \\| ").FindAllString(words, -1)), len(typeWords))
	flat := strings.Join(strings.Fields(spec(t, "### 6.1 ", "### 6.5 ")), " ")
	for _, table := range []map[string]string{doubtText, alignmentWords, cargoNames, changeWords, reasonWords} {
		for code, said := range table {
			if !regexp.MustCompile("`" + code + "` " + regexp.QuoteMeta(said) + "[;,. ]").MatchString(flat) {
				t.Errorf("the contract does not say %q of `%s`", said, code)
			}
		}
	}
	for code := range noteCodes {
		is(t, code, doubtText[code] != "", true)
	}
	sameSet(t, "notes", slices.Collect(maps.Keys(noteCodes)), []string{"one_camera", "stitched", "merged", "pieces", "camera_id_reused"})
}

func TestTheContractNamesEveryColumn(t *testing.T) {
	var columns []string
	for _, row := range regexp.MustCompile("(?m)^\\| (`[^|]*) \\|").FindAllStringSubmatch(
		spec(t, "**The row**", "### 6.3 "), -1) {
		for _, m := range regexp.MustCompile("`(\\w+)`").FindAllStringSubmatch(row[1], -1) {
			columns = append(columns, m[1])
		}
	}
	v, err := readVisit(aVisit("v", nil))
	is(t, "error", err, nil)
	sameSet(t, "columns", slices.Collect(maps.Keys((&VisitReport{Visit: v}).ToMap())), columns)
}
