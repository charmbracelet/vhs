package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TestOptions is the set of options for the testing functionality.
type TestOptions struct {
	Outputs []string
	Golden  string
}

// DefaultTestOptions returns the default set of options for the testing functionality.
func DefaultTestOptions() TestOptions {
	return TestOptions{
		Outputs: []string{"out.test"},
	}
}

// Alternatively, `var separator = strings.Repeat("─", 80)`.
const separator = "────────────────────────────────────────────────────────────────────────────────"

// SaveOutput appends the same snapshot to every text output, creating each
// file on its first snapshot.
func (v *VHS) SaveOutput() error {
	snapshot := strings.Join(append(v.Buffer(), separator), "\n") + "\n"
	for i, path := range v.Options.Test.Outputs {
		if i == len(v.outputFiles) {
			file, err := createOutputFile(path)
			if err != nil {
				return fmt.Errorf("failed to create output file: %w", err)
			}
			v.outputFiles = append(v.outputFiles, file)
		}
		if _, err := v.outputFiles[i].WriteString(snapshot); err != nil {
			return fmt.Errorf("failed to write buffer to %s: %w", path, err)
		}
	}
	return nil
}

func (v *VHS) closeOutputs() {
	for _, file := range v.outputFiles {
		_ = file.Close()
	}
}

// Buffer returns the text of the visible terminal rows.
func (v *VHS) Buffer() []string {
	return v.term.Lines()
}

// CurrentLine returns the line the cursor is on.
func (v *VHS) CurrentLine() string {
	return v.term.CurrentLine()
}

// createOutputFile creates the file the test output is saved to, or a
// temporary file if its directory can't be created.
func createOutputFile(path string) (*os.File, error) {
	var file *os.File
	var err error
	if err = os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		file, err = os.CreateTemp(os.TempDir(), "vhs-*.txt")
	} else {
		file, err = os.Create(path)
	}
	if err != nil {
		return nil, fmt.Errorf("could not create %s: %w", path, err)
	}
	return file, nil
}
