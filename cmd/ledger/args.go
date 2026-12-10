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

	for len(args) != 0 {
		arg := args[0]
		if arg == "--" {
			out.pos = append(out.pos, args[1:]...)

			break
		}

		if !strings.HasPrefix(arg, "--") {
			out.pos = append(out.pos, arg)
			args = args[1:]

			continue
		}

		consumedNext, err := parseFlagToken(args, valueFlags, boolFlags, out)
		if err != nil {
			return nil, err
		}

		args = args[1:]
		if consumedNext {
			args = args[1:]
		}
	}

	return out, nil
}

func parseFlagToken(
	args []string,
	valueFlags map[string]bool,
	boolFlags map[string]bool,
	out *parsedArgs,
) (bool, error) {
	token := strings.TrimPrefix(args[0], "--")
	name, inlineVal, hasInline := strings.Cut(token, "=")

	if boolFlags[name] {
		return parseBoolFlag(name, inlineVal, hasInline, out)
	}

	if valueFlags[name] {
		return parseValueFlag(args[1:], name, inlineVal, hasInline, out)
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
	name, inlineVal string,
	hasInline bool,
	out *parsedArgs,
) (bool, error) {
	if hasInline {
		out.values[name] = inlineVal

		return false, nil
	}

	if len(args) == 0 {
		return false, fmt.Errorf("--%s: %w", name, errMissingValue)
	}

	out.values[name] = args[0]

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
