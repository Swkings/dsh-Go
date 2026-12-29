package dsh

// Streaming speed is an estimate, never a usage receipt. A tool chunk may
// contain credentials, so only its weight may leave the stream decoder.
type runPulse struct {
	Kind  string  `json:"kind"`
	Units int64   `json:"units,omitempty"`
	Scale float64 `json:"scale,omitempty"`
}

// Tenths of an estimated token, matching app/lib/state/run_pulse.dart.
func outputWeight(delta string) int64 {
	var units int64
	for _, r := range delta {
		switch {
		case r <= 0x20 || r == 0x3000:
		case r >= 0x3400 && r <= 0x9fff, r >= 0xf900 && r <= 0xfaff,
			r >= 0x3040 && r <= 0x30ff, r >= 0xac00 && r <= 0xd7a3,
			r >= 0x20000 && r <= 0x3ffff:
			units += 6
		default:
			units += 3
		}
	}
	return units
}

func (d *draft) pulse(chunk object) *runPulse {
	var p runPulse
	switch chunk["type"] {
	case "reasoning-delta":
		p.Kind, p.Units = "thinking", outputWeight(str(chunk["text"]))
	case "text-delta":
		p.Kind, p.Units = "writing", outputWeight(str(chunk["text"]))
	case "tool-call-delta":
		p.Kind, p.Units = "tool", outputWeight(str(chunk["argumentsDelta"]))
	case "usage":
		actual, _ := integer(obj(chunk["usage"])["outputTokens"])
		if d.partial || d.units < 400 || actual <= 0 {
			return nil
		}
		ratio := float64(actual) * 10 / float64(d.units)
		return &runPulse{Kind: "usage", Scale: min(2.5, max(0.4, ratio))}
	default:
		return nil
	}
	d.units += p.Units
	return &p
}

func (t *transcript) compact(kind string) bool {
	switch kind {
	case "compaction/start":
		t.compacting = true
	case "compaction/end", "turn/end":
		t.compacting = false
	default:
		return false
	}
	return kind != "turn/end"
}
