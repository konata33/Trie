package app

import "trie/internal/directions"

// polishStep is a step of a round as TestDirectionPolishFrames has it come: what it does, and what it acts on, by
// Claude Code's names.
func polishStep(st directions.Status, target string) directions.Event {
	tool := map[directions.Status]string{directions.Reading: "mcp__trie__trie_read", directions.Drawing: "Write",
		directions.Checking: "Bash"}[st]
	return directions.Event{Status: st, Tool: tool, Target: target}
}

// polishChecking is checking the board, as this code tells it.
const polishChecking = directions.Checking
