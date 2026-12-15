package main

import (
	"reflect"
	"testing"
)

func TestTerminalAccountOptions(t *testing.T) {
	for _, test := range []struct {
		args []string
		want map[string]interface{}
	}{
		{nil, map[string]interface{}{}},
		{[]string{"--root"}, map[string]interface{}{"root_only": true}},
		{[]string{"--user", "alice"}, map[string]interface{}{"user": "alice"}},
		{[]string{"--user=alice"}, map[string]interface{}{"user": "alice"}},
	} {
		got, err := terminalCommandInputs(test.args)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("%v: got %v, error %v, want %v", test.args, got, err, test.want)
		}
	}
	for _, args := range [][]string{{"--user"}, {"--user", "--root"}, {"--root", "--user=alice"}, {"--root=true"}, {"alice"}} {
		if _, err := terminalCommandInputs(args); err == nil {
			t.Fatalf("accepted invalid options %v", args)
		}
	}
}
