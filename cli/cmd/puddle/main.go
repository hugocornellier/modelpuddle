package main

import (
	"fmt"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/repl"
	"os"
	"path/filepath"
)

const cliVersion = "0.1.0-dev"

func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 1 && args[0] == "version" {
		fmt.Println("puddle " + cliVersion)
		return nil
	}
	if len(args) < 2 || args[0] != "play" {
		return fmt.Errorf("usage: puddle play <challenge-dir> --model <name> [--script <file>] [--ollama-url URL] | puddle version")
	}
	dir := args[1]
	model, script, url := "", "", "http://localhost:11434"
	for i := 2; i < len(args); i++ {
		if i+1 >= len(args) {
			return fmt.Errorf("missing value for %s", args[i])
		}
		switch args[i] {
		case "--model":
			model = args[i+1]
		case "--script":
			script = args[i+1]
		case "--ollama-url":
			url = args[i+1]
		default:
			return fmt.Errorf("unknown flag %s", args[i])
		}
		i++
	}
	if model == "" {
		return fmt.Errorf("--model is required")
	}
	c, e := challenge.Load(dir)
	if e != nil {
		return e
	}
	var cfg harness.Config
	if c.Meta.HarnessVersion == "TBD" {
		cfg, e = harness.LoadDefault()
	} else {
		cfg, e = harness.Load(c.Meta.HarnessVersion)
	}
	if e != nil {
		return e
	}
	if c.Meta.HarnessVersion == "TBD" {
		fmt.Println("Notice: unfrozen harness " + cfg.Version)
	}
	home := os.Getenv("PUDDLE_HOME")
	if home == "" {
		userHome, e := os.UserHomeDir()
		if e != nil {
			return e
		}
		home = filepath.Join(userHome, ".puddle")
	}
	client, e := ollama.New(url, model, cfg)
	if e != nil {
		return e
	}
	a, e := agent.New(c, cfg, client, home)
	if e != nil {
		return e
	}
	return repl.Run(a, script)
}
