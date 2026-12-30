package agent

import (
	"os"
	"strconv"
)

// Environment supplies identical inference settings to the two application entry points.
// Direct embedders can construct Config without reading process-wide settings.
func Environment(c Config) Config {
	c.Smart = c.Smart || os.Getenv("MINISKYDIVE_REFLECT_MODE") == "smart"
	c.Normalized = os.Getenv("MINISKYDIVE_COORD_SPACE") == "normalized"
	c.DisablePrefill = os.Getenv("MINISKYDIVE_PREFILL") == "0"
	c.KeepInitialFrame = os.Getenv("MINISKYDIVE_KEEP_INITIAL_FRAME") == "1"
	if n, err := strconv.Atoi(os.Getenv("MINISKYDIVE_PIN_PREFIX_TOKENS")); err == nil && n >= 0 {
		c.PinPrefixTokens = n
	}
	if n, err := strconv.Atoi(os.Getenv("MINISKYDIVE_INPUT_TOKENS")); err == nil && n >= 2048 && n <= 262144 {
		c.InputTokens = n
	}
	return c
}
