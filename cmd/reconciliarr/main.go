package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/calmcacil/reconciliarr/internal/config"
	"github.com/calmcacil/reconciliarr/internal/reconcile"
)

const help = `Usage: reconciliarr [options]
Preview Jellyfin identity and AniList changes from Sonarr and Radarr.

  --config FILE            Read FILE instead of ./reconciliarr.yml
  --source NAME            Select a configured source (repeatable)
  --library NAME           Select an exact Jellyfin library name (repeatable)
  --apply                  Apply and verify changes, one item at a time
  --refresh-changed-shows  Queue one Jellyfin refresh per changed show after verified ID edits
  --override-lock          Request locked edits only where lock preservation is proven
  --help                   Show this help
  --version                Show version
`

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	var opt reconcile.Options
	fs := flag.NewFlagSet("reconciliarr", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	file := fs.String("config", "reconciliarr.yml", "")
	version := fs.Bool("version", false, "")
	fs.BoolVar(&opt.Apply, "apply", false, "")
	fs.BoolVar(&opt.RefreshChangedShows, "refresh-changed-shows", false, "")
	fs.BoolVar(&opt.Override, "override-lock", false, "")
	fs.Func("source", "", func(s string) error { opt.Sources = append(opt.Sources, s); return nil })
	fs.Func("library", "", func(s string) error { opt.Libraries = append(opt.Libraries, s); return nil })
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(help)
		return 0
	}
	if err != nil || fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "invalid arguments; see reconciliarr --help")
		return 2
	}
	if *version {
		fmt.Println("reconciliarr 1.1.1")
		return 0
	}
	cfg, err := config.Load(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuration:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := reconcile.Run(ctx, cfg, opt, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "reconciliarr:", err)
		if errors.Is(err, reconcile.ErrSelection) {
			return 2
		}
		return 1
	}
	if ctx.Err() != nil {
		return 1
	}
	return 0
}
