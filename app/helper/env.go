package helper

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// LoadEnvFile reads an optional env file without overriding process variables.
func LoadEnvFile(path string) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()

	type assignment struct{ key, value string }
	var assignments []assignment
	scanner := bufio.NewScanner(file)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := scanner.Text()
		if lineNumber == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !envKeyPattern.MatchString(key) || strings.ContainsRune(value, 0) {
			return fmt.Errorf("%s:%d: expected KEY=value", path, lineNumber)
		}
		value = strings.TrimSpace(value)
		if len(value) > 0 && (value[0] == '"' || value[0] == '\'') {
			if len(value) < 2 || value[len(value)-1] != value[0] {
				return fmt.Errorf("%s:%d: missing closing quote", path, lineNumber)
			}
			value = value[1 : len(value)-1]
		}
		assignments = append(assignments, assignment{key, value})
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	// Apply the last assignment for each key, while keeping the process environment authoritative.
	for i := len(assignments) - 1; i >= 0; i-- {
		entry := assignments[i]
		if _, exists := os.LookupEnv(entry.key); exists {
			continue
		}
		if err := os.Setenv(entry.key, entry.value); err != nil {
			return fmt.Errorf("%s: could not set %s: %w", path, entry.key, err)
		}
	}
	return nil
}
