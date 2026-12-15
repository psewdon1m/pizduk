package main

import (
	"fmt"
	"strings"

	"pizduk/internal/core"
)

func commandInputs(scenario core.Scenario, arguments []string) (map[string]interface{}, error) {
	switch scenario.ID {
	case "editor.micro", "editor.reset", "prompt.kali", "prompt.reset":
		return terminalCommandInputs(arguments)
	default:
		return core.PositionalInputs(scenario, arguments), core.ValidatePositionalCount(scenario, arguments)
	}
}

func terminalCommandInputs(arguments []string) (map[string]interface{}, error) {
	inputs := map[string]interface{}{}
	for i := 0; i < len(arguments); i++ {
		flag, value, hasValue := strings.Cut(arguments[i], "=")
		if len(inputs) != 0 {
			return nil, fmt.Errorf("choose only one account selector")
		}
		switch flag {
		case "--root":
			if hasValue {
				return nil, fmt.Errorf("--root takes no argument")
			}
			inputs["root_only"] = true
		case "--user":
			if !hasValue && i+1 < len(arguments) {
				i++
				value = arguments[i]
			}
			if value == "" || strings.HasPrefix(value, "-") {
				return nil, fmt.Errorf("--user requires an account name")
			}
			inputs["user"] = value
		default:
			return nil, fmt.Errorf("unexpected terminal setting argument %q", arguments[i])
		}
	}
	return inputs, nil
}
