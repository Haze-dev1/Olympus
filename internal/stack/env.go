package stack

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// ReadEnv resolves the named variables from the .env file, then from the process
// environment. check and apply share it so they accept exactly the same input.
// Problems never quote a value. A name missing from the result is unset or empty.
func ReadEnv(file string, needed map[string]bool) (values map[string]string, line int, err error) {
	values = map[string]string{}
	if len(needed) == 0 {
		return values, 0, nil
	}
	seen := map[string]bool{}
	bad := 0
	f, openErr := os.Open(file)
	switch {
	case errors.Is(openErr, fs.ErrNotExist):
	case openErr != nil:
		return nil, 1, errors.New("cannot read environment file")
	default:
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), 4<<20)
		for scanner.Scan() {
			line++
			name, value, problem := parseEnvLine(scanner.Text(), needed)
			if problem == nil && name != "" && seen[name] {
				problem = fmt.Errorf("duplicate assignment of %s", name)
			}
			seen[name] = true
			// Keep scanning after a bad line so later names are not reported missing.
			if problem != nil {
				if err == nil {
					bad, err = line, problem
				}
			} else if value != "" {
				values[name] = value
			}
		}
		if scanner.Err() != nil {
			return values, line + 1, errors.New("cannot read environment file")
		}
	}
	for name := range needed {
		if !seen[name] && os.Getenv(name) != "" {
			values[name] = os.Getenv(name)
		}
	}
	return values, bad, err
}

// parseEnvLine returns an empty name for blank, comment and unneeded lines.
func parseEnvLine(s string, needed map[string]bool) (name, value string, err error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "#") {
		return "", "", nil
	}
	name, value, ok := strings.Cut(s, "=")
	name = strings.TrimSpace(name)
	if !ok || !envName.MatchString(name) {
		return "", "", errors.New("expected NAME=value")
	}
	if !needed[name] {
		return "", "", nil
	}
	value = strings.TrimSpace(value)
	switch {
	case strings.HasPrefix(value, `"`):
		if value, err = strconv.Unquote(value); err != nil {
			return name, "", fmt.Errorf("invalid quoted value for %s", name)
		}
	case strings.HasPrefix(value, "'"):
		if len(value) < 2 || !strings.HasSuffix(value, "'") {
			return name, "", fmt.Errorf("invalid quoted value for %s", name)
		}
		value = value[1 : len(value)-1]
	}
	if strings.ContainsAny(value, "\x00\r\n") {
		return name, "", fmt.Errorf("multiline value for %s is not supported", name)
	}
	return name, value, nil
}
