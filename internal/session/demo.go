package session

import (
	_ "embed"
	"os"
	"strings"
)

//go:embed testdata/checkout-demo.jsonl
var demoRollout string

// DemoHandoff uses the native readers and writer in a disposable Claude
// store. It never discovers user sessions or launches either agent.
func DemoHandoff() (turns []Turn, err error) {
	source, err := readCodexTranscript(strings.NewReader(demoRollout))
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "showagent-demo-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(dir); err == nil {
			err = cleanupErr
		}
	}()
	row, err := writeClaudeConverted(dir, Row{Provider: ProviderCodex, CWD: "checkout"}, source)
	if err != nil {
		return nil, err
	}
	return Transcript(row)
}
