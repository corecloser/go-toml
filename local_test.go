package toml_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"go.farcloser.world/toml"
)

// TestTheLocalTypesAreWhatIsPromised holds the three local types, which are the
// decoder's, to the fields and methods this package documents: an upgrade of the
// decoder that changes one changes this package's API, and fails here.
func TestTheLocalTypesAreWhatIsPromised(t *testing.T) {
	t.Parallel()

	const (
		asTime    = "AsTime func(*time.Location) time.Time"
		marshal   = "MarshalText func() ([]uint8, error)"
		spell     = "String func() string"
		unmarshal = "UnmarshalText func([]uint8) error"
	)

	cases := map[string]struct {
		of      reflect.Type
		fields  []string
		methods []string
	}{
		"LocalDate": {
			of:      reflect.TypeFor[toml.LocalDate](),
			fields:  []string{"Year int", "Month int", "Day int"},
			methods: []string{asTime, marshal, spell, unmarshal},
		},
		"LocalTime": {
			of:      reflect.TypeFor[toml.LocalTime](),
			fields:  []string{"Hour int", "Minute int", "Second int", "Nanosecond int", "Precision int"},
			methods: []string{marshal, spell, unmarshal},
		},
		"LocalDateTime": {
			of:      reflect.TypeFor[toml.LocalDateTime](),
			fields:  []string{"LocalDate toml.LocalDate", "LocalTime toml.LocalTime"},
			methods: []string{asTime, marshal, spell, unmarshal},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var fields []string
			for field := range tc.of.Fields() {
				fields = append(fields, field.Name+" "+field.Type.String())
			}

			if !slices.Equal(fields, tc.fields) {
				t.Errorf("the fields are %q, want %q", fields, tc.fields)
			}

			// The methods of a pointer: every method a value of the type has.
			var methods []string

			value := reflect.New(tc.of)
			for method := range value.Type().Methods() {
				methods = append(methods, method.Name+" "+value.MethodByName(method.Name).Type().String())
			}

			if !slices.Equal(methods, tc.methods) {
				t.Errorf("the methods are %q, want %q", methods, tc.methods)
			}
		})
	}
}

// TestTheLocalTypesSpellAsTOMLDoes holds the methods promised to what they are
// documented to do.
func TestTheLocalTypesSpellAsTOMLDoes(t *testing.T) {
	t.Parallel()

	// Half a second, in nanoseconds.
	const half = 500_000_000

	date := toml.LocalDate{Year: 2026, Month: 1, Day: 2}
	clock := toml.LocalTime{Hour: 3, Minute: 4, Second: 5, Nanosecond: half}
	both := toml.LocalDateTime{LocalDate: date, LocalTime: clock}

	spelled := map[string]struct {
		got  string
		want string
	}{
		"a date": {date.String(), "2026-01-02"},
		"a time": {clock.String(), "03:04:05.5"},
		"a time, to three digits": {
			toml.LocalTime{Hour: 3, Nanosecond: half, Precision: 3}.String(),
			"03:00:00.500",
		},
		"a time, whole": {toml.LocalTime{Hour: 3}.String(), "03:00:00"},
		"a date-time":   {both.String(), "2026-01-02T03:04:05.5"},
	}

	for name, tc := range spelled {
		if tc.got != tc.want {
			t.Errorf("%s is spelled %q, want %q", name, tc.got, tc.want)
		}
	}

	zone := time.FixedZone("east", 2*60*60)

	if got, want := date.AsTime(zone), time.Date(2026, time.January, 2, 0, 0, 0, 0, zone); !got.Equal(want) {
		t.Errorf("the date in a zone is %v, want %v", got, want)
	}

	if got, want := both.AsTime(zone), time.Date(2026, time.January, 2, 3, 4, 5, half, zone); !got.Equal(want) {
		t.Errorf("the date-time in a zone is %v, want %v", got, want)
	}

	var (
		readDate toml.LocalDate
		readTime toml.LocalTime
		readBoth toml.LocalDateTime
	)

	for name, read := range map[string]error{
		"a date":      readDate.UnmarshalText([]byte("2026-01-02")),
		"a time":      readTime.UnmarshalText([]byte("03:04:05.5")),
		"a date-time": readBoth.UnmarshalText([]byte("2026-01-02T03:04:05.5")),
	} {
		if read != nil {
			t.Errorf("UnmarshalText of %s = %v", name, read)
		}
	}

	if readDate != date {
		t.Errorf("the date read is %v, want %v", readDate, date)
	}

	if readTime.String() != clock.String() || readBoth.String() != both.String() {
		t.Errorf("the time and date-time read are %v and %v, want %v and %v", readTime, readBoth, clock, both)
	}

	for name, text := range map[string]func() ([]byte, error){
		"2026-01-02":            date.MarshalText,
		"03:04:05.5":            clock.MarshalText,
		"2026-01-02T03:04:05.5": both.MarshalText,
	} {
		if got, err := text(); err != nil || string(got) != name {
			t.Errorf("MarshalText = %q, %v, want %q", got, err, name)
		}
	}
}
