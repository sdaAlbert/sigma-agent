package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/sdaAlbert/sigma-agent/internal/rsi"
)

func main() {
	configPath := flag.String("config", "", "RSI run configuration JSON")
	flag.Parse()
	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "sigma-rsi: --config is required")
		os.Exit(2)
	}
	absolute, err := filepath.Abs(*configPath)
	if err != nil {
		fatal(err)
	}
	data, err := os.ReadFile(absolute)
	if err != nil {
		fatal(err)
	}
	var cfg rsi.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		fatal(fmt.Errorf("decode RSI config: %w", err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	manifest, err := rsi.Run(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sigma-rsi: run %s stopped at %s: %v\n", manifest.RunID, manifest.Stage, err)
		if manifest.RunID != "" {
			fmt.Fprintf(os.Stderr, "Artifacts retained at %s\n", filepath.Dir(manifest.EvidenceFile))
		}
		os.Exit(1)
	}
	result, _ := json.MarshalIndent(manifest, "", "  ")
	fmt.Println(string(result))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "sigma-rsi:", err)
	os.Exit(1)
}
