package main

import (
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/kanduhq/cli/internal/cli"
)

var version = "dev"

func main() {
	os.Exit(cli.Run(&cli.Env{
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		Getenv:      os.Getenv,
		IsTerminal:  isTerminal(os.Stdout),
		StdinIsTerm: isTerminal(os.Stdin),
		OpenBrowser: openBrowser,
		Now:         time.Now,
		Version:     version,
	}, os.Args[1:]))
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}
