package vision

import "time"

type Profile string

const (
	Desktop     Profile = "desktop"
	WindowsLive Profile = "windows"
	Arena       Profile = "arena"
	Omni        Profile = "omni"
)

type Phase uint8

const (
	Active Phase = iota
	Thinking
	Idle
	Paused
)

type Cadence struct {
	Interval time.Duration
	Delta    float64
}

// Schedule describes sampling, not inference. Model wake-ups have a separate budget.
func Schedule(p Profile, phase Phase) Cadence {
	if phase == Paused {
		return Cadence{}
	}
	if p == Arena {
		return Cadence{85 * time.Millisecond, 0.0035}
	}
	if p == Omni {
		return Cadence{time.Second, 0.02}
	}
	if phase == Thinking {
		return Cadence{220 * time.Millisecond, 0.015}
	}
	if p == WindowsLive {
		return Cadence{240 * time.Millisecond, 0.012}
	}
	if phase == Idle {
		return Cadence{600 * time.Millisecond, 0.03}
	}
	return Cadence{120 * time.Millisecond, 0.012}
}

type Decision uint8

const (
	Skip Decision = iota
	Probe
	Archive
)

type Gate struct {
	Noops                              int
	LastProbe, LastArchive, LastAction time.Time
	MinInterval                        time.Duration
}

func (g *Gate) Wake() {
	g.Noops = 0
	g.LastProbe = time.Time{}
	g.LastArchive = time.Time{}
}

func (g *Gate) Result(silent bool) {
	if silent {
		g.Noops++
	} else {
		g.Wake()
	}
}

func (g *Gate) Next(now time.Time, ratio float64, busy bool) Decision {
	if busy || ratio <= 0 || !g.LastAction.IsZero() && now.Sub(g.LastAction) < 800*time.Millisecond {
		return Skip
	}
	if g.Noops >= 6 {
		if ratio < 0.18 || !g.LastArchive.IsZero() && now.Sub(g.LastArchive) < 5*time.Second {
			return Skip
		}
		g.LastArchive = now
		return Archive
	}
	delay, threshold := g.MinInterval, 0.03
	if delay <= 0 {
		delay = 600 * time.Millisecond
	}
	if g.Noops >= 3 {
		delay = max(delay, 6*time.Second)
		threshold = 0.15
	}
	if ratio < threshold || !g.LastProbe.IsZero() && now.Sub(g.LastProbe) < delay {
		return Skip
	}
	g.LastProbe = now
	return Probe
}
