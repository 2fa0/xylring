package provenance

import "testing"

func TestSource(t *testing.T) {
	for _, tc := range []struct {
		trailers string
		source   Source
		agent    string
	}{
		{"", Unknown, ""},
		{"AI-Agent: human", Human, "human"},
		{"AI-Agent: human\nAI-Model: gpt-5", Unknown, ""},
		{"AI-Agent: human\nAI-Generated-By: Codex", Unknown, ""},
		{"AI-Generated-By: cli", Unknown, ""},
		{"AI-Generated-By: claude-code", Detected, "Claude Code"},
		{"AI-Generated-By: Codex\nAI-Agent: Gemini CLI\nAI-Model: demo", Recorded, "Gemini CLI"},
		{"Co-authored-by: Codex <demo@example.com>", Unknown, ""},
	} {
		p := Parse(tc.trailers)
		if p.Source() != tc.source || p.Agent != tc.agent {
			t.Errorf("%q: %+v", tc.trailers, p)
		}
	}
}
