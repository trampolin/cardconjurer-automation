package mpc

import (
	"fmt"
	"os"
	"path/filepath"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/report"
)

type Config struct {
	ProjectPath string
	ProjectName string
}

type MPC struct {
	config *Config
	logger *zap.SugaredLogger
}

func New(config *Config, logger *zap.SugaredLogger) *MPC {
	return &MPC{
		config: config,
		logger: logger,
	}
}

// XMLPath is the location of the order file.
func (m *MPC) XMLPath() string {
	return filepath.Join(m.config.ProjectPath, m.config.ProjectName+".xml")
}

// Run consumes results until the channel is closed, then writes the XML order
// once with every available (rendered or skipped) card. Failed and not
// processed cards are left out. If no card is available nothing is written and
// an existing file is left untouched. It returns whether a file was written.
func (m *MPC) Run(results <-chan report.Result) (bool, error) {
	order := NewOrder(m.config.ProjectName)
	added := 0

	for r := range results {
		if !r.Available() {
			continue
		}
		m.logger.Infow("Adding card to xml", "card", r.Card.GetFullName())
		order.AddFront(r.Card)
		added++
	}

	if added == 0 {
		m.logger.Warn("No cards available, XML not written")
		return false, nil
	}

	data, err := order.GetXml()
	if err != nil {
		return false, fmt.Errorf("generate XML: %w", err)
	}
	if err := writeFileAtomic(m.XMLPath(), data, 0o644); err != nil {
		return false, fmt.Errorf("write XML: %w", err)
	}
	return true, nil
}

// writeFileAtomic writes to a temp file in the same directory and renames it.
func writeFileAtomic(path string, data []byte, perm os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName) // best-effort cleanup of the partial file
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close() // the write error is the one to report
		return fmt.Errorf("write temp file: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err = os.Chmod(tmpName, perm); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err = os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
