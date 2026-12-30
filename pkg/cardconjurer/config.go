package cardconjurer

type Config struct {
	Workers            int
	BaseUrl            string
	InputArtworkFolder string
	OutputCardsFolder  string
	ProjectName        string
	SkipExistingCards  bool
	// Headless runs Chrome without a visible window.
	Headless bool
}
