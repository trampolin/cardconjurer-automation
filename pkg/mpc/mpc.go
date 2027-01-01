package mpc

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/report"
)

type Config struct {
	// ProjectPath is the directory the <project>.xml order is written to.
	ProjectPath string
	ProjectName string
	// CardsFolder is where the rendered PNGs live (the --output folder). It may
	// be relative; <id> uses its absolute path.
	CardsFolder string
	// CardBack is the absolute path of the common cardback image. Empty omits
	// <cardback>.
	CardBack string
	// Cards is the input card list. Slots are assigned in this order,
	// whatever order the results arrive in. It must hold the same CardInfo
	// values (pointers) that are sent on the results channel: results are matched
	// to their position by value identity. Results of cards that are not in the
	// list come last, in arrival order.
	Cards []common.CardInfo
	// AbsPath resolves a path to an absolute one. Nil means filepath.Abs. It is
	// injectable so tests do not depend on the working directory.
	AbsPath func(string) (string, error)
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
	return filepath.Join(m.config.ProjectPath, common.SanitizeProjectName(m.config.ProjectName)+".xml")
}

// Run consumes results until the channel is closed, then writes the XML order
// once with every available (rendered or skipped) card, in decklist order.
// Failed and not processed cards are left out. If no card is available nothing
// is written and an existing file is left untouched. It returns whether a file
// was written.
func (m *MPC) Run(results <-chan report.Result) (bool, error) {
	var available []report.Result
	for r := range results {
		if !r.Available() || r.Card == nil {
			continue
		}
		m.logger.Infow("Adding card to xml", "card", r.Card.GetFullName())
		available = append(available, r)
	}

	if len(available) == 0 {
		m.logger.Warn("No cards available, XML not written")
		return false, nil
	}

	order, err := m.buildOrder(available)
	if err != nil {
		return false, err
	}
	if order.Oversized() {
		m.logger.Warnw("Order has more slots than one MPC project holds; MPC Autofill will split the order",
			"quantity", order.Details.Quantity, "max", maxBracket)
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

// buildOrder turns available results into an order. Slots follow the position
// of each card in Config.Cards.
func (m *MPC) buildOrder(available []report.Result) (*Order, error) {
	abs := m.config.AbsPath
	if abs == nil {
		abs = filepath.Abs
	}
	dir, err := abs(m.config.CardsFolder)
	if err != nil {
		return nil, fmt.Errorf("resolve cards folder %q: %w", m.config.CardsFolder, err)
	}

	position := make(map[common.CardInfo]int, len(m.config.Cards))
	for i, c := range m.config.Cards {
		if _, ok := position[c]; !ok {
			position[c] = i
		}
	}
	rank := func(r report.Result) int {
		if i, ok := position[r.Card]; ok {
			return i
		}
		return len(m.config.Cards)
	}
	sorted := append([]report.Result(nil), available...)
	sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i]) < rank(sorted[j]) })

	order := NewOrder()
	order.CardBack = m.config.CardBack
	for _, r := range sorted {
		name := common.CardFileName(m.config.ProjectName, r.Card)
		front := image{ID: filepath.Join(dir, name), Name: name, Query: r.Card.GetNameFront()}
		var back *image
		if r.HasBack {
			backName := common.CardFileNameBackFace(m.config.ProjectName, r.Card, r.BackName)
			query := r.BackName
			if query == "" {
				query = r.Card.GetNameBack()
			}
			back = &image{ID: filepath.Join(dir, backName), Name: backName, Query: query}
		}
		order.AddCard(r.Card.GetCount(), front, back)
	}
	return order, nil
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
