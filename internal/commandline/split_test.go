package commandline

import (
	"reflect"
	"testing"
)

func TestSplitPreservesSessionArguments(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		input string
		want  []string
	}{
		{`command "two  spaces"`, []string{"command", "two  spaces"}},
		{`command "" '' end`, []string{"command", "", "", "end"}},
		{`command 'literal\backslash'`, []string{"command", `literal\backslash`}},
		{`command escaped\ space`, []string{"command", "escaped space"}},
		{`command 'literal$variable'`, []string{"command", "literal$variable"}},
	} {
		arguments, err := Split(test.input)
		if err != nil || !reflect.DeepEqual(arguments, test.want) {
			t.Fatalf("Split(%q)=%q,%v want %q", test.input, arguments, err, test.want)
		}
	}
	for _, input := range []string{`command "unterminated`, `command 'unterminated`, `command trailing\`} {
		if _, err := Split(input); err == nil {
			t.Fatalf("accepted incomplete command %q", input)
		}
	}
}
