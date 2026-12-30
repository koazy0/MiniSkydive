// Command arena-report reads the JSON exported by Skydive-Arena v0.5.
// It never runs a browser, connects to a service, or replays a recorded action.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
)

type series struct {
	Version string `json:"version"`
	ID      string `json:"id"`
	Edition string `json:"edition"`
	Lang    string `json:"lang"`
	Role    string `json:"role"`
	Mode    string `json:"mode"`
	Seed    string `json:"seed"`
}

type group struct {
	series
	Key   string `json:"key"`
	Level int    `json:"level"`
}

type round struct {
	group
	Score  *int  `json:"score"`
	Pass   *bool `json:"pass"`
	Voided *bool `json:"voided"`
}

type total struct {
	group
	Valid   int  `json:"valid"`
	Voided  int  `json:"voided"`
	Passed  int  `json:"passed"`
	Average *int `json:"average"`
	sum     int
}

func parse(in io.Reader) ([]round, error) {
	const limit = 64 << 20
	b, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, errors.New("file exceeds 64 MiB")
	}
	var doc struct {
		round
		Rounds []round `json:"rounds"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if doc.Version != "0.5" || doc.ID == "" || doc.Edition == "" || doc.Lang == "" || doc.Seed == "" || (doc.Role != "human" && doc.Role != "agent") {
		return nil, errors.New("unsupported or incomplete Arena report")
	}
	switch doc.Mode {
	case "single":
		if doc.Rounds != nil {
			return nil, errors.New("unexpected series")
		}
		doc.Rounds = []round{doc.round}
	case "ladder", "survival":
		if len(doc.Rounds) == 0 || doc.Score != nil {
			return nil, errors.New("expected series")
		}
	default:
		return nil, errors.New("unknown mode")
	}
	for i, r := range doc.Rounds {
		if r.series != doc.series || r.Level < 1 || r.Level > 5 || r.Key == "" || r.Score == nil || *r.Score < 0 || *r.Score > 1000 || r.Pass == nil || r.Voided == nil {
			return nil, fmt.Errorf("invalid or mismatched round %d", i+1)
		}
	}
	return doc.Rounds, nil
}

func summarize(rounds []round) []total {
	groups := map[group]*total{}
	for _, r := range rounds {
		g := groups[r.group]
		if g == nil {
			g = &total{group: r.group}
			groups[r.group] = g
		}
		if *r.Voided {
			g.Voided++
			continue
		}
		g.Valid++
		g.sum += *r.Score
		if *r.Pass {
			g.Passed++
		}
	}
	result := make([]total, 0, len(groups))
	for _, g := range groups {
		if g.Valid > 0 {
			avg := (g.sum + g.Valid/2) / g.Valid
			g.Average = &avg
		}
		result = append(result, *g)
	}
	slices.SortFunc(result, func(a, b total) int {
		return compareGroup(a.group, b.group)
	})
	return result
}

func compareGroup(a, b group) int {
	return slices.Compare([]string{a.ID, a.Edition, a.Lang, a.Role, a.Mode, a.Seed, a.Key, fmt.Sprint(a.Level)}, []string{b.ID, b.Edition, b.Lang, b.Role, b.Mode, b.Seed, b.Key, fmt.Sprint(b.Level)})
}

func run(paths []string, out io.Writer) error {
	if len(paths) == 0 {
		return errors.New("usage: arena-report round.json [series.json ...]")
	}
	var rounds []round
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		items, err := parse(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		rounds = append(rounds, items...)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(summarize(rounds))
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
