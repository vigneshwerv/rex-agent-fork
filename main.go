// Command rex-agent-fork finds the coding agent running in a Rex pane and prints
// the command that forks its conversation.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
)

const usage = `Usage: rex-agent-fork detect --block BLOCK_ID

Prints the agent in the Rex pane and the command that forks its conversation,
as JSON: {"agent", "session", "cwd", "args"}. Exits 1 with a message on stderr
when the pane runs no supported agent.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "detect" {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("expected the detect subcommand")
	}
	flags := flag.NewFlagSet("detect", flag.ContinueOnError)
	block := flags.String("block", "", "Rex block ID of the pane")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *block == "" {
		return errors.New("--block is required")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	fork, err := detect(rexPane{block: *block}, newSources(home))
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(fork)
}
