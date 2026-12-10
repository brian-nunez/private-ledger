package main

import (
	"errors"
	"fmt"
	"strings"
)

type parsedArgs struct {
	values map[string]string
	bools  map[string]bool
	pos    []string
}

var (
	errUnknownCommand = errors.New("unknown command")
	errMissingFlag    = errors.New("missing required flag")
	errMissingArg     = errors.New("missing required argument")
	errUnknownFlag    = errors.New("unknown flag")
	errMissingValue   = errors.New("flag requires a value")
	errUnexpectedArgs = errors.New("unexpected positional arguments")
)

func parseCommandArgs(
	args []string,
	valueFlags map[string]bool,
	boolFlags map[string]bool,
) (*parsedArgs, error) {
	out := &parsedArgs{
		values: make(map[string]string),
		bools:  make(map[string]bool),
		pos:    nil,
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out.pos = append(out.pos, args[i+1:]...)

			break
		}

		if !strings.HasPrefix(arg, "--") {
			out.pos = append(out.pos, arg)

			continue
		}

		consumedNext, err := parseFlagToken(args, i, valueFlags, boolFlags, out)
		if err != nil {
			return nil, err
		}

		if consumedNext {
			i++
		}
	}

	return out, nil
}

func parseFlagToken(
	args []string,
	idx int,
	valueFlags map[string]bool,
	boolFlags map[string]bool,
	out *parsedArgs,
) (bool, error) {
	token := strings.TrimPrefix(args[idx], "--")
	name, inlineVal, hasInline := strings.Cut(token, "=")

	if boolFlags[name] {
		return parseBoolFlag(name, inlineVal, hasInline, out)
	}

	if valueFlags[name] {
		return parseValueFlag(args, idx, name, inlineVal, hasInline, out)
	}

	return false, fmt.Errorf("--%s: %w", name, errUnknownFlag)
}

func parseBoolFlag(
	name, inlineVal string,
	hasInline bool,
	out *parsedArgs,
) (bool, error) {
	if !hasInline {
		out.bools[name] = true

		return false, nil
	}

	switch inlineVal {
	case "true", "1":
		out.bools[name] = true
	case "false", "0":
		out.bools[name] = false
	default:
		return false, fmt.Errorf("--%s=%q: %w", name, inlineVal, errUnknownFlag)
	}

	return false, nil
}

func parseValueFlag(
	args []string,
	idx int,
	name, inlineVal string,
	hasInline bool,
	out *parsedArgs,
) (bool, error) {
	if hasInline {
		out.values[name] = inlineVal

		return false, nil
	}

	if idx+1 >= len(args) {
		return false, fmt.Errorf("--%s: %w", name, errMissingValue)
	}

	out.values[name] = args[idx+1]

	return true, nil
}

func (p *parsedArgs) requireValue(name string) (string, error) {
	val := strings.TrimSpace(p.values[name])
	if val == "" {
		return "", fmt.Errorf("--%s: %w", name, errMissingFlag)
	}

	return val, nil
}

func (p *parsedArgs) optionalValue(name string) string {
	return p.values[name]
}

func (p *parsedArgs) flagBool(name string) bool {
	return p.bools[name]
}
